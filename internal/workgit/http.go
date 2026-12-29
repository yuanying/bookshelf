package workgit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/transport"
	"github.com/go-git/go-git/v6/storage"
	"github.com/go-git/go-git/v6/storage/memory"
	"github.com/go-git/go-git/v6/storage/transactional"
)

// Handler takes the verified author (empty if unmapped), never a repository
// path. The resolver must verify Gated-Assertion before returning an author.
func (s *Store) Handler(resolve func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		name, endpoint, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/git/"), "/")
		if s.root == "" || resolve == nil || !strings.HasPrefix(r.URL.Path, "/git/") {
			http.NotFound(w, r)
			return
		}
		author := resolve(r)
		if !component(author) || strings.TrimSuffix(name, ".git") != author {
			http.NotFound(w, r)
			return
		}
		push := r.Method == http.MethodPost && endpoint == transport.ReceivePackService
		fetch := r.Method == http.MethodPost && endpoint == transport.UploadPackService
		advertise := r.Method == http.MethodGet && endpoint == "info/refs"
		if !push && !fetch && !advertise {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, s.limits.Push)
		var err error
		if push {
			var out report
			err = s.receive(http.NewResponseController(w), r, author, &out)
			if err == nil {
				w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
				_, _ = w.Write(out.Bytes())
			}
		} else {
			err = s.fetch(w, r, author)
		}
		if err != nil {
			slog.Warn("git request failed", "author", author, "error", err)
			status := http.StatusInternalServerError
			var maxErr *http.MaxBytesError
			if errors.Is(err, errLimit) || errors.As(err, &maxErr) {
				status = http.StatusRequestEntityTooLarge
			} else if errors.Is(err, context.DeadlineExceeded) {
				status = http.StatusRequestTimeout
			} else if errors.Is(err, errRejected) {
				status = http.StatusBadRequest
			}
			http.Error(w, http.StatusText(status), status)
		}
	})
}

var errLimit = errors.New("git size limit exceeded")
var errRejected = errors.New("push rejected")

// go-git's transactional storer forwards RawObjectWriter to the base. Route
// that path to quarantine as well, and do not expose a PackfileWriter: we
// want individual objects so prune can collect them without a repack.
type quarantine struct {
	transactional.Storage
	pending *memory.Storage
}

func (q quarantine) RawObjectWriter(t plumbing.ObjectType, n int64) (io.WriteCloser, error) {
	return q.pending.RawObjectWriter(t, n)
}

type report struct{ bytes.Buffer }

func (*report) Close() error { return nil }

// Admit a single push across authors before buffering any request bytes.
// The slot covers both the wire buffer and the larger unpacked quarantine,
// but neither the slot nor the repository mutex covers the response write.
func (s *Store) receive(controller *http.ResponseController, r *http.Request, author string, out *report) error {
	if r.Header.Get("Content-Type") != "application/x-git-receive-pack-request" || r.Header.Get("Content-Encoding") != "" {
		return errRejected
	}
	select {
	case s.pushSlot <- struct{}{}:
		defer func() { <-s.pushSlot }()
	case <-r.Context().Done():
		return r.Context().Err()
	}
	body, err := readPush(controller, r.Body)
	if err != nil {
		return err
	}
	if err := checkPack(body, s.limits.Inflated); err != nil {
		return err
	}
	return s.withRepo(author, true, func(repo *git.Repository) error {
		return s.apply(r.Context(), author, repo.Storer, body, out)
	})
}

func readPush(controller *http.ResponseController, body io.ReadCloser) ([]byte, error) {
	const timeout = time.Minute
	if err := controller.SetReadDeadline(time.Now().Add(timeout)); err == nil {
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	} else if errors.Is(err, http.ErrNotSupported) {
		// A wrapped ResponseWriter may not expose connection deadlines.
		timer := time.AfterFunc(timeout, func() { _ = body.Close() })
		defer timer.Stop()
	} else {
		return nil, err
	}
	data, err := io.ReadAll(body)
	var timeoutErr interface{ Timeout() bool }
	if errors.As(err, &timeoutErr) && timeoutErr.Timeout() {
		return nil, context.DeadlineExceeded
	}
	return data, err
}

func (s *Store) apply(ctx context.Context, author string, base storage.Storer, body []byte, out *report) error {
	pending := memory.NewStorage()
	q := quarantine{transactional.NewStorage(base, pending), pending}
	err := transport.ReceivePack(ctx, q, io.NopCloser(bytes.NewReader(body)), out, &transport.ReceivePackRequest{
		StatelessRPC: true,
		Hooks:        transport.ReceivePackHooks{PreReceive: branchesOnly},
	})
	if err != nil {
		return errors.Join(errRejected, err)
	}
	if len(pending.Objects) > 0 || len(pending.ReferenceStorage) > 0 {
		if err := q.checkBranches(); err != nil {
			return err
		}
		if err := s.checkSize(author, q.charge()); err != nil {
			return err
		}
	}
	// Don't acknowledge the update until the objects and then refs are durable.
	return q.Commit()
}

// Memory accepts refs that cannot coexist on disk (topic and topic/sub).
// Reject them before Commit starts copying objects or moving any branches.
func (q quarantine) checkBranches() error {
	refs, err := q.IterReferences()
	if err != nil {
		return err
	}
	branches := map[string]bool{}
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Name().IsBranch() {
			branches[ref.Name().String()] = true
		}
		return nil
	}); err != nil {
		return err
	}
	for name := range q.pending.ReferenceStorage {
		if !name.IsBranch() || len(name) > 4000 {
			return errRejected
		}
		for part := range strings.SplitSeq(name.String(), "/") {
			if len(part) > 250 {
				return errRejected
			}
		}
	}
	for name := range branches {
		for i := range name {
			if name[i] == '/' && branches[name[:i]] {
				return errRejected
			}
		}
	}
	return nil
}

func branchesOnly(_ context.Context, info *transport.PreReceiveInfo) error {
	for _, cmd := range info.Commands {
		if !cmd.Name.IsBranch() || cmd.Name.Validate() != nil {
			return errRejected
		}
		current, err := info.Storer.Reference(cmd.Name)
		if err == nil && current.Type() != plumbing.HashReference {
			return errRejected
		}
		if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return err
		}
		if !cmd.New.IsZero() {
			if _, err := info.Storer.EncodedObject(plumbing.CommitObject, cmd.New); err != nil {
				return errRejected
			}
		}
	}
	return nil
}

// Charge existing files at their disk length and incoming loose objects at
// uncompressed size plus room for the header and zlib overhead. Deletions
// must remain possible even when the repository has reached the ceiling.
func (q quarantine) charge() int64 {
	var size int64
	for _, obj := range q.pending.Objects {
		size += obj.Size() + obj.Size()/1000 + 128
	}
	for name := range q.pending.ReferenceStorage {
		size += int64(len(name)) + 41
	}
	return size
}
