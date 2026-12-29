// Package workgit owns the bare repositories for resident authors. All callers
// (including maintenance) must share one Store, in a single writer process.
package workgit

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
)

// Limits are bytes. Zero selects the default for that limit.
type Limits struct{ Push, Inflated, Repository int64 }

type Store struct {
	root   string
	limits Limits
	locks  sync.Map
}

func New(root string, limits Limits) *Store {
	limits.Push = cmp.Or(limits.Push, 20<<20)
	limits.Inflated = cmp.Or(limits.Inflated, 100<<20)
	limits.Repository = cmp.Or(limits.Repository, 500<<20)
	return &Store{root: root, limits: limits}
}

func component(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "/\\\x00")
}

// Only an authenticated git request may create a missing repository. Never
// initialize over a directory that failed to open (e.g. an NFS read error).
func (s *Store) withRepo(author string, create bool, fn func(*git.Repository) error) error {
	if s.root == "" || !component(author) || strings.HasSuffix(author, ".git") {
		return fs.ErrInvalid
	}
	lock, _ := s.locks.LoadOrStore(author, new(sync.Mutex))
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	dir := filepath.Join(s.root, author+".git")
	info, err := os.Lstat(dir)
	var repo *git.Repository
	switch {
	case create && errors.Is(err, fs.ErrNotExist):
		// PlainInit would create missing parents, including the mount point.
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		repo, err = git.PlainInit(dir, true, git.WithDefaultBranch(plumbing.NewBranchReferenceName("main")))
	case err != nil:
		return err
	case !info.IsDir():
		return fs.ErrInvalid
	default:
		repo, err = git.PlainOpen(dir)
	}
	if err != nil {
		return err
	}
	defer func() { _ = repo.Close() }()
	return fn(repo)
}

func (s *Store) checkSize(author string, incoming int64) error {
	remaining := s.limits.Repository - incoming
	return fs.WalkDir(os.DirFS(filepath.Join(s.root, author+".git")), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		remaining -= info.Size()
		if remaining < 0 {
			return errLimit
		}
		return nil
	})
}

// Prune removes unreachable loose objects. Receive always writes loose objects;
// all refs, including withdrawn editions, are roots of the traversal.
func (s *Store) Prune(author string) error {
	return s.withRepo(author, false, func(r *git.Repository) error {
		return r.Prune(git.PruneOptions{Handler: r.DeleteObject})
	})
}
