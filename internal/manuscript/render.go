// Package manuscript converts one immutable work directory without interpreting author HTML.
package manuscript

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	bodyFile  = "本文.md"
	notesFile = "覚え書き.md"
)

type Info struct {
	Author    string
	Published time.Time
	// Optional URL up to and including /images, without a trailing slash.
	ImageURL     string
	ImageVersion int // When nonzero, pin illustration links to this handoff.
}

type Fields struct{ Title, CoverPath, Theme, Contest, Series, Synopsis string }
type Issue struct {
	File     string
	Line     int
	Blocking bool
	Message  string
}
type Image struct {
	MediaType string
	Data      []byte
}
type Result struct {
	Fields
	Issues                            []Issue
	EPUB, HTML                        []byte
	Text                              string
	CoverName                         string
	body, withReadings, plainReadings string
	Cover                             Image
	Images                            []Image // Body occurrences in reading order, starting with illustration 1.
}

// RetainedBytes estimates the payload of a cached publication. Count shared
// images per occurrence to avoid underestimating the size of repeated assets.
func (r Result) RetainedBytes() int {
	n := cap(r.EPUB) + cap(r.HTML) + cap(r.Cover.Data) + len(r.Text) + len(r.body) + len(r.withReadings) + len(r.plainReadings)
	n += len(r.Title) + len(r.CoverName) + len(r.CoverPath) + len(r.Theme) + len(r.Contest) + len(r.Series) + len(r.Synopsis)
	n += cap(r.Images)*48 + cap(r.Issues)*48
	for _, image := range r.Images {
		n += cap(image.Data)
	}
	for _, issue := range r.Issues {
		n += len(issue.Message) + len(issue.File)
	}
	return n
}

func (r Result) Publishable() bool {
	for _, i := range r.Issues {
		if i.Blocking {
			return false
		}
	}
	return len(r.EPUB) > 0
}

type renderer struct {
	Result
	info      Info
	files     fs.FS
	dirs      map[string]map[string]fs.DirEntry
	assets    []*asset
	byPath    map[string]*asset
	remaining int
	file      string
	line      int
	nav       strings.Builder
}

func (r *renderer) issue(block bool, message string) {
	r.Issues = append(r.Issues, Issue{r.file, r.line, block, message})
}

// Render reports source problems in Issues. A non-nil error indicates a conversion failure.
func Render(files fs.FS, info Info) (Result, error) {
	r := renderer{files: files, info: info, dirs: make(map[string]map[string]fs.DirEntry), byPath: make(map[string]*asset), remaining: 20 << 20}
	source := r.source(bodyFile)
	body := r.header(source)
	start := r.line
	if r.Title == "" {
		r.line = 1
		r.issue(true, "title に題を書いてください")
	}
	if r.Cover.Data == nil {
		r.Cover = titleCover(r.Title, info.Author)
	}
	r.line = start
	book, preview := r.convert(body)
	notes, previewNotes := r.convert(r.source(notesFile))
	if notes != "" {
		book += `<p><a href="notes.xhtml">覚え書き（ネタバレ）</a></p>`
		preview += `<p><a href="#notes">覚え書き（ネタバレ）</a></p><section id="notes"><h1>覚え書き</h1>` + previewNotes + `</section>`
	}
	front := `<section><h1>` + escape(r.Title) + `</h1><p>` + escape(info.Author) + `</p></section>`
	if r.Cover.MediaType != "image/svg+xml" {
		front = `<section><img alt="表紙" src="` + r.Cover.dataURL() + `"/></section>` + front
	}
	r.HTML = []byte("<!DOCTYPE html>" + page(r.Title, front+preview))
	var err error
	r.EPUB, err = r.epub(book, notes)
	return r.Result, err
}

// Check each component before opening it. fs.Lstat alone follows links on
// filesystems without ReadLinkFS, including wrappers around other filesystems.
func (r *renderer) read(name string, max int64) ([]byte, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `\:`) {
		return nil, errors.New("作品内の相対パスを指定してください")
	}
	dir := "." // fs.FS root
	for part := range strings.SplitSeq(name, "/") {
		entries, ok := r.dirs[dir]
		if !ok {
			list, err := fs.ReadDir(r.files, dir)
			if err != nil {
				return nil, err
			}
			entries = make(map[string]fs.DirEntry, len(list))
			for _, e := range list {
				entries[e.Name()] = e
			}
			r.dirs[dir] = entries
		}
		e := entries[part]
		if e == nil {
			return nil, fs.ErrNotExist
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return nil, errors.New("シンボリックリンクは使えません")
		}
		if dir == "." {
			dir = part
		} else {
			dir += "/" + part
		}
		if dir == name && !e.Type().IsRegular() {
			return nil, errors.New("通常のファイルを指定してください")
		}
	}
	f, err := r.files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%d バイトの上限を超えています", max)
	}
	return b, err
}

func invalidXML(c rune) bool {
	return c < 32 && c != '\r' && c != '\n' && c != '\t' || c == 0xfffe || c == 0xffff
}

func (r *renderer) source(file string) string {
	r.file, r.line = file, 1
	b, err := r.read(file, 1<<20)
	if err != nil {
		if file != notesFile || !errors.Is(err, fs.ErrNotExist) {
			r.issue(true, "原稿を読めません: "+err.Error())
		}
		return ""
	}
	if !utf8.Valid(b) || bytes.ContainsFunc(b, invalidXML) {
		r.issue(true, "UTF-8 のテキストを使ってください")
		return ""
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(string(b), "\ufeff"))
}

func (r *renderer) header(s string) string {
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return s
	}
	var size int
	for line := range strings.SplitAfterSeq(rest, "\n") {
		if strings.TrimSuffix(line, "\n") == "---" {
			r.fields(rest[:size])
			r.line = 3 + strings.Count(rest[:size], "\n")
			return rest[size+len(line):]
		}
		size += len(line)
	}
	r.issue(true, "先頭の欄を --- で閉じてください")
	return s
}

func (r *renderer) fields(s string) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(s), &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		r.issue(true, "先頭の欄を YAML の対応表で書いてください")
		return
	}
	fields := map[string]*string{"title": &r.Title, "cover": &r.CoverPath, "theme": &r.Theme, "contest": &r.Contest, "series": &r.Series, "synopsis": &r.Synopsis}
	nodes := doc.Content[0].Content
	coverLine := 1
	for i := 0; i < len(nodes); i += 2 {
		k, v := nodes[i], nodes[i+1]
		r.line = k.Line + 1
		dst, known := fields[k.Value]
		if !known {
			r.issue(false, "知らない欄です: "+k.Value)
			continue
		}
		if dst == nil || v.Kind != yaml.ScalarNode || v.Tag == "!!binary" || strings.ContainsFunc(v.Value, invalidXML) {
			r.issue(true, "欄には文字列を一つだけ書いてください")
			continue
		}
		fields[k.Value] = nil
		if v.Tag != "!!null" {
			*dst = strings.TrimSpace(v.Value)
		}
		if k.Value == "cover" {
			coverLine = r.line
		}
	}
	r.line = coverLine
	if r.CoverPath != "" {
		if a := r.picture(r.CoverPath); a != nil {
			a.used = true
			r.Cover = a.Image
		}
	}
}
