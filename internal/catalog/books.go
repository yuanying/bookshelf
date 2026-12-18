package catalog

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/yuanying/bookshelf/internal/model"
)

func ignored(name string) bool {
	return strings.HasPrefix(name, ".") || name == "__MACOSX" || name == "refs" || strings.HasPrefix(name, "AozoraEpub3-")
}

func (s *scan) books(collection model.Collection) error {
	root := string(collection)
	books := make(map[model.ItemID]model.Item)
	err := fs.WalkDir(s.fs, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if name == root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if ignored(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := path.Ext(name)
		format := model.Format(strings.ToLower(strings.TrimPrefix(ext, ".")))
		supported := format == model.FormatEPUB ||
			collection == model.CollectionTech && format == model.FormatPDF ||
			collection == model.CollectionComics && format == model.FormatZIP
		if !supported {
			return nil
		}
		sum, err := cachedFile(s, name, func() (string, error) {
			f, err := s.fs.Open(name)
			if err != nil {
				return "", err
			}
			defer func() { _ = f.Close() }()
			digest := sha256.New()
			if _, err := io.Copy(digest, f); err != nil {
				return "", err
			}
			return fmt.Sprintf("%x", digest.Sum(nil)), nil
		})
		if err != nil {
			return err
		}
		id := model.ItemID(string(collection) + ":" + sum)
		title := strings.TrimSuffix(d.Name(), ext)
		item := model.Item{ID: id, Collection: collection, Title: title, Files: []model.File{{Format: format, Path: name}}}
		if author, rest, ok := strings.Cut(strings.TrimPrefix(title, "["), "]"); strings.HasPrefix(title, "[") && ok {
			item.Authors = []string{strings.TrimSpace(author)}
			item.Title = strings.TrimSpace(rest)
		}
		if format == model.FormatEPUB {
			mobi := strings.TrimSuffix(name, ext) + ".mobi"
			if info, err := fs.Stat(s.fs, mobi); err == nil && info.Mode().IsRegular() {
				item.Files = append(item.Files, model.File{Format: model.FormatMOBI, Path: mobi})
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if len(item.Files) > len(books[id].Files) {
			books[id] = item
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, item := range books {
		var read func(*model.Item) error
		if item.Files[0].Format == model.FormatEPUB {
			read = s.epub
		}
		if err := s.add(item, "", read); err != nil {
			return err
		}
	}
	return nil
}
