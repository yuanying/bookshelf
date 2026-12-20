package epub

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/text"
	"golang.org/x/net/html"
)

func (b *book) chapter(ctx context.Context, idx *catalog.Index, id string, hit catalog.Hit) error {
	var body strings.Builder
	fmt.Fprintf(&body, `<h1>%s</h1><p class="meta">作者: %s　日時: %s　good: %d　ジャンル: %s</p>`,
		escape(hit.Title), escape(strings.Join(hit.Authors, "、")), hit.Date.Format(time.DateTime), *hit.Rating, escape(strings.Join(hit.Tags, "、")))
	story, err := text.ReadStory(ctx, idx, hit.ID)
	if errors.Is(err, fs.ErrNotExist) {
		body.WriteString("<p>本文未取得</p>")
	} else if err != nil {
		return err
	} else {
		if err := writeBody(&body, story.HTML); err != nil {
			return err
		}
		for i, name := range story.Images {
			key := fmt.Sprintf("%s-img%d", id, i+1)
			src, err := b.image(idx.FS(), key, path.Join(story.Dir, name))
			if errors.Is(err, fs.ErrNotExist) {
				body.WriteString("<p>画像未取得</p>")
				continue
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(&body, `<p><img src="%s" alt="挿絵%d"/></p>`, src, i+1)
		}
	}
	return b.add(id+".xhtml", page(hit.Title, body.String()))
}

func writeBody(out *strings.Builder, source string) error {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return err
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			_ = xml.EscapeText(out, []byte(n.Data))
			return
		}
		switch n.Data {
		case "head", "script", "style", "template", "svg":
			return
		case "br", "hr":
			out.WriteString("<br/>")
		case "p", "div", "li", "blockquote":
			defer out.WriteString("<br/>")
		}
		for child := range n.ChildNodes() {
			visit(child)
		}
	}
	out.WriteString("<div>")
	visit(doc)
	out.WriteString("</div>")
	return nil
}

var imageTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
}

func (b *book) image(books fs.FS, id, name string) (string, error) {
	ext := strings.ToLower(path.Ext(name))
	mediaType, ok := imageTypes[ext]
	if !ok {
		return "", fs.ErrNotExist
	}
	f, err := books.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	src := id + ext
	w, err := b.zip.CreateHeader(&zip.FileHeader{Name: src, Method: zip.Store})
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(w, f); err != nil {
		return "", err
	}
	fmt.Fprintf(&b.manifest, `<item id="%s" href="%s" media-type="%s"/>`, id, src, mediaType)
	return src, nil
}
