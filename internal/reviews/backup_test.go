package reviews_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/backup"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func TestDailyCopyRestoresFirstSnapshotEvenAfterSameDayRestart(t *testing.T) {
	root := t.TempDir()
	idx, id := library(t, root)
	store, err := reviews.Open(root, filepath.Join(t.TempDir(), "reviews.db"), idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	ctx := reviews.WithWriter(t.Context(), "alice")
	dir := t.TempDir()
	now := time.Date(2026, 1, 4, 8, 0, 0, 0, time.UTC)
	for _, body := range []string{"first", "updated"} {
		if _, err := store.Put(ctx, id, body); err != nil {
			t.Fatal(err)
		}
		daily := backup.New(root, dir, store.Snapshot)
		if err := daily.Run(now); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "reviews-2026-01-04.db")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("copy permissions: %v", info.Mode())
	}
	restored := filepath.Join(t.TempDir(), "restored.db")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(restored, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := reviews.Open(root, restored, idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.ByItem(ctx, id)
	if err != nil || len(got) != 1 || got[0].Body != "first" {
		t.Fatalf("restored: %+v %v", got, err)
	}
}
