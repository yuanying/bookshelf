package workgit_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/backup"
	"github.com/yuanying/bookshelf/internal/workgit"
)

func TestDailyRestoreBranchAndWithdrawnEditionOffBranch(t *testing.T) {
	c := setup(t, workgit.Limits{})
	first := c.git("rev-parse", "HEAD")
	id := c.commit([]byte("edition"))
	c.git("push", c.remote, "main")
	if _, err := c.store.Deliver("alice", "story", id, "owner", workgit.Choice{}, func(fs.FS) error { return nil }); err != nil {
		t.Fatal(err)
	}
	opened, err := c.store.Deliver("alice", "story", "", "house", confirmOwnerEdition(id), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.store.Withdraw("alice", "story"); err != nil {
		t.Fatal(err)
	}
	c.git("push", "--force", c.remote, first+":main")
	dir := t.TempDir()
	daily := backup.New(t.TempDir(), dir, func(file string) error { return os.WriteFile(file, []byte("db"), 0600) })
	daily.Repositories(c.store, "alice", "absent")
	if err := daily.Run(time.Date(2026, 1, 1, 6, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	bare := filepath.Join(root, "alice.git")
	if err := os.Mkdir(bare, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-xf", filepath.Join(dir, "alice-2026-01-01.tar"), "-C", bare).CombinedOutput(); err != nil {
		t.Fatalf("restore: %v %s", err, out)
	}
	c.git("--git-dir", bare, "fsck", "--full")
	clone := t.TempDir()
	c.git("clone", "--no-local", bare, clone)
	if got := c.git("-C", clone, "rev-parse", "HEAD"); got != first {
		t.Fatal(got)
	}
	restored := workgit.New(root, workgit.Limits{})
	history, err := restored.Versions("alice", "story")
	if err != nil || len(history) != 1 || !history[0].Withdrawn || history[0].FirstHouseVersion != 1 || history[0].OpenedAt != opened.OpenedAt || history[0].Commit != id {
		t.Fatalf("versions %v: %v", history, err)
	}
	f, err := restored.Files("alice", "story", id)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := fs.ReadFile(f, "本文.md"); err != nil || string(b) != "edition" {
		t.Fatalf("edition %s: %v", b, err)
	}
}

func TestBrokenObjectBlocksOnlyItsAuthorsCopyAndPrune(t *testing.T) {
	c := setup(t, workgit.Limits{})
	root := filepath.Dir(c.bare)
	c.git("clone", "--bare", "--no-hardlinks", c.bare, filepath.Join(root, "bob.git"))
	orphan := c.commit([]byte("discard"))
	c.git("push", c.remote, "HEAD:discard")
	c.git("push", c.remote, "--delete", "discard")
	blob := c.git("rev-parse", "HEAD~:story/本文.md")
	path := filepath.Join(c.bare, "objects", blob[:2], blob[2:])
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Loose objects are read-only by default.
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	daily := backup.New(t.TempDir(), dir, func(file string) error { return os.WriteFile(file, []byte("db"), 0600) })
	daily.Repositories(c.store, "alice", "bob")
	now := time.Date(2026, 1, 1, 6, 0, 0, 0, time.UTC)
	if err := daily.Run(now); err == nil || !strings.Contains(daily.Warning(), "alice") {
		t.Fatalf("%v: %s", err, daily.Warning())
	}
	for _, name := range []string{"bob-2026-01-01.tar", "reviews-2026-01-01.db"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "alice-2026-01-01.tar")); !os.IsNotExist(err) {
		t.Fatal("published corrupt archive")
	}
	c.git("--git-dir", c.bare, "cat-file", "-e", orphan)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := daily.Run(now); err != nil || daily.Warning() != "" {
		t.Fatalf("retry %v: %s", err, daily.Warning())
	}
	if _, err := c.run("--git-dir", c.bare, "cat-file", "-e", orphan); err == nil {
		t.Fatal("orphan remains after retry")
	}
}
