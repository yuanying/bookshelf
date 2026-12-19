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
	"github.com/yuanying/bookshelf/internal/reviews"
)

func TestRefuseDisposableIndexAsReviewStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.db")
	for _, file := range []string{path, dir + "/missing/../shared.db", path + "-wal"} {
		if _, _, err := openStores(t.TempDir(), path, file); err == nil {
			t.Errorf("accepted %s as a separate database", file)
		}
	}
}

func TestReviewAPIRejectsWriterAndTrailingInput(t *testing.T) {
	h := newHandler(nil, nil, protection{web: asAlice}, "")
	for _, body := range []string{`{"body":"x","writer_id":"bob"}`, `{"body":"x"}{"writer_id":"bob"}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/items/id/review", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest || !json.Valid(w.Body.Bytes()) {
			t.Errorf("PUT %s: %d %s", body, w.Code, w.Body)
		}
	}
}

func asAlice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(reviews.WithWriter(r.Context(), "alice")))
	})
}

func TestMissingReviewsIncludeOtherWritersButNotBooksStillOnShelf(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "kindle"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old", "new"} {
		if err := os.WriteFile(filepath.Join(root, "kindle", name+".epub"), fixtureEPUB(t, fixtureBook{title: name}), 0600); err != nil {
			t.Fatal(err)
		}
	}
	idx, store, err := openStores(root, filepath.Join(dir, "index.db"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close(); _ = store.Close() }()
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("search: %+v %v", page, err)
	}
	for _, item := range page.Items {
		if _, err := store.Put(reviews.WithWriter(t.Context(), "bob"), item.ID, item.Title); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(root, "kindle", "old.epub")); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	newHandler(idx, store, protection{web: asAlice}, "").ServeHTTP(w, httptest.NewRequest("GET", "/api/reviews/missing", nil))
	var got reviewList
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Reviews) != 1 ||
		got.Reviews[0].Body != "old" || !got.Reviews[0].ItemMissing || got.Reviews[0].WriterID != "bob" {
		t.Fatalf("missing reviews: %s %v", w.Body, err)
	}
}

func TestMyReviewIsVisibleByItemAndWriterUntilDeleted(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "kindle"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kindle", "example.epub"), fixtureEPUB(t, fixtureBook{title: "example"}), 0600); err != nil {
		t.Fatal(err)
	}
	idx, store, err := openStores(root, filepath.Join(dir, "index.db"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close(); _ = store.Close() }()
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("search: %+v %v", page, err)
	}
	id := string(page.Items[0].ID)
	h := newHandler(idx, store, protection{web: asAlice}, "")
	path := "/api/items/" + id + "/review"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", path, strings.NewReader(`{"body":"読んだ"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}
	for _, list := range []string{path + "s", "/api/writers/alice/reviews"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", list, nil))
		var got struct {
			Current string           `json:"current_writer_id"`
			Reviews []map[string]any `json:"reviews"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Current != "alice" || len(got.Reviews) != 1 {
			t.Fatalf("GET %s: %s %v", list, w.Body, err)
		}
		r := got.Reviews[0]
		if r["writer_id"] != "alice" || r["item_id"] != id || r["body"] != "読んだ" || r["updated_at"] == nil || r["item_missing"] != false {
			t.Fatalf("GET %s: %v", list, r)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("DELETE", path, nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path+"s", nil))
	var got struct{ Reviews []json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Reviews == nil || len(got.Reviews) != 0 {
		t.Fatalf("after DELETE: %s %v", w.Body, err)
	}
}
