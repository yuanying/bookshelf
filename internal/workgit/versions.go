package workgit

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
)

// Version is one handoff. Withdrawn applies to the entire work, including
// previous versions. Only the latest version determines that state.
type Version struct {
	Number      int       `json:"version"`
	Commit      string    `json:"commit"`
	PublishedAt time.Time `json:"published_at"`
	Withdrawn   bool      `json:"withdrawn"`
}

// Keep the timestamp and sequence in the ref name so that a single ref
// publishes both the record and the commit. Split long encoded names to fit
// the filesystem's component limit. A withdrawal marker names one edition;
// publishing again starts visible without a second write.
func prefix(work string) string {
	name := base64.RawURLEncoding.EncodeToString([]byte(work))
	if len(name) > 200 {
		name = name[:200] + "/" + name[200:]
	}
	return "refs/bookshelf/" + name + "/editions/"
}

func marker(work string, n int) plumbing.ReferenceName {
	return plumbing.ReferenceName(prefix(work) + strconv.Itoa(n) + "-withdrawn")
}

// Publish checks every file and invokes validate under the author lock.
// The callback must not re-enter the Store for this author.
func (s *Store) Publish(author, work, commit string, validate func(fs.FS) error) (Version, error) {
	var v Version
	err := s.withRepo(author, false, func(r *git.Repository) error {
		if validate == nil {
			return fs.ErrInvalid
		}
		files, err := s.files(r, work, commit)
		if err != nil {
			return err
		}
		if err := validate(files); err != nil {
			return err
		}
		history, err := versions(r, work)
		if err != nil {
			return err
		}
		id := plumbing.NewHash(commit).String()
		if len(history) > 0 {
			last := history[len(history)-1]
			if !last.Withdrawn && last.Commit == id {
				v = last
				return nil
			}
		}
		v = Version{Number: len(history) + 1, Commit: id, PublishedAt: time.Now().UTC()}
		name := plumbing.ReferenceName(fmt.Sprintf("%s%d-%d", prefix(work), v.Number, v.PublishedAt.UnixNano()))
		if err := s.checkSize(author, int64(len(name))+41); err != nil {
			return err
		}
		return r.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(commit)))
	})
	if err != nil {
		return Version{}, err
	}
	return v, nil
}

func (s *Store) Withdraw(author, work string) error  { return s.setWithdrawn(author, work, true) }
func (s *Store) Republish(author, work string) error { return s.setWithdrawn(author, work, false) }

func (s *Store) setWithdrawn(author, work string, withdraw bool) error {
	return s.withRepo(author, false, func(r *git.Repository) error {
		history, err := versions(r, work)
		if err != nil {
			return err
		}
		if len(history) == 0 {
			return fs.ErrNotExist
		}
		last := history[len(history)-1]
		if last.Withdrawn == withdraw {
			return nil
		}
		name := marker(work, last.Number)
		if withdraw {
			return r.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(last.Commit)))
		}
		return r.Storer.RemoveReference(name)
	})
}

// Versions returns handoffs oldest first, including withdrawn works.
func (s *Store) Versions(author, work string) ([]Version, error) {
	var history []Version
	err := s.withRepo(author, false, func(r *git.Repository) error {
		var err error
		history, err = versions(r, work)
		return err
	})
	return history, err
}

func versions(r *git.Repository, work string) ([]Version, error) {
	if !component(work) {
		return nil, fs.ErrInvalid
	}
	all, err := allVersions(r)
	return all[work], err
}

// AllVersions takes a single snapshot of an author's published and withdrawn
// works. Each folder maps to its editions, oldest first. Drafts are omitted.
func (s *Store) AllVersions(author string) (map[string][]Version, error) {
	var all map[string][]Version
	err := s.withRepo(author, false, func(r *git.Repository) error {
		var err error
		all, err = allVersions(r)
		return err
	})
	return all, err
}

func allVersions(r *git.Repository) (map[string][]Version, error) {
	refs, err := r.References()
	if err != nil {
		return nil, err
	}
	all := map[string][]Version{}
	hidden := map[string]map[int]string{}
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		path, ok := strings.CutPrefix(ref.Name().String(), "refs/bookshelf/")
		if !ok {
			return nil
		}
		const sep = "/editions/"
		at := strings.LastIndex(path, sep)
		if at < 0 {
			return fs.ErrInvalid
		}
		decoded, err := base64.RawURLEncoding.DecodeString(strings.ReplaceAll(path[:at], "/", ""))
		work := string(decoded)
		if err != nil || !component(work) || prefix(work) != "refs/bookshelf/"+path[:at+len(sep)] {
			return fs.ErrInvalid
		}
		number, stamp, _ := strings.Cut(path[at+len(sep):], "-")
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 || ref.Type() != plumbing.HashReference {
			return fs.ErrInvalid
		}
		if stamp == "withdrawn" {
			if hidden[work] == nil {
				hidden[work] = map[int]string{}
			}
			hidden[work][n] = ref.Hash().String()
			return nil
		}
		ns, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			return err
		}
		all[work] = append(all[work], Version{Number: n, Commit: ref.Hash().String(), PublishedAt: time.Unix(0, ns).UTC()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for work, history := range all {
		slices.SortFunc(history, func(a, b Version) int { return a.Number - b.Number })
		for i := range history {
			if history[i].Number != i+1 {
				return nil, fs.ErrInvalid
			}
			history[i].Withdrawn = hidden[work][len(history)] != ""
		}
	}
	for work, markers := range hidden {
		for n, id := range markers {
			if n > len(all[work]) || all[work][n-1].Commit != id {
				return nil, fs.ErrInvalid
			}
		}
	}
	return all, nil
}
