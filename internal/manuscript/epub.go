package manuscript

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/epubzip"
)

const styles = `html { writing-mode: vertical-rl; -webkit-writing-mode: vertical-rl; }
body { font-family: serif; line-height: 1.8; }
div { white-space: pre-wrap; }
.dots { text-emphasis: filled sesame; }
.combine { text-combine-upright: all; }
img { max-width: 90vw; max-height: 90vh; }
#notes:not(:target) { display: none; }`

func page(title, body string) string {
	return `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="ja" xml:lang="ja"><head><meta charset="utf-8"/><title>` + escape(title) + `</title><style>` + styles + `</style></head><body>` + body + `</body></html>`
}

func (r *renderer) epub(body, notes string) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	if err := epubzip.Header(z); err != nil {
		return nil, err
	}
	var manifest strings.Builder
	add := func(id, name, kind, props string, data []byte) error {
		if props != "" {
			props = ` properties="` + props + `"`
		}
		fmt.Fprintf(&manifest, `<item id="%s" href="%s" media-type="%s"%s/>`, id, name, kind, props)
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	coverName := "cover.svg"
	if r.Cover.MediaType == "image/svg+xml" {
		if err := add("cover-image", coverName, r.Cover.MediaType, "cover-image", r.Cover.Data); err != nil {
			return nil, err
		}
	}
	for _, a := range r.assets {
		if !a.used {
			continue
		}
		props := ""
		if a == r.byPath[r.CoverPath] {
			coverName = a.name
			props = "cover-image"
		}
		if err := add(a.id, a.name, a.MediaType, props, a.Data); err != nil {
			return nil, err
		}
	}
	r.CoverName = coverName
	cover := `<section epub:type="cover"><img src="` + coverName + `" alt="` + escape(r.Title+"　"+r.info.Author) + `"/></section>`
	nav := `<nav epub:type="toc"><h1>目次</h1><ol><li><a href="body.xhtml">` + escape(r.Title) + `</a></li>` + r.nav.String() + `</ol></nav>`
	spine := `<itemref idref="cover"/><itemref idref="body"/>`
	for _, p := range []struct{ id, title, content, props string }{{"cover", r.Title, cover, ""}, {"nav", "目次", nav, "nav"}, {"body", r.Title, body, ""}, {"notes", "覚え書き", notes, ""}} {
		if p.id == "notes" {
			if notes == "" {
				continue
			}
			spine += `<itemref idref="notes" linear="no"/>`
		}
		if err := add(p.id, p.id+".xhtml", "application/xhtml+xml", p.props, []byte(page(p.title, p.content))); err != nil {
			return nil, err
		}
	}
	date := r.info.Published.UTC().Format(time.RFC3339)
	opf := fmt.Sprintf(`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">%s</dc:identifier><dc:title>%s</dc:title><dc:creator>%s</dc:creator><dc:language>ja</dc:language><dc:date>%s</dc:date><meta property="dcterms:modified">%s</meta></metadata>
<manifest>%s</manifest><spine page-progression-direction="rtl">%s</spine></package>`, rand.Text(), escape(r.Title), escape(r.info.Author), date, date, manifest.String(), spine)
	w, err := z.Create("book.opf")
	if err != nil {
		return nil, err
	}
	if _, err = w.Write([]byte(opf)); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
