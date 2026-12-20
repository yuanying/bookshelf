package text_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/testanko"
	"github.com/yuanying/bookshelf/internal/text"
)

func put(t *testing.T, root, name, data string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, root string) *catalog.Index {
	t.Helper()
	idx, err := catalog.Open(root, filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestEPUBRendersHeadingsParagraphsAndRubyInSpineOrder(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf": `<package><manifest><item id="a" href="a.xhtml"/><item id="b" href="b.xhtml"/>
		<item id="nav" href="nav.xhtml" properties="nav"/><item id="end" href="end.xhtml"/></manifest>
		<spine><itemref idref="b"/><itemref idref="a"/><itemref idref="end"/></spine></package>`,
		"nav.xhtml": `<nav><a href="b.xhtml">第一章</a><a href="a.xhtml">終章</a></nav>`,
		"end.xhtml": `<p>奥付</p>`,
		"b.xhtml": `<html><head><title>非表示</title></head><body><h2>第<b>一</b>章</h2>
		<p>朝の<ruby><rb>湖</rb><rp>(</rp><rt>みずうみ</rt><rp>)</rp></ruby>。</p>
		<img alt="挿絵"/><svg><title>表紙</title></svg><script>skip()</script></body></html>`,
		"a.xhtml": "<p>the\n  end</p><p>完</p>",
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	put(t, root, "kindle/novel.epub", buf.String())
	idx := scan(t, root)
	books, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(books.Items) != 1 {
		t.Fatal(books, err)
	}
	page, err := (text.Reader{Index: idx}).Item(t.Context(), books.Items[0].ID, "")
	if err != nil || page.Text != "# 第一章\n朝の湖（みずうみ）。\n# 終章\nthe end\n完\n奥付\n" || page.NextCursor != "" {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestNarouReadsCurrentEpisodeFilesAndNotesInTOCOrder(t *testing.T) {
	root := t.TempDir()
	put(t, root, "narou/.narou/database.yaml", "1: {sitename: S, file_title: 42 Book}")
	const dir = "narou/小説データ/S/42 Book/"
	put(t, root, dir+"toc.yaml", `subtitles:
- {index: '99887766554433221100', subtitle: 朝！, file_subtitle: 朝}
- {index: '1', subtitle: 夜, file_subtitle: 夜}
`)
	put(t, root, dir+"本文/99887766554433221100 朝.yaml", `element: {introduction: 前, body: '<p>海</p>', postscript: 後}`)
	put(t, root, dir+"本文/1 旧.yaml", `element: {body: 旧版}`)
	put(t, root, dir+"本文/1 夜.yaml", `element: {body: '<p>月</p>'}`)
	put(t, root, dir+"Book.txt", "注記")
	page, err := (text.Reader{Index: scan(t, root)}).Item(t.Context(), "narou:S:42", "")
	if err != nil || page.Text != "# 朝！\n前\n海\n後\n# 夜\n月\n" {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func row(no, good int) testanko.Work {
	return testanko.Work{No: no, Title: fmt.Sprintf("旅%d", no), Author: "空", Good: good, Date: "2023-01-02 03:04:05"}
}

func TestSearchJoinsMatchingStoriesInRatingOrder(t *testing.T) {
	root := t.TempDir()
	put(t, root, testanko.Path, testanko.DB(t, row(1, 3), row(2, 4), row(3, 2)))
	put(t, root, "yukkuri/db/ss/00/1/index.txt", base64.StdEncoding.EncodeToString([]byte("川")))
	put(t, root, "yukkuri/db/ss/00/2/index.txt", base64.StdEncoding.EncodeToString([]byte("風 &amp; 山<br />海")))
	put(t, root, "yukkuri/db/ss/00/1/index.html", `<a href="published/src/sky.jpg"></a>`)
	put(t, root, "yukkuri/db/ss/00/1/sky.jpg", "sky")
	put(t, root, "yukkuri/db/ss/00/2/index.html", `<a href="published/src/a.jpg"></a><a href="published/src/b.jpg"></a>`)
	put(t, root, "yukkuri/db/ss/00/2/a.jpg", "a")
	put(t, root, "yukkuri/db/ss/00/2/b.jpg", "b")
	page, err := (text.Reader{Index: scan(t, root)}).Search(t.Context(), catalog.SearchParams{Collection: "yukkuri", Sort: "rating", MinRating: new(3)})
	want := "# 旅2\n作者: 空\n日時: 2023-01-02 03:04:05\ngood: 4\n風 & 山\n海\n［挿絵 1］\n［挿絵 2］\n" +
		"# 旅1\n作者: 空\n日時: 2023-01-02 03:04:05\ngood: 3\n川\n［挿絵 1］\n"
	if err != nil || page.Text != want {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestPagesRejoinWithoutSplittingUTF8AndRejectChangedText(t *testing.T) {
	root := t.TempDir()
	put(t, root, testanko.Path, testanko.DB(t, row(1, 0)))
	const source = "yukkuri/db/ss/00/1/index.txt"
	body := strings.Repeat("朝🌅", 150000)
	put(t, root, source, base64.StdEncoding.EncodeToString([]byte(body)))
	reader := text.Reader{Index: scan(t, root)}
	first, err := reader.Item(t.Context(), "yukkuri:1", "")
	if err != nil || first.NextCursor == "" || len(first.Text) > 1<<20 || !utf8.ValidString(first.Text) {
		t.Fatalf("first page: %d bytes, cursor %q, %v", len(first.Text), first.NextCursor, err)
	}
	last, err := reader.Item(t.Context(), "yukkuri:1", first.NextCursor)
	if err != nil || last.NextCursor != "" || first.Text+last.Text != "# 旅1\n作者: 空\n日時: 2023-01-02 03:04:05\ngood: 0\n"+body+"\n" {
		t.Fatalf("incorrect join: %d + %d bytes, %v", len(first.Text), len(last.Text), err)
	}
	put(t, root, source, base64.StdEncoding.EncodeToString([]byte("夕"+body[len("朝"):])))
	if _, err := reader.Item(t.Context(), "yukkuri:1", first.NextCursor); !errors.Is(err, text.ErrInvalidCursor) {
		t.Fatalf("changed body: %v", err)
	}
}
