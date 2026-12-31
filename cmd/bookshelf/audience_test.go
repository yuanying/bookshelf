package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/text"
)

// Seed the disposable index directly: the NFS scanner does not import works.
func workStores(t *testing.T) (*catalog.Index, *reviews.Store) {
	t.Helper()
	dir := t.TempDir()
	index, file := filepath.Join(dir, "index.db"), filepath.Join(dir, "reviews.db")
	root := t.TempDir()
	book := fixtureEPUB(t, fixtureBook{title: "hidden", cover: true, chapters: []fixtureChapter{{title: "one"}, {title: "two"}}})
	if err := os.WriteFile(filepath.Join(root, "test.epub"), book, 0600); err != nil {
		t.Fatal(err)
	}
	idx, store, err := openStores(root, index, file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close(); _ = store.Close() })
	for name, query := range map[string]string{
		index: `INSERT INTO items(id,stamp,doc,collection) VALUES
 ('works:a',1,'{"id":"works:a","collection":"works","title":"hidden","authors":["a"],"files":[{"format":"epub","path":"test.epub"}],"cover":"item/image/cover.svg"}','works'),
 ('works:b',1,'{"id":"works:b","collection":"works","title":"shown","version":1,"authors":["b"]}','works')`,
		file: `INSERT INTO reviews VALUES ('works:a','reader','hidden',3),('works:gone','reader','gone',2),('works:b','reader','shown',1)`,
	} {
		db, err := sql.Open("sqlite", name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(query)
		_ = db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return idx, store
}

func visibleWorks(idx *catalog.Index) {
	idx.Works = audience.Policy{Authors: audience.Authors{"system:serviceaccount:test:a": "a", "system:serviceaccount:test:b": "b"}, Lookup: func(_ context.Context, id model.ItemID) (audience.Work, error) {
		if id == "works:b" {
			return audience.Work{Author: "b", State: audience.Published, FirstHouseVersion: 1, OpenedAt: time.Unix(1, 0), Latest: 2}, nil
		}
		return audience.Work{Author: "a", State: audience.Withdrawn}, nil
	}}
}

func TestVisibilityPrecedesSearchPagination(t *testing.T) {
	idx, _ := workStores(t)
	visibleWorks(idx)
	ctx := audience.WithViewer(reviews.WithWriter(t.Context(), "reader"), audience.Owner)
	for _, q := range []string{"", "shown", "sh"} {
		page, err := idx.Search(ctx, catalog.SearchParams{Query: q, Limit: 1})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != "works:b" || page.NextCursor != "" {
			t.Errorf("query %q: %+v %v", q, page, err)
		}
	}
}

// The catalog row may have been read immediately before the new handoff.
func TestOpeningANewEditionDoesNotExposeOlderCatalogMetadata(t *testing.T) {
	idx, _ := workStores(t)
	visibleWorks(idx)
	idx.Works.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "b", State: audience.Published, FirstHouseVersion: 2, Latest: 2, OpenedAt: time.Unix(1, 0)}, nil
	}
	if item, err := idx.GetItem(workReader(t, "reader"), "works:b"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old edition: %+v, %v", item, err)
	}
}

func TestAuthorsExcludeWithdrawnWorks(t *testing.T) {
	idx, _ := workStores(t)
	visibleWorks(idx)
	ctx := audience.WithViewer(t.Context(), audience.Owner)
	authors, err := idx.Authors(ctx, model.CollectionWorks)
	if err != nil || len(authors) != 1 || authors[0].Name != "b" {
		t.Errorf("authors: %+v %v", authors, err)
	}
}

func TestRecentAppliesLimitAfterVisibility(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	ctx := audience.WithViewer(reviews.WithWriter(t.Context(), "reader"), audience.Owner)
	entries, err := store.Recent(ctx, 1)
	if err != nil || len(entries) != 1 || entries[0].ItemID != "works:b" {
		t.Errorf("recent: %+v %v", entries, err)
	}
}

func TestLegacyReviewOperationsCannotChangeVisibleWorks(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	ctx := audience.WithViewer(reviews.WithWriter(t.Context(), "reader"), audience.Owner)
	if _, err := store.Put(ctx, "works:b", "replacement"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("put: %v", err)
	}
	if err := store.Delete(ctx, "works:b"); err != nil {
		t.Fatal(err)
	}
	entries, err := store.ByItem(ctx, "works:b")
	if err != nil || len(entries) != 1 || entries[0].Body != "shown" {
		t.Errorf("reviews: %+v %v", entries, err)
	}
}

