package workgit

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/go-git/go-git/v6/plumbing/format/objfile"
	"github.com/go-git/go-git/v6/plumbing/revlist"
)

// CleanInitializations cannot race an authenticated request creating a repo.
// MkdirTemp appends a decimal uint32; leave other directories and links alone.
func (s *Store) CleanInitializations() error {
	s.initMu.Lock()
	defer s.initMu.Unlock()
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		suffix, ok := strings.CutPrefix(e.Name(), ".init-")
		if !ok || !e.IsDir() {
			continue
		}
		n, err := strconv.ParseUint(suffix, 10, 32)
		if err == nil && strconv.FormatUint(n, 10) == suffix {
			if err := removeInitialization(filepath.Join(s.root, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// Even a matching name might be a backup directory or a manually saved repo.
func removeInitialization(dir string) error {
	empty := true
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch name {
		case ".", "objects", "objects/info", "objects/pack", "refs", "refs/heads", "refs/tags":
			empty = e.IsDir()
		case "config", "HEAD", "HEAD.lock", "config.lock":
			empty = e.Type().IsRegular()
		default:
			empty = false
		}
		if !empty {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil || !empty {
		return err
	}
	return os.RemoveAll(dir)
}

var ErrNoRepository = errors.New("author has no repository yet")

// Archive freezes refs like fetch. Only prune must wait for the object walk;
// push and publication may proceed once the refs have been copied.
func (s *Store) Archive(author, file string) error {
	if !component(author) {
		return fs.ErrInvalid
	}
	dir := filepath.Join(s.root, author+".git")
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(s.root); err != nil {
			return err
		}
		return ErrNoRepository
	}
	lock := s.lockFor(author)
	lock.objects.RLock()
	defer lock.objects.RUnlock()
	view, err := s.snapshot(author, lock, false)
	if err != nil {
		return err
	}
	defer func() { _ = view.close() }()
	repo, err := git.Open(view, nil)
	if err != nil {
		return err
	}
	if _, err := allVersions(repo); err != nil {
		return err
	}
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(out)
	err = writeArchive(tw, dir, view)
	return errors.Join(err, tw.Close(), out.Close())
}

// Emit only the bare repository data, never hooks or local configuration.
// Stable ordering and zero timestamps make unchanged archives byte-identical.
func writeArchive(tw *tar.Writer, dir string, view *fetchView) error {
	for _, name := range []string{"refs/", "objects/"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0700}); err != nil {
			return err
		}
	}
	write := func(name, value string) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(value))}); err != nil {
			return err
		}
		_, err := io.WriteString(tw, value)
		return err
	}
	if err := write("config", "[core]\n\tbare = true\n"); err != nil {
		return err
	}
	if view.refs[plumbing.HEAD] == nil {
		return errors.New("missing HEAD")
	}
	var roots []plumbing.Hash
	for _, name := range slices.Sorted(maps.Keys(view.refs)) {
		ref := view.refs[name]
		if name != plumbing.HEAD && (!name.IsUnderRefs() || name.Validate() != nil || ref.Type() != plumbing.HashReference) {
			return fmt.Errorf("invalid ref %q", name)
		}
		if ref.Type() == plumbing.HashReference {
			roots = append(roots, ref.Hash())
		}
		if err := write(name.String(), ref.Strings()[1]+"\n"); err != nil {
			return err
		}
	}
	ids, err := revlist.Objects(view, roots, nil)
	if err != nil {
		return err
	}
	plumbing.HashesSort(ids)
	for _, id := range ids {
		if err := archiveObject(tw, dir, id); err != nil {
			return fmt.Errorf("object %s: %w", id, err)
		}
	}
	return nil
}

// Receive stores loose objects. Copy compressed bytes while checking their
// inflated size and Git object ID, without buffering even a single blob.
func archiveObject(tw *tar.Writer, dir string, id plumbing.Hash) error {
	hex := id.String()
	name := "objects/" + hex[:2] + "/" + hex[2:]
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: info.Size()}); err != nil {
		return err
	}
	r, err := objfile.NewReader(io.TeeReader(f, tw), config.SHA1)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	_, size, err := r.Header()
	if err != nil {
		return err
	}
	n, err := io.Copy(io.Discard, r)
	if err != nil {
		return err
	}
	if n != size || r.Hash() != id {
		return errors.New("object size or hash mismatch")
	}
	return nil
}
