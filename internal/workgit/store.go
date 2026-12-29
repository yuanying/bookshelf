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
	root     string
	limits   Limits
	locks    sync.Map
	initMu   sync.Mutex
	pushSlot chan struct{}
}

func New(root string, limits Limits) *Store {
	limits.Push = cmp.Or(limits.Push, 20<<20)
	limits.Inflated = cmp.Or(limits.Inflated, 100<<20)
	limits.Repository = cmp.Or(limits.Repository, 500<<20)
	return &Store{root: root, limits: limits, pushSlot: make(chan struct{}, 1)}
}

func component(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "/\\\x00")
}

type repoLock struct {
	mu sync.Mutex
	// Fetch pins immutable objects but does not hold mu while streaming.
	// Prune must acquire this lock before mu, never the other way round.
	objects sync.RWMutex
}

func (s *Store) lockFor(author string) *repoLock {
	lock, _ := s.locks.LoadOrStore(author, new(repoLock))
	return lock.(*repoLock)
}

func (s *Store) withRepo(author string, create bool, fn func(*git.Repository) error) error {
	mu := &s.lockFor(author).mu
	mu.Lock()
	defer mu.Unlock()
	repo, err := s.open(author, create)
	if err != nil {
		return err
	}
	defer func() { _ = repo.Close() }()
	return fn(repo)
}

// Caller holds the author's mutex. Only an authenticated git request may
// create a missing repository. Never initialize over a failed open.
func (s *Store) open(author string, create bool) (*git.Repository, error) {
	if s.root == "" || !component(author) || strings.HasSuffix(author, ".git") {
		return nil, fs.ErrInvalid
	}
	dir := filepath.Join(s.root, author+".git")
	info, err := os.Lstat(dir)
	switch {
	case create && errors.Is(err, fs.ErrNotExist):
		if err := s.initRepo(dir); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, fs.ErrInvalid
	}
	return git.PlainOpen(dir)
}

// Publish only a complete bare directory. An interrupted initialization
// leaves the final name free for the next request, even on the same mount.
func (s *Store) initRepo(dir string) error {
	s.initMu.Lock()
	defer s.initMu.Unlock()
	tmp, err := os.MkdirTemp(s.root, ".init-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	repo, err := git.PlainInit(tmp, true, git.WithDefaultBranch(plumbing.NewBranchReferenceName("main")))
	if err != nil {
		return err
	}
	if err := repo.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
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
	objects := &s.lockFor(author).objects
	objects.Lock()
	defer objects.Unlock()
	return s.withRepo(author, false, func(r *git.Repository) error {
		return r.Prune(git.PruneOptions{Handler: r.DeleteObject})
	})
}
