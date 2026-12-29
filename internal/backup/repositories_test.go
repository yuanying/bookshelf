package backup_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/yuanying/bookshelf/internal/backup"
	"github.com/yuanying/bookshelf/internal/workgit"
)

func TestOnlyInterruptedCopiesAndInitializationsAreRemoved(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backup")
	for _, path := range []string{dir, filepath.Join(root, ".init-123"), filepath.Join(root, ".init-other"), filepath.Join(root, ".init-456")} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".init-456", "keep"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".reviews-2026-01-01.db-42", ".alice-2026-01-01.tar-1234", ".reviews-2026-02-30.db-42", ".alice-2026-01-01.tar-old"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := backup.New(t.TempDir(), dir, func(file string) error { return os.WriteFile(file, []byte("db"), 0600) })
	d.Repositories(workgit.New(root, workgit.Limits{}), "alice")
	if err := d.Run(time.Date(2026, 1, 2, 6, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".init-123", "backup/.reviews-2026-01-01.db-42", "backup/.alice-2026-01-01.tar-1234", "alice.git"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Errorf("unexpected %s", name)
		}
	}
	for _, name := range []string{".init-other", ".init-456/keep", "backup/.reviews-2026-02-30.db-42", "backup/.alice-2026-01-01.tar-old"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Error(err)
		}
	}
}

func TestUnchangedRepositoryDoesNotDisplaceEarlierGenerations(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	repo, err := git.PlainInit(filepath.Join(root, "a2006.git"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	d := backup.New(t.TempDir(), dir, func(file string) error { return os.WriteFile(file, []byte("db"), 0600) })
	d.Repositories(workgit.New(root, workgit.Limits{}), "a2006")
	for day := 1; day <= 16; day++ {
		if err := d.Run(time.Date(2026, 1, day, 6, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.tar"))
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "a2006-2026-01-01.tar" {
		t.Fatalf("copies %v: %v", files, err)
	}
}
