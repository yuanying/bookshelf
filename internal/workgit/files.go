package workgit

import (
	"io"
	"io/fs"
	"testing/fstest"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/filemode"
	"github.com/go-git/go-git/v6/plumbing/object"
)

// Files returns an independent, bounded snapshot, so even a concurrent prune
// after this call cannot leave the reader with a partially readable work.
func (s *Store) Files(author, work, commit string) (fs.FS, error) {
	var files fs.FS
	err := s.withRepo(author, false, func(r *git.Repository) error {
		var err error
		files, err = s.files(r, work, commit)
		return err
	})
	return files, err
}

func (s *Store) files(r *git.Repository, work, commit string) (fs.FS, error) {
	if !component(work) || len(commit) != 40 || !plumbing.IsHash(commit) {
		return nil, fs.ErrInvalid
	}
	c, err := r.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return nil, err
	}
	root, err := c.Tree()
	if err != nil {
		return nil, err
	}
	if err := root.Validate(); err != nil {
		return nil, err
	}
	entry, err := root.FindEntry(work)
	if err != nil {
		return nil, err
	}
	if entry.Mode != filemode.Dir {
		return nil, fs.ErrInvalid
	}
	files := fstest.MapFS{}
	remaining := s.limits.Inflated
	var walk func(plumbing.Hash, string) error
	walk = func(hash plumbing.Hash, prefix string) error {
		tree, err := object.GetTree(r.Storer, hash)
		if err != nil {
			return err
		}
		if err := tree.Validate(); err != nil {
			return err
		}
		for _, e := range tree.Entries {
			if !component(e.Name) {
				return fs.ErrInvalid
			}
			name := prefix + e.Name
			if len(name) > 4096 || len(files) >= 10000 {
				return errLimit
			}
			switch e.Mode {
			case filemode.Dir:
				files[name] = &fstest.MapFile{Mode: fs.ModeDir | 0555}
				if err := walk(e.Hash, name+"/"); err != nil {
					return err
				}
			case filemode.Regular, filemode.Executable:
				blob, err := r.BlobObject(e.Hash)
				if err != nil {
					return err
				}
				if blob.Size > remaining {
					return errLimit
				}
				data, err := readBlob(blob)
				if err != nil {
					return err
				}
				remaining -= int64(len(data))
				files[name] = &fstest.MapFile{Data: data, Mode: 0444}
			default:
				return fs.ErrInvalid // never follow symlinks or gitlinks
			}
		}
		return nil
	}
	if err := walk(entry.Hash, ""); err != nil {
		return nil, err
	}
	return files, nil
}

func readBlob(blob *object.Blob) ([]byte, error) {
	reader, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, blob.Size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != blob.Size {
		return nil, io.ErrUnexpectedEOF
	}
	return data, nil
}
