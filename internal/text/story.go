// Package text returns bookshelf items as concatenable UTF-8 text.
package text

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"golang.org/x/net/html"
)

type Story struct {
	Dir    string
	HTML   string
	Images []string
}

func readBody(books fs.FS, id model.ItemID) (Story, error) {
	dir, err := catalog.StoryDir(id)
	if err != nil {
		return Story{}, err
	}
	data, err := fs.ReadFile(books, path.Join(dir, "index.txt"))
	if err != nil {
		return Story{}, err
	}
	body, err := base64.StdEncoding.DecodeString(string(data))
	if err != nil {
		return Story{}, err
	}
	if !utf8.Valid(body) {
		return Story{}, errors.New("invalid UTF-8 in yukkuri story")
	}
	return Story{Dir: dir, HTML: string(body)}, nil
}

// ReadStory returns the original HTML fragment and local image names relative to Dir.
func ReadStory(ctx context.Context, idx *catalog.Index, id model.ItemID) (Story, error) {
	books := idx.FS()
	story, err := readBody(books, id)
	if err != nil {
		return Story{}, err
	}
	page, err := fs.ReadFile(books, path.Join(story.Dir, "index.html"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Story{}, err
	}
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return Story{}, err
	}
	var names []string
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" {
			continue
		}
		for _, a := range node.Attr {
			if a.Key == "href" {
				if _, name, ok := strings.Cut(a.Val, "published/src/"); ok {
					names = append(names, name)
				}
				break
			}
		}
	}
	attached, err := idx.StoryAttachments(ctx, id)
	if err != nil {
		return Story{}, err
	}
	for _, name := range attached {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `/\`) {
			continue
		}
		info, err := fs.Stat(books, path.Join(story.Dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Story{}, err
		}
		if info.Mode().IsRegular() {
			story.Images = append(story.Images, name)
		}
	}
	return story, nil
}
