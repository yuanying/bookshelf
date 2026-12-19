package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/yuanying/bookshelf/internal/model"
	"go.yaml.in/yaml/v3"
)

type novel struct {
	Title     string
	Author    string
	Site      string `yaml:"sitename"`
	Folder    string `yaml:"file_title"`
	FirstPost string `yaml:"general_firstup"`
	Tags      []string
}

func parseNovels(data []byte) (map[int]novel, error) {
	var novels map[int]novel
	err := yaml.Unmarshal(data, &novels)
	return novels, err
}

const novelListing = "narou/.narou/database.yaml"

func (n novel) id() model.ItemID {
	code, _, _ := strings.Cut(n.Folder, " ")
	return model.ItemID(fmt.Sprintf("narou:%s:%s", n.Site, code))
}

func (n novel) dir() string {
	return path.Join("narou/小説データ", n.Site, n.Folder)
}

type Episode struct {
	Index        string
	Subtitle     string
	FileSubtitle string `yaml:"file_subtitle"`
}

type contents struct {
	Story     string
	Subtitles []Episode
}

func readTOC(books fs.FS, toc string) (contents, error) {
	data, err := fs.ReadFile(books, toc)
	if err != nil {
		return contents{}, err
	}
	var c contents
	err = yaml.Unmarshal(data, &c)
	return c, err
}

type Episodes struct {
	fs.FS
	io.Closer
	List     []Episode
	ImageDir string
}

// OpenEpisodes returns the current TOC and a filesystem rooted at 本文.
func (idx *Index) OpenEpisodes(ctx context.Context, id model.ItemID) (*Episodes, error) {
	var data []byte
	if err := idx.db.QueryRowContext(ctx, "SELECT entries FROM listings WHERE path=?", novelListing).Scan(&data); err != nil {
		return nil, err
	}
	var novels map[int]novel
	if err := json.Unmarshal(data, &novels); err != nil {
		return nil, err
	}
	for _, n := range novels {
		if n.id() != id {
			continue
		}
		c, err := readTOC(idx.FS(), path.Join(n.dir(), "toc.yaml"))
		if err != nil {
			return nil, err
		}
		dir, err := idx.root.OpenRoot(path.Join(n.dir(), "本文"))
		if err != nil {
			return nil, err
		}
		return &Episodes{FS: dir.FS(), Closer: dir, List: c.Subtitles, ImageDir: path.Join(n.dir(), "挿絵")}, nil
	}
	return nil, fs.ErrNotExist
}

// A missing or incomplete conversion must not hide the original YAML novel.
func (s *scan) narouEPUB(name string, item *model.Item) {
	f, err := s.fs.Open(name)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	book, err := ReadEPUB(f)
	if err != nil {
		return
	}
	if cover, err := book.CoverImage(); err == nil {
		item.Cover = cover.Name
	}

	byTitle := make(map[string][]string)
	for _, entry := range book.toc {
		title := strings.Join(strings.Fields(entry.Title), " ")
		byTitle[title] = append(byTitle[title], entry.ID)
	}
	for i, part := range item.Parts {
		title := strings.Join(strings.Fields(part.Title), " ")
		for _, key := range []string{title, fmt.Sprintf("第%d話 %s", i+1, title)} {
			if links := byTitle[key]; len(links) > 0 {
				item.Parts[i].EPUBHref = links[0]
				byTitle[key] = links[1:]
				break
			}
		}
	}
}

func (s *scan) narou() error {
	novels, err := listing(s, novelListing, parseNovels)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, novel := range novels {
		for _, name := range []string{novel.Site, novel.Folder} {
			if !fs.ValidPath(name) || path.Base(name) != name || ignored(name) {
				return errors.New("invalid narou directory")
			}
		}
		item := model.Item{
			ID: novel.id(), Collection: model.CollectionNarou,
			Title: novel.Title, Authors: []string{novel.Author}, Date: publicationDate(novel.FirstPost), Tags: novel.Tags,
		}
		dir := novel.dir()
		entries, err := fs.ReadDir(s.fs, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() || !strings.HasPrefix(name, "[") || !strings.Contains(name, "]") {
				continue
			}
			format := model.Format(strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")))
			if format == model.FormatEPUB || format == model.FormatMOBI {
				item.Files = append(item.Files, model.File{Format: format, Path: path.Join(dir, name)})
			}
		}
		toc := path.Join(dir, "toc.yaml")
		stamp, err := s.fileStamp(toc)
		if err != nil {
			return err
		}
		if err := s.add(item, "toc:"+stamp, func(it *model.Item) error {
			contents, err := readTOC(s.fs, toc)
			if err != nil {
				return err
			}
			it.Synopsis = contents.Story
			for _, episode := range contents.Subtitles {
				it.Parts = append(it.Parts, model.Part{ID: episode.Index, Title: episode.Subtitle})
			}
			for _, file := range it.Files {
				if file.Format == model.FormatEPUB {
					s.narouEPUB(file.Path, it)
					break
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
