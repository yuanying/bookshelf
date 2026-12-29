package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/reviews"
)

const oldRule = `{"kind":"rule","id":"a","updated_at":"2024-01-01T00:00:00Z","value":{"id":"a","name":"old","collection":"both","title":"","author":""}}`
const newRule = `{"kind":"rule","id":"a","updated_at":"2024-01-02T00:00:00Z","value":{"id":"a","name":"new","collection":"both","title":"^(?!番外)","author":""}}`

func libraryAPI(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	idx, s, err := openStores(t.TempDir(), filepath.Join(dir, "index"), filepath.Join(dir, "reviews"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close(); _ = s.Close() })
	return newHandler(idx, s, protection{web: asAlice}, "")
}

type changeResult struct {
	Accepted bool
	Current  struct {
		Updated time.Time `json:"updated_at"`
		Deleted bool
		Value   struct{ Name string }
	}
}

func postChanges(t *testing.T, h http.Handler, body string) []changeResult {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/library/changes", strings.NewReader("["+body+"]")))
	var results []changeResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) == 0 {
		t.Fatalf("POST: %d %s", w.Code, w.Body)
	}
	return results
}

func TestNewerRuleReplacesOld(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, oldRule)
	got := postChanges(t, h, newRule)[0]
	if !got.Accepted || got.Current.Value.Name != "new" {
		t.Fatal(got)
	}
}

func TestDelayedEditReturnsServerWinner(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, newRule)
	got := postChanges(t, h, oldRule)[0]
	if got.Accepted || got.Current.Value.Name != "new" {
		t.Fatal(got)
	}
}

func TestRetryCannotResurrectDeletedRule(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, oldRule)
	postChanges(t, h, `{"kind":"rule","id":"a","updated_at":"2024-01-03T00:00:00Z","deleted":true}`)
	got := postChanges(t, h, oldRule)[0]
	if got.Accepted || !got.Current.Deleted {
		t.Fatal(got)
	}
}

func TestFutureEditUsesServerTime(t *testing.T) {
	h := libraryAPI(t)
	before := time.Now().Truncate(time.Millisecond)
	got := postChanges(t, h, strings.Replace(oldRule, "2024", "2099", 1))[0]
	if !got.Accepted || got.Current.Updated.Before(before) || got.Current.Updated.After(time.Now()) {
		t.Fatal(got)
	}
}

func TestInvalidLibraryChangeIsBadRequest(t *testing.T) {
	h := libraryAPI(t)
	for _, body := range []string{
		strings.Replace(oldRule, `"title":""`, `"title":"["`, 1),
		strings.Replace(oldRule, `"id":"a"`, `"id":"a","writer_id":"bob"`, 1),
		`{"kind":"reading","id":"a","updated_at":"2024-01-01T00:00:00Z","value":{"book":{"id":"b","collection":"kindle","title":"x","authors":[]}}}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/library/changes", strings.NewReader("["+body+"]")))
		if w.Code != 400 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}

func TestShelfAcceptsBookMissingFromIndex(t *testing.T) {
	h := libraryAPI(t)
	got := postChanges(t, h, `{"kind":"shelf","id":"s","updated_at":"2024-01-02T00:00:00Z","value":{
		"id":"s","name":"旅","created":"2024-01-01T00:00:00Z",
		"books":[{"id":"kindle:path:old.epub","collection":"kindle","title":"航海","authors":[]}]
	}}`)[0]
	if !got.Accepted {
		t.Fatal(got)
	}
}

func librarySince(t *testing.T, h http.Handler, cursor int64) reviews.LibraryPage {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/library?since="+strconv.FormatInt(cursor, 10), nil))
	var page reviews.LibraryPage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil {
		t.Fatal(w.Body)
	}
	return page
}

func TestReadingSyncKeepsTheEditionAtTheLastPosition(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, `{"kind":"reading","id":"works:a:sea","updated_at":"2024-01-01T00:00:00Z","value":{
		"book":{"id":"works:a:sea","collection":"works","title":"海","authors":["甲"]},
		"last":{"version":2,"cfi":"epubcfi(/6/4)","fraction":0.5,"label":"岸"}
	}}`)
	page := librarySince(t, h, 0)
	if len(page.Changes) != 1 || !strings.Contains(string(page.Changes[0].Value), `"version":2`) {
		t.Fatal(page)
	}
}

func TestCursorIncludesUpdateToExistingRule(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, oldRule)
	start := librarySince(t, h, 0)
	postChanges(t, h, newRule)
	page := librarySince(t, h, start.Cursor)
	var rule reviews.Rule
	if len(page.Changes) != 1 || json.Unmarshal(page.Changes[0].Value, &rule) != nil || rule.Name != "new" || page.Cursor <= start.Cursor {
		t.Fatal(page)
	}
}

func TestCursorIncludesLateArrivalForAnotherRule(t *testing.T) {
	h := libraryAPI(t)
	postChanges(t, h, newRule)
	start := librarySince(t, h, 0)
	postChanges(t, h, strings.ReplaceAll(oldRule, `"id":"a"`, `"id":"b"`))
	page := librarySince(t, h, start.Cursor)
	if len(page.Changes) != 1 || page.Changes[0].ID != "b" || page.Cursor <= start.Cursor {
		t.Fatal(page)
	}
}

func TestLibraryOnlyShowsCurrentWriter(t *testing.T) {
	dir := t.TempDir()
	idx, s, err := openStores(t.TempDir(), filepath.Join(dir, "index"), filepath.Join(dir, "reviews"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close(); _ = s.Close() }()
	postChanges(t, newHandler(idx, s, protection{web: asAlice}, ""), oldRule)
	bob := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(reviews.WithWriter(r.Context(), "bob")))
		})
	}
	for _, tc := range []struct {
		auth func(http.Handler) http.Handler
		want int
	}{{asAlice, 1}, {bob, 0}} {
		w := httptest.NewRecorder()
		newHandler(idx, s, protection{web: tc.auth}, "").ServeHTTP(w, httptest.NewRequest("GET", "/api/library", nil))
		var got struct{ Changes []json.RawMessage }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Changes == nil || len(got.Changes) != tc.want {
			t.Fatal(w.Body)
		}
	}
}
