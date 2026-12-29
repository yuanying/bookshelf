package backup_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/backup"
)

func TestPruneOnlyDatedCopiesAfterSuccessfulRetry(t *testing.T) {
	dir := t.TempDir()
	for day := 1; day <= 14; day++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("reviews-2026-01-%02d.db", day)), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(dir, "reviews-2025-02-30.db")
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	fail := true
	daily := backup.New(t.TempDir(), dir, func(file string) error {
		if err := os.WriteFile(file, []byte("copy"), 0600); err != nil {
			return err
		}
		if fail {
			return errors.New("invalid snapshot")
		}
		return nil
	})
	now := time.Date(2026, 1, 15, 7, 0, 0, 0, time.UTC)
	if err := daily.Run(now); err == nil || daily.Warning() == "" {
		t.Fatal("missing failure warning")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 15 {
		t.Fatalf("after failure: %v %v", entries, err)
	}
	fail = false
	if err := daily.Run(now); err != nil || daily.Warning() != "" {
		t.Fatalf("retry: %v %q", err, daily.Warning())
	}
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 15 || entries[0].Name() != filepath.Base(other) || entries[1].Name() != "reviews-2026-01-02.db" || entries[14].Name() != "reviews-2026-01-15.db" {
		t.Fatalf("after retry: %v %v", entries, err)
	}
}

func TestWaitForUTCSchedule(t *testing.T) {
	dir := t.TempDir()
	daily := backup.New(t.TempDir(), dir, func(file string) error { return os.WriteFile(file, []byte("copy"), 0600) })
	now := time.Date(2026, 1, 1, 14, 59, 0, 0, time.FixedZone("JST", 9*3600))
	if err := daily.Run(now); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("early backup: %v %v", files, err)
	}
	if err := daily.Run(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("scheduled backup: %v %v", files, err)
	}
}

func TestRefuseDestinationLinkedIntoBooks(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "backup")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	daily := backup.New(root, filepath.Join(link, "missing"), func(file string) error { return os.WriteFile(file, []byte("private"), 0600) })
	if err := daily.Run(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("accepted backup in books")
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatalf("files exposed: %v %v", files, err)
	}
}
