package workgit

import (
	"encoding/base64"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

// Choice supplies the full set on publish, additions only on open.
type Choice struct {
	IDs   []model.WriterID
	Check func(last Version, added []model.WriterID) error
}

func (c Choice) selectReaders(last Version, scope model.Audience, opening bool) ([]model.WriterID, error) {
	if last.Audience == model.House && scope != model.House || scope == model.OwnerOnly && len(last.Readers) > 0 {
		return nil, ErrNarrow
	}
	if scope != model.Chosen && scope != model.House && (scope != model.OwnerOnly || opening) {
		return nil, fs.ErrInvalid
	}
	if (scope == model.Chosen) != (len(c.IDs) > 0) {
		return nil, fs.ErrInvalid
	}
	var added []model.WriterID
	if scope == model.Chosen {
		existing := map[model.WriterID]bool{}
		for _, r := range last.Readers {
			if !opening && !slices.Contains(c.IDs, r.ID) {
				return nil, ErrNarrow
			}
			existing[r.ID] = true
		}
		for _, id := range c.IDs {
			if !audience.Resident(string(id)) || slices.Contains(added, id) {
				return nil, fs.ErrInvalid
			}
			if !existing[id] {
				added = append(added, id)
			}
		}
		slices.Sort(added)
	}
	if scope != model.OwnerOnly && c.Check == nil {
		return nil, fs.ErrInvalid
	}
	if c.Check != nil {
		if err := c.Check(last, added); err != nil {
			return nil, err
		}
	}
	return added, nil
}

// One ref atomically carries the commit and the new recipients. Each component
// is bounded, cannot equal "editions", and cannot contain git metacharacters.
func encodeIDs(ids []model.WriterID) string {
	var out strings.Builder
	for _, id := range ids {
		out.WriteString("/r" + base64.RawURLEncoding.EncodeToString([]byte(id)))
	}
	return out.String()
}

func decodeIDs(raw string) ([]model.WriterID, error) {
	var ids []model.WriterID
	if raw == "" {
		return nil, nil
	}
	for part := range strings.SplitSeq(raw, "/") {
		s, ok := strings.CutPrefix(part, "r")
		id, err := base64.RawURLEncoding.Strict().DecodeString(s)
		if !ok || err != nil || !audience.Resident(string(id)) {
			return nil, fs.ErrInvalid
		}
		ids = append(ids, model.WriterID(id))
	}
	return ids, nil
}

type grant struct {
	number   int
	commit   string
	at       time.Time
	ids      []model.WriterID
	addition bool
}

func appendReaders(old []model.Reader, ids []model.WriterID, n int, at time.Time) []model.Reader {
	if len(ids) == 0 {
		return old
	}
	out := slices.Clone(old)
	for _, id := range ids {
		out = append(out, model.Reader{ID: id, FirstVersion: n, Since: at})
	}
	return out
}

func applyGrants(history []Version, events []grant) error {
	byVersion := map[int][]grant{}
	for _, g := range events {
		if g.number > len(history) || g.addition && len(g.ids) == 0 {
			return fs.ErrInvalid
		}
		v := history[g.number-1]
		if v.Commit != g.commit || g.at.Before(v.PublishedAt) || v.FirstHouseVersion != 0 && (v.FirstHouseVersion != g.number || g.at.After(v.OpenedAt)) {
			return fs.ErrInvalid
		}
		byVersion[g.number] = append(byVersion[g.number], g)
	}
	var readers []model.Reader
	seen := map[model.WriterID]bool{}
	for i := range history {
		v := &history[i]
		if len(readers) > 0 && v.Audience == model.OwnerOnly {
			return fs.ErrInvalid
		}
		group := byVersion[v.Number]
		slices.SortFunc(group, func(a, b grant) int { return a.at.Compare(b.at) })
		for _, g := range group {
			for _, id := range g.ids {
				if seen[id] {
					return fs.ErrInvalid
				}
				seen[id] = true
			}
			readers = appendReaders(readers, g.ids, v.Number, g.at)
			if len(readers) == 0 {
				return fs.ErrInvalid
			}
		}
		if len(readers) > 0 && v.Audience != model.House {
			v.Audience = model.Chosen
		}
		v.Readers = readers
	}
	return nil
}
