// Package epub streams a selection of yukkuri stories as a vertical EPUB 3 book.
package epub

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
)

const container = `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
<rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`

const styles = `html { writing-mode: vertical-rl; -webkit-writing-mode: vertical-rl; -epub-writing-mode: vertical-rl; }
.meta { font-size: 0.8em; }
img { max-height: 100%; max-width: 100%; }`

const opf = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="uid">%s</dc:identifier><dc:title>%s</dc:title><dc:language>ja</dc:language>
<meta property="dcterms:modified">%s</meta></metadata>
<manifest>
<item id="style" href="style.css" media-type="text/css"/>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="cover" href="cover.xhtml" media-type="application/xhtml+xml"/>
%s</manifest>
<spine page-progression-direction="rtl"><itemref idref="cover"/>%s</spine>
</package>`

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func page(title, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="ja" lang="ja">
<head><title>` + escape(title) + `</title><link rel="stylesheet" href="style.css" type="text/css"/></head>
<body>` + body + `</body></html>`
}

type book struct {
	zip      *zip.Writer
	manifest strings.Builder
}

func (b *book) add(name, content string) error {
	w, err := b.zip.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, content)
	return err
}

// EPUB requires mimetype first, uncompressed and without extra fields.
func (b *book) mimetype() error {
	const mime = "application/epub+zip"
	w, err := b.zip.CreateRaw(&zip.FileHeader{
		Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)),
		CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime)),
	})
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, mime)
	return err
}

func Write(ctx context.Context, out io.Writer, idx *catalog.Index, title string, stories []catalog.Hit) error {
	b := book{zip: zip.NewWriter(out)}
	if err := b.mimetype(); err != nil {
		return err
	}
	if err := b.add("META-INF/container.xml", container); err != nil {
		return err
	}
	if err := b.add("style.css", styles); err != nil {
		return err
	}
	if err := b.add("cover.xhtml", page(title, `<section epub:type="cover"><h1>`+escape(title)+`</h1></section>`)); err != nil {
		return err
	}
	var spine, nav strings.Builder
	nav.WriteString(`<nav epub:type="toc"><h1>目次</h1><ol>`)
	for i, hit := range stories {
		if err := ctx.Err(); err != nil {
			return err
		}
		id := fmt.Sprintf("ss%d", i+1)
		if err := b.chapter(ctx, idx, id, hit); err != nil {
			return err
		}
		fmt.Fprintf(&b.manifest, `<item id="%[1]s" href="%[1]s.xhtml" media-type="application/xhtml+xml"/>`, id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, id)
		fmt.Fprintf(&nav, `<li><a href="%s.xhtml">%s</a></li>`, id, escape(hit.Title))
	}
	nav.WriteString(`</ol></nav>`)
	if err := b.add("nav.xhtml", page("目次", nav.String())); err != nil {
		return err
	}
	metadata := fmt.Sprintf(opf, rand.Text(), escape(title), time.Now().UTC().Format(time.RFC3339), b.manifest.String(), spine.String())
	if err := b.add("book.opf", metadata); err != nil {
		return err
	}
	return b.zip.Close()
}
