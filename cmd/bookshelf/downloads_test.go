package main

import (
	"encoding/base64"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
)

func downloadShelf(t *testing.T, files map[string]string) (*catalog.Index, http.Handler) {
	t.Helper()
	root := t.TempDir()
	for name, data := range files {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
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
	allow := func(next http.Handler) http.Handler { return next }
	return idx, newHandler(idx, nil, protection{web: allow, files: allow}, "")
}

func TestTextDownloadIncludesIllustrationsBeyondFirstPage(t *testing.T) {
	const dir = "yukkuri/db/ss/00/7/"
	body := strings.Repeat("波", 350000)
	idx, _ := downloadShelf(t, map[string]string{
		"yukkuri/db/raw/1.html": `<table><tr><td><img src="icoBadge"></td><td>anko7</td><td><a>丘</a></td><td></td><td></td><td></td><td><a>青井</a></td>
<td>3</td><td></td><td></td><td></td><td></td><td></td><td>24/03/01 12:34:56</td></tr></table>`,
		dir + "index.txt":  base64.StdEncoding.EncodeToString([]byte(body)),
		dir + "index.yaml": ":images: [hill.png]",
		dir + "hill.png":   string(fixturePNG(t)),
	})
	allow := func(next http.Handler) http.Handler { return next }
	h := newHandler(idx, nil, protection{files: allow}, "https://books.example/files")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/files/items/yukkuri:7.txt", nil))
	want := "# 丘\n作者: 青井\n日時: 2024-03-01 12:34:56\ngood: 3\n" + body + "\n［挿絵 1: https://books.example/files/items/yukkuri:7/images/1］\n"
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" || w.Body.String() != want {
		t.Fatalf("download = %d %s, %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
}

func TestDownloadOriginal(t *testing.T) {
	const name = "本 100%.mobi"
	idx, h := downloadShelf(t, map[string]string{
		"kindle/棚/本 100%.epub": string(fixtureEPUB(t, fixtureBook{title: "本"})),
		"kindle/棚/" + name:     "0123456789",
		"kindle/棚/本 100%.pdf":  "unindexed",
	})
	page, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	url := "/files/items/" + string(page.Items[0].ID) + "."
	t.Run("old API no longer serves the original", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/"+string(page.Items[0].ID)+"/download?format=mobi", nil))
		if w.Code != 404 {
			t.Fatalf("old download = %d", w.Code)
		}
	})
	t.Run("resume with original filename", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", url+"mobi", nil)
		r.Header.Set("Range", "bytes=3-")
		h.ServeHTTP(w, r)
		if w.Code != 206 || w.Body.String() != "3456789" {
			t.Fatalf("resume = %d %q", w.Code, w.Body)
		}
		header := w.Header().Get("Content-Disposition")
		kind, params, err := mime.ParseMediaType(header)
		if err != nil || kind != "attachment" || params["filename"] != name || !strings.Contains(header, "filename*=") {
			t.Fatalf("disposition = %q, %v", header, err)
		}
	})
	t.Run("no fallback to a neighboring file", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url+"pdf", nil))
		if w.Code != 404 {
			t.Fatalf("unindexed file = %d %q", w.Code, w.Body)
		}
	})
}
