// Package text returns bookshelf items as concatenable UTF-8 text.
package text

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"go.yaml.in/yaml/v3"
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
func ReadStory(books fs.FS, id model.ItemID) (Story, error) {
	story, err := readBody(books, id)
	if err != nil {
		return Story{}, err
	}
	meta, err := fs.ReadFile(books, path.Join(story.Dir, "index.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return story, nil
	}
	if err != nil {
		return Story{}, err
	}
	var index struct {
		Images []string `yaml:":images"`
	}
	if err := yaml.Unmarshal(meta, &index); err != nil {
		return Story{}, err
	}
	for _, name := range index.Images {
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `/\`) {
			return Story{}, fs.ErrInvalid
		}
	}
	story.Images = index.Images
	return story, nil
}
