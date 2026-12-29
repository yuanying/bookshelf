package text

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/works"
	"go.yaml.in/yaml/v3"
	"golang.org/x/sync/errgroup"
)

var ErrUnsupported = errors.New("plain text is unavailable for this format")

type Reader struct {
	Index  *catalog.Index
	Works  *works.Shelf
	Prefix string
}

func (r Reader) Item(ctx context.Context, id model.ItemID, cursor string) (Page, error) {
	w, err := newWindow(string(id), cursor)
	if err != nil {
		return Page{}, err
	}
	item, err := r.Index.GetItem(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if err := r.WriteItem(ctx, item, w.add); err != nil {
		return Page{}, err
	}
	return w.page()
}

// WriteItem streams the same text as concatenating all pages of Item.
func (r Reader) WriteItem(ctx context.Context, item model.Item, write func(string) error) error {
	// The caller may have fetched this item under a different identity.
	if item.Collection == model.CollectionWorks && !r.Index.Works.CanSee(ctx, item.ID, audience.Content) {
		return fs.ErrNotExist
	}
	if item.Collection == model.CollectionWorks && r.Works != nil {
		book, err := r.Works.Read(ctx, item.ID, 0, r.Prefix)
		if err != nil {
			return err
		}
		return write(book.Text)
	}
	return walkItem(ctx, r.Index, item, render(item.ID, r.Prefix, write))
}

func walkItem(ctx context.Context, idx *catalog.Index, item model.Item, visit visitPart) error {
	id := item.ID
	books := idx.FS()
	switch item.Collection {
	case model.CollectionNarou:
		episodes, err := idx.OpenEpisodes(ctx, id)
		if err != nil {
			return err
		}
		defer func() { _ = episodes.Close() }()
		resolve := func(src string) string { return narouImage(books, episodes.ImageDir, src) }
		return addParts(ctx, episodes.List, func(e catalog.Episode) (*part, error) {
			return readEpisode(episodes.FS, e, resolve)
		}, func(_ catalog.Episode, p *part) error { return visit(books, p) })
	case model.CollectionYukkuri:
		p, err := storyText(ctx, idx, catalog.Hit{ID: id, Title: item.Title, Authors: item.Authors, Date: item.Date, Rating: item.Rating})
		if err != nil {
			return err
		}
		return visit(books, p)
	default:
		if len(item.Files) == 0 || item.Files[0].Format != model.FormatEPUB {
			return ErrUnsupported
		}
		return epub(ctx, books, item, visit)
	}
}

// Search uses p.Cursor to continue the joined text, not to page the catalog.
func (r Reader) Search(ctx context.Context, p catalog.SearchParams) (Page, error) {
	cursor := p.Cursor
	p.Cursor = ""
	scope, err := json.Marshal(p)
	if err != nil {
		return Page{}, err
	}
	w, err := newWindow(string(scope), cursor)
	if err != nil {
		return Page{}, err
	}
	stories, err := r.Index.Stories(ctx, p)
	if err != nil {
		return Page{}, err
	}
	for _, story := range stories {
		w.version.Write([]byte(story.ID + "\x00"))
	}
	err = addParts(ctx, stories, func(hit catalog.Hit) (*part, error) {
		return storyText(ctx, r.Index, hit)
	}, func(hit catalog.Hit, p *part) error {
		return render(hit.ID, r.Prefix, w.add)(r.Index.FS(), p)
	})
	if err != nil {
		return Page{}, err
	}
	return w.page()
}

func storyText(ctx context.Context, idx *catalog.Index, hit catalog.Hit) (*part, error) {
	story, err := ReadStory(ctx, idx, hit.ID)
	if err != nil {
		return nil, err
	}
	var out part
	fmt.Fprintf(&out.Builder, "# %s\n作者: %s\n日時: %s\ngood: %d\n", hit.Title, strings.Join(hit.Authors, "、"), hit.Date.Format(time.DateTime), *hit.Rating)
	if err := out.plain(story.HTML, nil); err != nil {
		return nil, err
	}
	for _, name := range story.Images {
		out.image(path.Join(story.Dir, name))
	}
	return &out, nil
}

func epub(ctx context.Context, books fs.FS, item model.Item, visit visitPart) error {
	f, err := books.Open(item.Files[0].Path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	book, err := catalog.ReadEPUB(f)
	if err != nil {
		return err
	}
	for _, chapter := range book.Spine {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := book.Open(chapter.Path)
		if err != nil {
			return err
		}
		const maxChapter = 32 << 20
		data, err := io.ReadAll(io.LimitReader(f, maxChapter+1))
		_ = f.Close()
		if len(data) > maxChapter {
			return errors.New("EPUB chapter exceeds 32 MiB")
		}
		if err != nil {
			return err
		}
		var p part
		if err := p.plain(string(data), chapter.Resolve); err != nil {
			return err
		}
		p.title = chapter.Title
		if err := visit(book, &p); err != nil {
			return err
		}
	}
	return nil
}

func addParts[T any](ctx context.Context, parts []T, read func(T) (*part, error), visit func(T, *part) error) error {
	for batch := range slices.Chunk(parts, 16) {
		lines := make([]*part, len(batch))
		var group errgroup.Group
		group.SetLimit(8)
		for i, part := range batch {
			group.Go(func() error {
				if err := ctx.Err(); err != nil {
					return err
				}
				body, err := read(part)
				lines[i] = body
				return err
			})
		}
		if err := group.Wait(); err != nil {
			return err
		}
		for i, line := range lines {
			if err := visit(batch[i], line); err != nil {
				return err
			}
		}
	}
	return nil
}

func readEpisode(books fs.FS, episode catalog.Episode, resolve func(string) string) (*part, error) {
	name := episode.Index + " " + cmp.Or(episode.FileSubtitle, episode.Subtitle) + ".yaml"
	if !fs.ValidPath(name) || path.Base(name) != name {
		return nil, fs.ErrInvalid
	}
	data, err := fs.ReadFile(books, name)
	if err != nil {
		return nil, err
	}
	var chapter struct {
		Element struct{ Introduction, Body, Postscript string }
	}
	if err := yaml.Unmarshal(data, &chapter); err != nil {
		return nil, err
	}
	var out part
	out.WriteString("# " + episode.Subtitle + "\n")
	el := chapter.Element
	for _, source := range []string{el.Introduction, el.Body, el.Postscript} {
		if source != "" {
			if err := out.plain(source, resolve); err != nil {
				return nil, err
			}
		}
	}
	return &out, nil
}
