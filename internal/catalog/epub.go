package catalog

import (
	"archive/zip"
	"cmp"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
)

type manifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	Properties string `xml:"properties,attr"`
}

type opf struct {
	Title       string   `xml:"metadata>title"`
	Authors     []string `xml:"metadata>creator"`
	Publisher   string   `xml:"metadata>publisher"`
	Date        string   `xml:"metadata>date"`
	Identifiers []string `xml:"metadata>identifier"`
	Description string   `xml:"metadata>description"`
	Subjects    []string `xml:"metadata>subject"`
	Meta        []struct {
		Name    string `xml:"name,attr"`
		Content string `xml:"content,attr"`
	} `xml:"metadata>meta"`
	Manifest []manifestItem `xml:"manifest>item"`
	Spine    struct {
		TOC   string `xml:"toc,attr"`
		Items []struct {
			ID string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func publicationDate(value string) *time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05 -07:00", time.DateOnly, "2006-01", "2006"} {
		if date, err := time.ParseInLocation(layout, strings.TrimSpace(value), japan); err == nil {
			return &date
		}
	}
	return nil
}

func archivePath(base, href string) string {
	file, _ := archiveReference(base, href)
	return file
}

func archiveReference(base, href string) (string, string) {
	u, err := url.Parse(href)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || path.IsAbs(u.Path) {
		return "", ""
	}
	name := path.Join(path.Dir(base), u.Path)
	if !fs.ValidPath(name) {
		return "", ""
	}
	return name, u.Fragment
}

func readXML(book *zip.Reader, name string, target any) error {
	f, err := book.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	dec := xml.NewDecoder(io.LimitReader(f, 8<<20))
	dec.Entity = xml.HTMLEntity
	return dec.Decode(target)
}

type EPUB struct {
	*zip.Reader
	Spine []Chapter
	toc   []model.Part
	pkg   opf
	cover string
}

type Chapter struct {
	Path  string
	Title string
}

func (c Chapter) Resolve(href string) string {
	return archivePath(c.Path, href)
}

// ReadEPUB resolves the spine and its optional navigation titles. Keep f open while reading.
func ReadEPUB(f fs.File) (*EPUB, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	reader, ok := f.(io.ReaderAt)
	if !ok {
		return nil, errors.New("EPUB must support random access")
	}
	book, err := zip.NewReader(reader, info.Size())
	if err != nil {
		return nil, err
	}
	epub := &EPUB{Reader: book}
	var container struct {
		Root struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := readXML(book, "META-INF/container.xml", &container); err != nil {
		return nil, err
	}
	name := container.Root.Path
	pkg := &epub.pkg
	if err := readXML(book, name, pkg); err != nil {
		return nil, err
	}
	var coverID, nav string
	for _, meta := range pkg.Meta {
		if meta.Name == "cover" {
			coverID = meta.Content
		}
	}
	paths := make(map[string]string)
	for _, entry := range pkg.Manifest {
		file := archivePath(name, entry.Href)
		paths[entry.ID] = file
		properties := strings.Fields(entry.Properties)
		if slices.Contains(properties, "cover-image") || (coverID != "" && entry.ID == coverID && epub.cover == "") {
			epub.cover = file
		}
		if slices.Contains(properties, "nav") {
			nav = file
		}
	}
	labels := make(map[string]string)
	for _, toc := range []string{nav, paths[pkg.Spine.TOC]} {
		if toc == "" {
			continue
		}
		var doc navigation
		if err := readXML(book, toc, &doc); err != nil {
			continue
		}
		for _, link := range doc.Links {
			file, fragment := archiveReference(toc, link.Href)
			title := strings.TrimSpace(link.Title)
			if file == "" || title == "" {
				continue
			}
			href := file
			if fragment != "" {
				href += "#" + fragment
			}
			epub.toc = append(epub.toc, model.Part{ID: href, Title: title})
			if labels[file] == "" {
				labels[file] = title
			}
		}
		if len(epub.toc) > 0 {
			break
		}
	}
	for _, ref := range pkg.Spine.Items {
		if file := paths[ref.ID]; file != "" {
			epub.Spine = append(epub.Spine, Chapter{Path: file, Title: labels[file]})
		}
	}
	return epub, nil
}

// CoverImage returns the OPF-designated archive entry, not the first illustration.
func (book *EPUB) CoverImage() (*zip.File, error) {
	for _, entry := range book.File {
		if book.cover != "" && entry.Name == book.cover {
			return entry, nil
		}
	}
	return nil, fs.ErrNotExist
}

func (s *scan) epub(item *model.Item) error {
	f, err := s.fs.Open(item.Files[0].Path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	book, err := ReadEPUB(f)
	if err != nil {
		return err
	}
	pkg := &book.pkg
	item.Title = cmp.Or(strings.TrimSpace(pkg.Title), item.Title)
	if len(pkg.Authors) > 0 {
		item.Authors = pkg.Authors
	}
	item.Publisher = pkg.Publisher
	item.Date = publicationDate(pkg.Date)
	item.Identifiers = pkg.Identifiers
	item.Synopsis = pkg.Description
	item.Tags = pkg.Subjects
	if cover, err := book.CoverImage(); err == nil {
		item.Cover = cover.Name
	}
	item.Parts = book.toc
	return nil
}

type navigation struct{ Links []link }
type link struct{ Href, Title string }

// Both EPUB 3 anchors and EPUB 2 NCX navPoints may nest under arbitrary lists.
func (n *navigation) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var label string
	inTOC := start.Name.Local == "nav"
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.EndElement:
			if t.Name.Local == "nav" || t.Name.Local == "navMap" {
				inTOC = false
			}
			if t.Name == start.Name {
				return nil
			}
		case xml.StartElement:
			switch t.Name.Local {
			case "nav":
				for _, attr := range t.Attr {
					if attr.Name.Local == "type" && slices.Contains(strings.Fields(attr.Value), "toc") {
						inTOC = true
					}
				}
			case "navMap":
				inTOC = true
			case "navPoint":
				label = ""
			}
			if !inTOC {
				continue
			}
			switch t.Name.Local {
			case "text":
				if err := d.DecodeElement(&label, &t); err != nil {
					return err
				}
			case "content":
				for _, a := range t.Attr {
					if a.Name.Local == "src" {
						n.Links = append(n.Links, link{a.Value, label})
					}
				}
			case "a":
				var title strings.Builder
				for {
					token, err := d.Token()
					if err != nil {
						return err
					}
					if text, ok := token.(xml.CharData); ok {
						title.Write(text)
					}
					if end, ok := token.(xml.EndElement); ok && end.Name == t.Name {
						break
					}
				}
				for _, a := range t.Attr {
					if a.Name.Local == "href" {
						n.Links = append(n.Links, link{a.Value, title.String()})
					}
				}
			}
		}
	}
}
