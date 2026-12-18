package catalog

import (
	"crypto/sha256"
	"errors"
	"fmt"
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
	return fs.WalkDir(s.fs, root, func(name string, d fs.DirEntry, err error) error {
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
		// File books have no universal identifier. Hash the root-relative primary
		// path, never its mtime, mount point or list of alternate formats.
		id := model.ItemID(fmt.Sprintf("%s:%x", collection, sha256.Sum256([]byte(name))))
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
			return s.add(item, "", s.epub)
		}
		return s.add(item, "", nil)
	})
}