func TestGatedWorkReaders(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	key, transport := testGated(t)
	const sa = "system:serviceaccount:test:"
	protect, err := gatedProtection("github:yuanying=yuanying", sa+"relay", sa+"a=a,"+sa+"b=b", transport, "")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(idx, store, protect, "")
	for _, tc := range []struct {
		sub, path string
		status    int
	}{
		{"github:yuanying", "/api/items/works:b", 200},
		{"github:yuanying", "/files/items/works:b.txt", 200},
		{"github:yuanying", "/files/items/works:a.txt", 404},
		{sa + "a", "/files/items/works:a.txt", 200},
		{sa + "b", "/files/items/works:a.txt", 404},
		{sa + "other", "/files/items/works:b.txt", 200},
		{"github:other", "/files/items/works:b.txt", 404},
		{sa + "a", "/api/items/works:a", 401},
	} {
		now := time.Now().Unix()
		r := httptest.NewRequest("HEAD", tc.path, nil)
		r.Header.Set("Gated-Assertion", sign(key, assertionHeader, fmt.Sprintf(`{"iss":"https://auth.fraction.jp","sub":%q,"aud":"books.fraction.jp","iat":%d,"exp":%d}`, tc.sub, now, now+60)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: %d %s", tc.sub, tc.path, w.Code, w.Body)
		}
	}
}

func TestStudyUsesResidentForEachWorkLookup(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	h := newHandler(idx, store, protection{mcp: func(h http.Handler) http.Handler { return h }}, "")
	for _, resident := range []string{"a", "b"} {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_item","arguments":{"id":"works:a"}}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Kutara-Resident", resident)
		r.Header.Set("Kutara-Room", "study")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "hidden") != (resident == "a") {
			t.Errorf("%s: %d %s", resident, w.Code, w.Body)
		}
	}
}

func TestUnidentifiedReaderCannotDiscoverWorks(t *testing.T) {
	idx, store := workStores(t)
	h := newHandler(idx, store, protection{web: asAlice, files: asAlice}, "")
	for _, route := range []string{"/api/items/%s", "/api/items/%s/text", "/api/items/%s/cover", "/api/items/%s/neighbors", "/api/items/%s/reviews", "/files/items/%s.epub", "/files/items/%s.txt", "/files/items/%s/images/1"} {
		get := func(id string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf(route, id), nil))
			return w
		}
		got, want := get("works:a"), get("works:missing")
		if got.Code != want.Code || got.Body.String() != want.Body.String() {
			t.Errorf("%s: %d %s, missing: %d %s", route, got.Code, got.Body, want.Code, want.Body)
		}
	}
}

func TestCoverCannotBeReusedAfterWithdrawal(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	state := audience.Published
	idx.Works.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: state}, nil
	}
	h := newHandler(idx, store, protection{web: func(h http.Handler) http.Handler { return h }}, "")
	get := func() *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(audience.WithViewer(t.Context(), audience.Owner), "GET", "/api/items/works:a/cover?w=160", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := get()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cover: %d %s", w.Code, w.Header().Get("Cache-Control"))
	}
	state = audience.Withdrawn
	if w := get(); w.Code != 404 {
		t.Errorf("withdrawn cover: %d", w.Code)
	}
}

func TestStreamingAnAlreadyFetchedWorkRequiresItsOwnViewer(t *testing.T) {
	idx, _ := workStores(t)
	visibleWorks(idx)
	item, err := idx.GetItem(audience.WithViewer(t.Context(), "a"), "works:a")
	if err != nil {
		t.Fatal(err)
	}
	reader := text.Reader{Index: idx}
	if err := reader.WriteItem(t.Context(), item, func(string) error { t.Fatal("exposed text"); return nil }); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stream: %v", err)
	}
}

func TestAuthorCanReadWithdrawnReviewsWithoutAnIndexRow(t *testing.T) {
	idx, store := workStores(t)
	visibleWorks(idx)
	ctx := audience.WithViewer(reviews.WithWriter(t.Context(), "a"), "a")
	entries, err := store.Missing(ctx)
	if err != nil || len(entries) != 1 || entries[0].ItemID != "works:gone" {
		t.Errorf("reviews: %+v %v", entries, err)
	}
}

func TestScanDoesNotReportWorksAsRemoved(t *testing.T) {
	idx, _ := workStores(t)
	stats, err := idx.Scan(t.Context())
	if err != nil || stats.Removed != 0 || stats.Counts["works"] != 0 {
		t.Fatalf("scan: %+v %v", stats, err)
	}
}

func TestUnidentifiedReaderCannotListWorks(t *testing.T) {
	idx, _ := workStores(t)
	visibleWorks(idx)
	ctx := reviews.WithWriter(t.Context(), "reader")
	page, err := idx.Search(ctx, catalog.SearchParams{Limit: 1})
	if err != nil || len(page.Items) != 0 || page.NextCursor != "" {
		t.Errorf("page: %+v %v", page, err)
	}
}

func TestUnconfiguredPolicyHidesReviewsEvenFromOwner(t *testing.T) {
	idx, store := workStores(t)
	idx.Works.Authors = audience.Authors{"sa": "a"}
	ctx := audience.WithViewer(reviews.WithWriter(t.Context(), "reader"), audience.Owner)
	entries, err := store.ByWriter(ctx, "reader")
	if err != nil || len(entries) != 0 {
		t.Errorf("reviews: %+v %v", entries, err)
	}
	missing, err := store.Missing(ctx)
	if err != nil || len(missing) != 0 {
		t.Errorf("missing: %+v %v", missing, err)
	}
}
