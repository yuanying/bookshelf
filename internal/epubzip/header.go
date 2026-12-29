// Package epubzip writes the common EPUB container pointing at book.opf.
package epubzip

import (
	"archive/zip"
	"hash/crc32"
	"io"
)

const container = `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
<rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`

// EPUB requires mimetype first, uncompressed and without extra fields.
func Header(z *zip.Writer) error {
	const mime = "application/epub+zip"
	w, err := z.CreateRaw(&zip.FileHeader{
		Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)),
		CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime)),
	})
	if err != nil {
		return err
	}
	if _, err = io.WriteString(w, mime); err != nil {
		return err
	}
	w, err = z.Create("META-INF/container.xml")
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, container)
	return err
}
