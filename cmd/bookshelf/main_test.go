package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
)

func TestHealthzReportsAlive(t *testing.T) {
	response := httptest.NewRecorder()
	newHandler(nil, nil, protection{}, "").ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if response.Code != http.StatusOK || response.Body.String() != "ok\n" {
		t.Fatalf("GET /healthz = %d %q, want 200 and %q", response.Code, response.Body.String(), "ok\n")
	}
}

func TestAPIIsClosedWithoutWebAuthentication(t *testing.T) {
	protect, err := gatedProtection("", "", "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(nil, nil, protect, "")
	for _, endpoint := range []struct{ method, path string }{
		{"GET", "/api/search"}, {"GET", "/api/items/id"}, {"POST", "/api/scan"},
		{"GET", "/api/items/id/text"}, {"GET", "/api/text?collection=yukkuri"},
		{"GET", "/files/items/id.zip"}, {"GET", "/files/bundle.epub?collection=yukkuri"},
		{"GET", "/api/items/id/reviews"}, {"GET", "/api/writers/alice/reviews"},
		{"PUT", "/api/items/id/review"}, {"DELETE", "/api/items/id/review"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(endpoint.method, endpoint.path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s = %d", endpoint.path, w.Code)
		}
	}
}

func TestManualScanMakesSearchResultAvailableByID(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "kindle"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kindle", "[A] 100%.epub"), fixtureEPUB(t, fixtureBook{title: "100%", author: "A"}), 0600); err != nil {
		t.Fatal(err)
	}
	index, err := catalog.Open(root, filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = index.Close() }()
	h := newHandler(index, nil, protection{web: func(next http.Handler) http.Handler { return next }}, "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/scan", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("scan %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search?query=%25&author=A&collection=kindle&limit=1", nil))
	var page struct{ Items []struct{ ID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].ID == "" {
		t.Fatalf("search %s: %v", w.Body, err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/items/"+page.Items[0].ID, nil))
	var book struct {
		Title string
		Files []struct{ URL string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &book); err != nil || book.Title != "100%" || len(book.Files) != 1 || book.Files[0].URL != "/files/items/"+page.Items[0].ID+".epub" {
		t.Fatalf("detail %s: %v", w.Body, err)
	}
}

func TestSearchRejectsInvalidFilters(t *testing.T) {
	h := newHandler(nil, nil, protection{web: func(next http.Handler) http.Handler { return next }}, "")
	for _, query := range []string{"limit=0", "limit=101", "min_rating=bad", "date_to=2026-02-30", "date_from=2026-02-01&date_to=2026-01-31", "sort=missing", "collection=refs", "cursor=-1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search?"+query, nil))
		if w.Code != http.StatusBadRequest || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s = %d %s", query, w.Code, w.Body)
		}
	}
}
