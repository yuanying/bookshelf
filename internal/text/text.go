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

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"go.yaml.in/yaml/v3"
	"golang.org/x/sync/errgroup"
)

var ErrUnsupported = errors.New("plain text is unavailable for PDF and ZIP")

func Item(ctx context.Context, idx *catalog.Index, id model.ItemID, cursor string) (Page, error) {
	w, err := newWindow(string(id), cursor)
	if err != nil {
		return Page{}, err
	}
	item, err := idx.GetItem(ctx, id)
	if err != nil {
		return Page{}, err
	}
	switch item.Collection {
	case model.CollectionNarou:
		err = w.narou(ctx, idx, id)
	case model.CollectionYukkuri:
		err = w.story(idx.FS(), catalog.Hit{ID: id, Title: item.Title, Authors: item.Authors, Date: item.Date, Rating: item.Rating})
	default:
		if len(item.Files) == 0 || item.Files[0].Format != model.FormatEPUB {
			return Page{}, ErrUnsupported
		}
		err = w.epub(ctx, idx.FS(), item)
	}
	if err != nil {
		return Page{}, err
	}
	return w.page()
}

// Search uses p.Cursor to continue the joined text, not to page the catalog.
func Search(ctx context.Context, idx *catalog.Index, p catalog.SearchParams) (Page, error) {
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
	stories, err := idx.Stories(ctx, p)
	if err != nil {
		return Page{}, err
	}
	for _, story := range stories {
		if err := ctx.Err(); err != nil {
			return Page{}, err
		}
		if err := w.story(idx.FS(), story); err != nil {
			return Page{}, err
		}
	}
	return w.page()
}

func (w *window) story(books fs.FS, hit catalog.Hit) error {
	story, err := readBody(books, hit.ID)
	if err != nil {
		return err
	}
	body, err := plain(story.HTML)
	if err != nil {
		return err
	}
	w.version.Write([]byte(hit.ID + "\x00"))
	w.add(fmt.Sprintf("# %s\n作者: %s\n日時: %s\ngood: %d\n", hit.Title, strings.Join(hit.Authors, "、"), hit.Date.Format(time.DateTime), *hit.Rating))
	w.add(body)
	return nil
}

func (w *window) epub(ctx context.Context, books fs.FS, item model.Item) error {
	f, err := books.Open(item.Files[0].Path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	book, err := catalog.ReadEPUB(f)
	if err != nil {
		return err
	}
	for _, part := range book.Spine {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := book.Open(part.Path)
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
		body, err := plain(string(data))
		if err != nil {
			return err
		}
		if part.Title != "" && body != "" && !strings.HasPrefix(body, "# ") {
			body = strings.TrimPrefix(body, part.Title+"\n")
			w.add("# " + part.Title + "\n")
		}
		w.add(body)
	}
	return nil
}

func (w *window) narou(ctx context.Context, idx *catalog.Index, id model.ItemID) error {
	episodes, err := idx.OpenEpisodes(ctx, id)
	if err != nil {
		return err
	}
	defer func() { _ = episodes.Close() }()
	for batch := range slices.Chunk(episodes.List, 16) {
		lines := make([]string, len(batch))
		var group errgroup.Group
		group.SetLimit(8)
		for i, episode := range batch {
			group.Go(func() error {
				if err := ctx.Err(); err != nil {
					return err
				}
				body, err := readEpisode(episodes.FS, episode)
				lines[i] = body
				return err
			})
		}
		if err := group.Wait(); err != nil {
			return err
		}
		for _, line := range lines {
			w.add(line)
		}
	}
	return nil
}

func readEpisode(books fs.FS, episode catalog.Episode) (string, error) {
	name := episode.Index + " " + cmp.Or(episode.FileSubtitle, episode.Subtitle) + ".yaml"
	if !fs.ValidPath(name) || path.Base(name) != name {
		return "", fs.ErrInvalid
	}
	data, err := fs.ReadFile(books, name)
	if err != nil {
		return "", err
	}
	var chapter struct {
		Element struct{ Introduction, Body, Postscript string }
	}
	if err := yaml.Unmarshal(data, &chapter); err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# %s\n", episode.Subtitle)
	el := chapter.Element
	for _, source := range []string{el.Introduction, el.Body, el.Postscript} {
		if source == "" {
			continue
		}
		body, err := plain(source)
		if err != nil {
			return "", err
		}
		out.WriteString(body)
	}
	return out.String(), nil
}
