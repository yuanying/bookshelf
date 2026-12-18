package catalog

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/yuanying/bookshelf/internal/model"
)

func ignored(name string) bool {
	return strings.HasPrefix(name, ".") || name == "__MACOSX" || name == "refs" || strings.HasPrefix(name, "AozoraEpub3-")
}

var kindleASIN = regexp.MustCompile(`^B0[A-Z0-9]{8}$`)

func (s *scan) kindleBook(item model.Item) (model.Item, error) {
	return cachedFile(s, item.Files[0].Path, "opf:", func() (model.Item, error) {
		if err := s.epub(&item); err != nil {
			return model.Item{}, err
		}
		for _, identifier := range item.Identifiers {
			asin := strings.TrimPrefix(strings.TrimSpace(identifier), "urn:asin:")
			if kindleASIN.MatchString(asin) {
				item.ID = model.ItemID("kindle:asin:" + asin)
				break
			}
		}
		return item, nil
	})
}

func (s *scan) contentHash(name string) (string, error) {
	return cachedFile(s, name, "", func() (string, error) {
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
}

func (s *scan) books(collection model.Collection) error {
	root := string(collection)
	var candidates []model.Item
	asinCounts := make(map[model.ItemID]int)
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
		title := strings.TrimSuffix(d.Name(), ext)
		item := model.Item{Collection: collection, Title: title, Files: []model.File{{Format: format, Path: name}}}
		if author, rest, ok := strings.Cut(strings.TrimPrefix(title, "["), "]"); strings.HasPrefix(title, "[") && ok {
			item.Authors = []string{strings.TrimSpace(author)}
			item.Title = strings.TrimSpace(rest)
		}
		if collection == model.CollectionKindle {
			item, err = s.kindleBook(item)
			if err != nil {
				return err
			}
			if item.ID != "" {
				asinCounts[item.ID]++
			}
		}
		if format == model.FormatEPUB {
			mobi := strings.TrimSuffix(name, ext) + ".mobi"
			if info, err := fs.Stat(s.fs, mobi); err == nil && info.Mode().IsRegular() {
				item.Files = append(item.Files, model.File{Format: model.FormatMOBI, Path: mobi})
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		candidates = append(candidates, item)
		return nil
	})
	if err != nil {
		return err
	}
	books := make(map[model.ItemID]model.Item)
	for _, item := range candidates {
		if asinCounts[item.ID] != 1 {
			sum, err := s.contentHash(item.Files[0].Path)
			if err != nil {
				return err
			}
			item.ID = model.ItemID(root + ":" + sum)
		}
		if len(item.Files) > len(books[item.ID].Files) {
			books[item.ID] = item
		}
	}
	for _, item := range books {
		var read func(*model.Item) error
		if collection != model.CollectionKindle && item.Files[0].Format == model.FormatEPUB {
			read = s.epub
		}
		if err := s.add(item, "", read); err != nil {
			return err
		}
	}
	return nil
}
