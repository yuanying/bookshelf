package reviews_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func library(t *testing.T, root string) (*catalog.Index, model.ItemID) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "yukkuri/db/raw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "yukkuri/db/raw/1.html"), []byte(`<table><tr><td><img src="icoBadge"></td><td>anko1</td><td><a>本</a></td><td></td><td></td><td></td><td></td><td>5</td><td></td><td></td><td></td><td></td><td></td><td>23/01/02 00:00:00</td></tr></table>`), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := catalog.Open(root, filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("search: %+v %v", page, err)
	}
	return idx, page.Items[0].ID
}

func TestLastReviewSurvivesRestartAndLossOfOriginalItem(t *testing.T) {
	root := t.TempDir()
	idx, id := library(t, root)
	file := filepath.Join(t.TempDir(), "reviews.db")
	s, err := reviews.Open(root, file, idx)
	if err != nil {
		t.Fatal(err)
	}
	ctx := reviews.WithWriter(t.Context(), "alice")
	if _, err := s.Put(ctx, id, "first"); err != nil {
		t.Fatal(err)
	}
	latest, err := s.Put(ctx, id, "追記")
	if err != nil || latest.UpdatedAt.IsZero() {
		t.Fatalf("put: %+v %v", latest, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "yukkuri/db/raw/1.html")); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	s, err = reviews.Open(root, file, idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.ByWriter(ctx, "alice")
	if err != nil || len(got) != 1 || got[0].ItemID != id || !got[0].ItemMissing || got[0].Body != "追記" || !got[0].UpdatedAt.Equal(latest.UpdatedAt) {
		t.Fatalf("after rescan: %+v %v", got, err)
	}
}

func TestDeleteOnlyRemovesTheAuthenticatedWritersReview(t *testing.T) {
	root := t.TempDir()
	idx, id := library(t, root)
	s, err := reviews.Open(root, filepath.Join(t.TempDir(), "reviews.db"), idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	alice := reviews.WithWriter(t.Context(), "alice")
	bob := reviews.WithWriter(t.Context(), "bob")
	if _, err := s.Put(alice, id, "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(bob, id, "B"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(bob, id); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByItem(bob, id)
	if err != nil || len(got) != 1 || got[0].WriterID != "alice" || got[0].Body != "A" || got[0].ItemMissing {
		t.Fatalf("remaining: %+v %v", got, err)
	}
}

func TestRejectInvalidReviewWrites(t *testing.T) {
	root := t.TempDir()
	idx, id := library(t, root)
	s, err := reviews.Open(root, filepath.Join(t.TempDir(), "reviews.db"), idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := reviews.WithWriter(t.Context(), "alice")
	if _, err := s.Put(t.Context(), id, "anonymous"); !errors.Is(err, reviews.ErrNoWriter) {
		t.Errorf("anonymous write: %v", err)
	}
	if err := s.Delete(t.Context(), id); !errors.Is(err, reviews.ErrNoWriter) {
		t.Errorf("anonymous delete: %v", err)
	}
	if _, err := s.Put(ctx, "unknown", "lost"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unknown item: %v", err)
	}
	for _, body := range []string{" \n", strings.Repeat("a", 65537)} {
		if _, err := s.Put(ctx, id, body); !errors.Is(err, reviews.ErrInvalidBody) {
			t.Errorf("invalid body of %d bytes: %v", len(body), err)
		}
	}
}

func TestRecentListsEveryWritersNewestReviewsUpToTheLimit(t *testing.T) {
	root := t.TempDir()
	idx, id := library(t, root)
	s, err := reviews.Open(root, filepath.Join(t.TempDir(), "reviews.db"), idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for _, writer := range []model.WriterID{"alice", "bob", "carol"} {
		if _, err := s.Put(reviews.WithWriter(t.Context(), writer), id, string(writer)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Recent(reviews.WithWriter(t.Context(), "alice"), 2)
	if err != nil || len(got) != 2 || got[0].WriterID != "carol" || got[1].WriterID != "bob" {
		t.Fatalf("recent: %+v %v", got, err)
	}
}
