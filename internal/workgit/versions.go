package workgit

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/yuanying/bookshelf/internal/model"
)

// Version is one handoff. Withdrawn applies to the entire work, including
// previous versions. Only the latest version determines that state.
type Version struct {
	Readers           []model.Reader `json:"-"`
	Audience          model.Audience `json:"audience"`
	FirstHouseVersion int            `json:"-"`
	OpenedAt          time.Time      `json:"-"`
	Number            int            `json:"version"`
	Commit            string         `json:"commit"`
	PublishedAt       time.Time      `json:"published_at"`
	Withdrawn         bool           `json:"withdrawn"`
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

var ErrNarrow = errors.New("読める人は外せません。狭い範囲には戻せません")

func (s *Store) Publish(author, work, commit string, scope model.Audience, validate func(fs.FS) error) (Version, error) {
	if validate == nil {
		return Version{}, fs.ErrInvalid
	}
	return s.Deliver(author, work, commit, scope, Choice{}, validate)
}

func (s *Store) OpenWork(author, work string) (Version, error) {
	return s.Deliver(author, work, "", model.House, Choice{}, nil)
}

// Deliver validates the manuscript and confirms the exact current grant history
// under the same author lock as the single ref write. A nil validator means
// widening the latest edition, not publishing a new commit.
func (s *Store) Deliver(author, work, commit string, scope model.Audience, choice Choice, validate func(fs.FS) error) (Version, error) {
	var v Version
	err := s.withRepo(author, false, func(r *git.Repository) error {
		history, err := versions(r, work)
		if err != nil {
			return err
		}
		var last Version
		if len(history) > 0 {
			last = history[len(history)-1]
		}
		opening := validate == nil
		if opening {
			if commit != "" || last.Number == 0 || last.Withdrawn {
				return fs.ErrNotExist
			}
			commit = last.Commit
		} else {
			files, err := s.files(r, work, commit)
			if err != nil {
				return err
			}
			if err := validate(files); err != nil {
				return err
			}
			commit = plumbing.NewHash(commit).String()
		}
		added, err := choice.selectReaders(last, scope, opening)
		if err != nil {
			return err
		}
		at := time.Now().UTC()
		v = last
		var suffix string
		if last.Commit == commit && !last.Withdrawn {
			if scope == last.Audience && len(added) == 0 {
				return nil
			}
			if at.Before(last.PublishedAt) {
				return fs.ErrInvalid
			}
			suffix = fmt.Sprintf("%d-open-%d", v.Number, at.UnixNano())
			if scope == model.Chosen {
				suffix = fmt.Sprintf("%d-add-%d", v.Number, at.UnixNano())
			}
		} else {
			v.Number, v.Commit, v.PublishedAt, v.Withdrawn = len(history)+1, commit, at, false
			suffix = fmt.Sprintf("%d-%d-%s", v.Number, at.UnixNano(), scope)
		}
		v.Audience = scope
		if scope == model.House && v.FirstHouseVersion == 0 {
			v.FirstHouseVersion, v.OpenedAt = v.Number, at
		}
		v.Readers = appendReaders(last.Readers, added, v.Number, at)
		name := plumbing.ReferenceName(prefix(work) + suffix + encodeIDs(added))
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
	opened := map[string]Version{}
	grants := map[string][]grant{}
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
		if err != nil || n < 1 || strconv.Itoa(n) != number || ref.Type() != plumbing.HashReference {
			return fs.ErrInvalid
		}
		if stamp == "withdrawn" {
			if hidden[work] == nil {
				hidden[work] = map[int]string{}
			}
			hidden[work][n] = ref.Hash().String()
			return nil
		}
		stamp, kind, _ := strings.Cut(stamp, "-")
		if stamp == "add" || kind == "chosen" || strings.HasPrefix(kind, "chosen/") {
			label, raw, _ := strings.Cut(kind, "/")
			ids, err := decodeIDs(raw)
			if err != nil {
				return err
			}
			addition := stamp == "add"
			if addition {
				stamp = label
			}
			ns, err := strconv.ParseInt(stamp, 10, 64)
			if err != nil || ns <= 0 {
				return fs.ErrInvalid
			}
			grants[work] = append(grants[work], grant{n, ref.Hash().String(), time.Unix(0, ns).UTC(), ids, addition})
			if addition {
				return nil
			}
			kind = "chosen"
		}
		if stamp == "open" {
			ns, err := strconv.ParseInt(kind, 10, 64)
			if err != nil || ns <= 0 || opened[work].Number != 0 {
				return fs.ErrInvalid
			}
			opened[work] = Version{Number: n, Commit: ref.Hash().String(), OpenedAt: time.Unix(0, ns).UTC()}
			return nil
		}
		ns, err := strconv.ParseInt(stamp, 10, 64)
		scope := model.Audience(kind)
		if err != nil || ns <= 0 || (scope != model.OwnerOnly && scope != model.House && scope != model.Chosen) {
			return fs.ErrInvalid
		}
		all[work] = append(all[work], Version{Number: n, Commit: ref.Hash().String(), PublishedAt: time.Unix(0, ns).UTC(), Audience: scope})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for work, mark := range opened {
		if mark.Number > len(all[work]) {
			return nil, fs.ErrInvalid
		}
	}
	for work, history := range all {
		mark := opened[work]
		var first int
		var at time.Time
		slices.SortFunc(history, func(a, b Version) int { return a.Number - b.Number })
		for i := range history {
			if history[i].Number != i+1 {
				return nil, fs.ErrInvalid
			}
			v := &history[i]
			if v.Number == mark.Number {
				if v.Commit != mark.Commit || v.Audience == model.House || mark.OpenedAt.Before(v.PublishedAt) || first != 0 {
					return nil, fs.ErrInvalid
				}
				v.Audience, first, at = model.House, v.Number, mark.OpenedAt
			}
			if v.Audience == model.House && first == 0 {
				first, at = v.Number, v.PublishedAt
			}
			if first != 0 && v.Audience != model.House {
				return nil, fs.ErrInvalid
			}
			v.FirstHouseVersion, v.OpenedAt = first, at
			history[i].Withdrawn = hidden[work][len(history)] != ""
		}
	}
	for work, events := range grants {
		if err := applyGrants(all[work], events); err != nil {
			return nil, err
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
