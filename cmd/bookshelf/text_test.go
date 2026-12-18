package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

func TestTextEndpointsRequireAuthentication(t *testing.T) {
	for _, endpoint := range []string{"/api/items/yukkuri:1/text", "/api/text?collection=yukkuri"} {
		w := httptest.NewRecorder()
		newHandler(nil, nil).ServeHTTP(w, httptest.NewRequest("GET", endpoint, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s = %d", endpoint, w.Code)
		}
	}
}

func TestTextAPI(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{
		"yukkuri/db/raw/1.html":        `<table><tr><td><img src="icoBadge"></td><td>anko1</td><td><a>本</a></td><td></td><td></td><td></td><td></td><td>5</td><td></td><td></td><td></td><td></td><td></td><td>23/01/02 00:00:00</td></tr></table>`,
		"yukkuri/db/ss/00/1/index.txt": "YWJj",
		"tech/one.pdf":                 "pdf",
		"comics/two.zip":               "zip",
	} {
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
	defer func() { _ = idx.Close() }()
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := catalogAPI(idx)
	t.Run("item returns JSON text", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/yukkuri:1/text", nil))
		var page map[string]string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || !strings.Contains(page["text"], "abc") {
			t.Fatalf("item text = %d %s", w.Code, w.Body)
		}
	})
	t.Run("search honors filters", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/text?collection=yukkuri&min_rating=6", nil))
		var page map[string]string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page) != 1 || page["text"] != "" {
			t.Fatalf("empty result = %d %s", w.Code, w.Body)
		}
	})
	t.Run("invalid filters and cursors return client errors", func(t *testing.T) {
		for _, endpoint := range []string{"/api/text?limit=501", "/api/text?collection=kindle", "/api/text?cursor=1", "/api/items/yukkuri:1/text?cursor=bad"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", endpoint, nil))
			if w.Code != 400 || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("%s = %d %s", endpoint, w.Code, w.Body)
			}
		}
	})
	t.Run("PDF and ZIP report unsupported format", func(t *testing.T) {
		for _, collection := range []model.Collection{model.CollectionTech, model.CollectionComics} {
			books, err := idx.Search(t.Context(), catalog.SearchParams{Collection: collection})
			if err != nil || len(books.Items) != 1 {
				t.Fatal(books, err)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/"+string(books.Items[0].ID)+"/text", nil))
			if w.Code != 422 || !strings.Contains(w.Body.String(), "PDF") || !strings.Contains(w.Body.String(), "ZIP") {
				t.Fatalf("%s = %d %s", collection, w.Code, w.Body)
			}
		}
	})
}
