// Compiled against the unmodified v0.7.0 application by TestWorkRollback.
package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/works"
)

func TestLegacyShelf(t *testing.T) {
	dir := os.Getenv("FIXTURE")
	idx, store, err := openStores(t.TempDir(), filepath.Join(t.TempDir(), "index"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	defer store.Close()
	shelf := works.Open(dir, idx, store, audience.Authors{"one": "a", "two": "b"}, nil)
	author, owner := workReader(t, "a"), workReader(t, audience.Owner)
	id := works.ID("a", testFolder)
	if os.Getenv("SEED") == "1" {
		server := httptest.NewServer(shelf.Git.Handler(func(*http.Request) string { return "a" }))
		defer server.Close()
		commit := pushDraft(t, t.TempDir(), server.URL+"/git/a", "X-Test: seed", firstDraft)
		if _, _, err := shelf.Publish(author, testFolder, commit, "owner"); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddWorkReview(owner, id, 1, "old private", "", "", "owner"); err != nil {
			t.Fatal(err)
		}
		if _, err := shelf.OpenWork(author, testFolder); err != nil {
			t.Fatal(err)
		}
		r, err := store.AddWorkReview(owner, id, 1, "old public", "", "", "house")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Reply(author, id, r.ID, "old reply"); err != nil {
			t.Fatal(err)
		}
		score := 75
		if err := store.SetScore(owner, id, 1, &score); err != nil {
			t.Fatal(err)
		}
		return
	}
	reader := workReader(t, "other")
	if idx.Works.CanSee(reader, works.ID("b", testFolder), audience.Content) {
		t.Fatal("v0.7 exposed a chosen work")
	}
	feedback, err := store.WorkReviews(reader, id)
	if err != nil || len(feedback.Reviews) != 1 || feedback.Reviews[0].Body != "old public" {
		t.Fatal(feedback, err)
	}
	all, err := store.WorkReviews(author, id)
	if err != nil || len(all.Reviews) != 3 || all.Reviews[0].Body != "new private" || all.Reviews[0].Reply == nil {
		t.Fatal(all, err)
	}
	if _, err := store.AddWorkReview(owner, id, 1, "after rollback", "", "", "house"); err != nil {
		t.Fatal(err)
	}
}
