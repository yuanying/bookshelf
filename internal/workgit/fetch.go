package workgit

import (
	"net/http"
	"net/url"

	"github.com/go-git/go-git/v6/backend"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/storer"
	"github.com/go-git/go-git/v6/plumbing/transport"
	"github.com/go-git/go-git/v6/storage"
	"github.com/go-git/go-git/v6/storage/memory"
)

// Copy only mutable refs, not the pack. The object files stay readable even
// after a concurrent force-push because prune waits for streaming to finish.
func (s *Store) fetch(w http.ResponseWriter, r *http.Request, author string) error {
	lock := s.lockFor(author)
	lock.objects.RLock()
	defer lock.objects.RUnlock()
	view, err := s.snapshot(author, lock, true)
	if err != nil {
		return err
	}
	defer func() { _ = view.close() }()
	if r.Method == http.MethodGet && r.URL.Query().Get("service") == transport.ReceivePackService {
		w.Header().Set("Content-Type", "application/x-git-receive-pack-advertisement")
		version := transport.ProtocolVersion(r.Header.Get("Git-Protocol"))
		return transport.AdvertiseRefs(r.Context(), view, w, transport.ReceivePackService, true, version)
	}
	backend.New(view).ServeHTTP(w, r)
	return nil
}

type fetchView struct {
	storage.Storer
	refs  memory.ReferenceStorage
	close func() error
}

func (s *Store) snapshot(author string, lock *repoLock, create bool) (*fetchView, error) {
	lock.mu.Lock()
	defer lock.mu.Unlock()
	repo, err := s.open(author, create)
	if err != nil {
		return nil, err
	}
	refs := make(memory.ReferenceStorage)
	it, err := repo.References()
	if err == nil {
		err = it.ForEach(refs.SetReference)
	}
	if err != nil {
		_ = repo.Close()
		return nil, err
	}
	return &fetchView{repo.Storer, refs, repo.Close}, nil
}

// Never resolve a client-supplied URL against the filesystem.
func (v *fetchView) Load(*url.URL) (storage.Storer, error) { return v, nil }
func (v *fetchView) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	return v.refs.Reference(name)
}
func (v *fetchView) IterReferences() (storer.ReferenceIter, error) { return v.refs.IterReferences() }
