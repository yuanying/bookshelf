package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/yuanying/bookshelf/internal/catalog"
)

func coverShelf(t *testing.T) http.Handler {
	t.Helper()
	book := fixtureBook{title: "灯台", author: "汐見 航", date: "2024-01-01", identifier: "urn:asin:B0FIXTURE1", cover: true,
		chapters: []fixtureChapter{{"一", "<p>本文</p>"}}}
	photo, plain := book, book
	photo.coverPhoto, photo.identifier = true, "urn:asin:B0FIXTURE2"
	plain.cover, plain.identifier = false, "urn:asin:B0FIXTURE3"
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "kindle"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, book := range map[string]fixtureBook{"titled.epub": book, "photo.epub": photo, "plain.epub": plain} {
		if err := os.WriteFile(filepath.Join(root, "kindle", name), fixtureEPUB(t, book), 0600); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := catalog.Open(root, filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	return newHandler(idx, nil, protection{web: func(next http.Handler) http.Handler { return next }})
}

func TestNarouServesTheLegacyOPFCoverAlongsideYAMLMetadata(t *testing.T) {
	const base = "narou/小説データ/カクヨム/123 庭/"
	_, h := downloadShelf(t, map[string]string{
		"narou/.narou/database.yaml": "1:\n  title: 庭\n  sitename: カクヨム\n  file_title: 123 庭\n",
		base + "toc.yaml":            "story: 夜の庭",
		base + "[椿] 庭.epub":          string(fixtureEPUB(t, fixtureBook{title: "庭", coverPhoto: true})),
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/narou:カクヨム:123/cover?w=160", nil))
	if cfg, err := jpeg.DecodeConfig(w.Body); err != nil || cfg.Width != 160 {
		t.Fatalf("thumbnail: %d %+v %v", w.Code, cfg, err)
	}
}

func TestCoverComesFromInsideTheEPUB(t *testing.T) {
	h := coverShelf(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/kindle:asin:B0FIXTURE1/cover", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !bytes.Contains(w.Body.Bytes(), []byte("汐見 航")) {
		t.Fatalf("cover = %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/kindle:asin:B0FIXTURE3/cover", nil))
	if w.Code != 404 || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("book without a cover = %d %s", w.Code, w.Body)
	}
}

func TestSearchTellsWhichBooksHaveACover(t *testing.T) {
	h := coverShelf(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search", nil))
	var page struct {
		Items []struct{ ID, Cover string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Items) != 3 {
		t.Fatalf("search = %s, %v", w.Body, err)
	}
	for _, item := range page.Items {
		if (item.Cover != "") != (item.ID != "kindle:asin:B0FIXTURE3") {
			t.Errorf("%s: cover = %q", item.ID, item.Cover)
		}
	}
}

func TestCoverShrinksToTheRequestedWidthKeepingItsShape(t *testing.T) {
	h := coverShelf(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/kindle:asin:B0FIXTURE2/cover?w=320", nil))
	small, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
	if w.Code != 200 || err != nil || small.Width != 320 || small.Height != 480 {
		t.Fatalf("small cover = %d %+v %v", w.Code, small, err)
	}
}

// Each width is cached, so a caller must not be able to ask for every width there is.
func TestCoverRefusesWidthsOutsideTheOfferedOnes(t *testing.T) {
	w := httptest.NewRecorder()
	coverShelf(t).ServeHTTP(w, httptest.NewRequest("GET", "/api/items/kindle:asin:B0FIXTURE2/cover?w=321", nil))
	if w.Code != 400 {
		t.Fatalf("arbitrary width = %d", w.Code)
	}
}

func TestUnchangedCoverIsNotSentAgain(t *testing.T) {
	h := coverShelf(t)
	const url = "/api/items/kindle:asin:B0FIXTURE2/cover?w=160"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	tag := w.Header().Get("ETag")
	again := httptest.NewRequest("GET", url, nil)
	again.Header.Set("If-None-Match", tag)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, again)
	if tag == "" || w.Code != 304 || w.Body.Len() != 0 {
		t.Fatalf("revalidation with %q = %d, %d bytes", tag, w.Code, w.Body.Len())
	}
}

func TestMixedSearchOnlyOffersStoriesForNavigation(t *testing.T) {
	_, h := downloadShelf(t, map[string]string{
		"kindle/book.epub":      string(fixtureEPUB(t, fixtureBook{title: "港の物語"})),
		"yukkuri/db/raw/1.html": `<table><tr><td><img src="icoBadge"></td><td>anko1</td><td><a>港の物語</a></td><td></td><td></td><td></td><td></td><td>5</td><td></td><td></td><td></td><td></td><td></td><td>23/01/02 00:00:00</td></tr></table>`,
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/yukkuri:1/neighbors?query=港の物語", nil))
	var got struct {
		Total      int
		Prev, Next *struct{ ID string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Total != 1 || got.Prev != nil || got.Next != nil {
		t.Fatalf("neighbors: %d %s", w.Code, w.Body)
	}
}

func TestOneStoryOpensAsAVerticalBookWithItsIllustration(t *testing.T) {
	const row = `<tr><td><img src="icoBadge"></td><td>anko7</td><td><a>丘</a></td><td></td><td></td><td></td><td><a>青井</a></td>
<td>3</td><td></td><td></td><td></td><td></td><td></td><td>24/03/01 12:34:56</td></tr>`
	_, h := downloadShelf(t, map[string]string{
		"yukkuri/db/raw/1.html":         "<table>" + row + "</table>",
		"yukkuri/db/ss/00/7/index.txt":  base64.StdEncoding.EncodeToString([]byte(`朝<br>夕`)),
		"yukkuri/db/ss/00/7/index.yaml": ":images: [丘.png]",
		"yukkuri/db/ss/00/7/丘.png":      "image",
		"kindle/雲.epub":                 string(fixtureEPUB(t, fixtureBook{title: "雲"})),
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/yukkuri:7/story.epub", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("story = %d %s", w.Code, w.Body)
	}
	files := fstest.MapFS{"story.epub": {Data: w.Body.Bytes()}}
	f, err := files.Open("story.epub")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	book, err := catalog.ReadEPUB(f)
	if err != nil || len(book.Spine) != 2 || book.Spine[1].Title != "丘" {
		t.Fatalf("spine = %+v, %v", book, err)
	}
	chapter, err := fs.ReadFile(book, book.Spine[1].Path)
	if err != nil || !bytes.Contains(chapter, []byte("朝<br/>夕")) || !bytes.Contains(chapter, []byte("<img")) {
		t.Fatalf("chapter = %s, %v", chapter, err)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search?collection=kindle", nil))
	var page catalog.Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Items) != 1 {
		t.Fatalf("kindle = %s, %v", w.Body, err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/"+string(page.Items[0].ID)+"/story.epub", nil))
	if w.Code != 404 {
		t.Fatalf("a book that is not a story = %d %s", w.Code, w.Body)
	}
}
