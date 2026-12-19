package text

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

type part struct {
	strings.Builder
	title  string
	images []illustration
}

type illustration struct {
	offset int
	name   string
}

func (p *part) image(name string) { p.images = append(p.images, illustration{p.Len(), name}) }

type visitPart func(fs.FS, *part) error

func render(id model.ItemID, prefix string, write func(string) error) visitPart {
	var number int
	return func(_ fs.FS, p *part) error {
		body := p.String()
		start := 0
		if p.title != "" && (body != "" || len(p.images) > 0) && !strings.HasPrefix(body, "# ") {
			if err := write("# " + p.title + "\n"); err != nil {
				return err
			}
			if strings.HasPrefix(body, p.title+"\n") && (len(p.images) == 0 || p.images[0].offset >= len(p.title)+1) {
				start = len(p.title) + 1
			}
		}
		for _, im := range p.images {
			if err := write(body[start:im.offset]); err != nil {
				return err
			}
			number++
			link := ""
			if prefix != "" {
				link = fmt.Sprintf(": %s/items/%s/images/%d", prefix, url.PathEscape(string(id)), number)
			}
			if err := write(fmt.Sprintf("［挿絵 %d%s］\n", number, link)); err != nil {
				return err
			}
			start = im.offset
		}
		return write(body[start:])
	}
}

// Image returns one illustration and its source name in the order used by Reader.Item.
func Image(ctx context.Context, idx *catalog.Index, id model.ItemID, number int) ([]byte, string, error) {
	if number < 1 {
		return nil, "", fs.ErrNotExist
	}
	var data []byte
	var name string
	item, err := idx.GetItem(ctx, id)
	if err != nil {
		return nil, "", err
	}
	err = walkItem(ctx, idx, item, func(files fs.FS, p *part) error {
		if number > len(p.images) {
			number -= len(p.images)
			return nil
		}
		name = p.images[number-1].name
		f, err := files.Open(name)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		const limit = 32 << 20
		data, err = io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return err
		}
		if len(data) > limit {
			return fs.ErrNotExist
		}
		return fs.SkipAll
	})
	if errors.Is(err, fs.SkipAll) {
		return data, name, nil
	}
	if err == nil || errors.Is(err, ErrUnsupported) {
		err = fs.ErrNotExist
	}
	return nil, "", err
}

var icode = regexp.MustCompile(`/icode/i?([0-9]+)/?$`)

func narouImage(books fs.FS, dir, src string) string {
	u, err := url.Parse(src)
	if err != nil {
		return ""
	}
	if strings.HasSuffix(u.Hostname(), ".mitemin.net") {
		match := icode.FindStringSubmatch(u.Path)
		if match == nil {
			return ""
		}
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".gif", ".webp"} {
			name := path.Join(dir, "i"+match[1]+ext)
			if _, err := fs.Stat(books, name); err == nil {
				return name
			}
		}
	} else if !u.IsAbs() && u.Host == "" && fs.ValidPath(u.Path) && path.Dir(u.Path) == "挿絵" {
		return path.Join(dir, path.Base(u.Path))
	}
	return ""
}
