// Package audience decides which resident works a verified reader can see.
package audience

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
)

const Owner model.WriterID = "yuanying"

type Authors map[string]model.WriterID

var residentID = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]{0,63}$`)
var serviceAccount = regexp.MustCompile(`^system:serviceaccount:[a-z0-9]([-a-z0-9]*[a-z0-9])?:[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)

func Resident(id string) bool { return residentID.MatchString(id) && id != string(Owner) }

func ParseAuthors(mapping, relay string) (Authors, error) {
	authors := Authors{}
	if mapping == "" {
		return authors, nil
	}
	for pair := range strings.SplitSeq(mapping, ",") {
		sub, name, ok := strings.Cut(pair, "=")
		id := model.WriterID(name)
		if !ok || !serviceAccount.MatchString(sub) || sub == relay || !Resident(name) || authors[sub] != "" || authors.includes(id) {
			return nil, errors.New("work authors must be unique ServiceAccount=resident pairs excluding the owner and MCP relay")
		}
		authors[sub] = id
	}
	return authors, nil
}

// FileViewer identifies a resident admitted to /files/ by gated. An unmapped
// ServiceAccount stays in its own namespace, never an author ID.
func (a Authors) FileViewer(subject, relay string) model.WriterID {
	if subject == relay || !serviceAccount.MatchString(subject) {
		return ""
	}
	if author := a[subject]; author != "" {
		return author
	}
	return model.WriterID(subject)
}

func (a Authors) includes(id model.WriterID) bool {
	for _, author := range a {
		if author == id {
			return true
		}
	}
	return false
}

type viewerKey struct{}

// WithViewer records a verified identity, independently of review write access.
func WithViewer(ctx context.Context, id model.WriterID) context.Context {
	return context.WithValue(ctx, viewerKey{}, id)
}

func Viewer(ctx context.Context) model.WriterID {
	id, _ := ctx.Value(viewerKey{}).(model.WriterID)
	return id
}

type State int

const (
	Draft State = iota + 1
	Published
	Withdrawn
)

type Target int

const (
	Content Target = iota + 1 // Includes past versions, reviews and replies.
	Score
	Preview
	Notice
)

type Work struct {
	Readers           []model.Reader
	Latest            int
	FirstHouseVersion int
	OpenedAt          time.Time
	Author            model.WriterID
	State             State
}

// Scope returns the readers of an edition, independent of withdrawal.
func (w Work) Scope(version int) model.Audience {
	if w.FirstHouseVersion > 0 && version >= w.FirstHouseVersion && version <= w.Latest && !w.OpenedAt.IsZero() {
		return model.House
	}
	for _, r := range w.Readers {
		if version >= r.FirstVersion && version <= w.Latest {
			return model.Chosen
		}
	}
	return model.OwnerOnly
}

// ReviewScope never widens an existing review, even when edited or answered.
func (w Work) ReviewScope(version int, created time.Time) model.Audience {
	if created.After(w.OpenedAt) && w.Scope(version) == model.House {
		return model.House
	}
	return model.OwnerOnly
}

// Policy consults the authoritative records, never a decision stored in the index.
type Policy struct {
	Names   map[model.WriterID]string
	Authors Authors
	Readers map[model.WriterID]string
	Lookup  func(context.Context, model.ItemID) (Work, error)
}

func (p Policy) AuthorName(id model.WriterID) string {
	if name := p.Names[id]; name != "" {
		return name
	}
	return string(id)
}

// CanPreview checks an author's private namespace before opening a commit.
// Drafts have no handoff and thus no entry in Lookup.
func (p Policy) CanPreview(ctx context.Context, author model.WriterID) bool {
	return p.canSeeWork(Preview, Work{Author: author, State: Draft}, Viewer(ctx), model.OwnerOnly)
}

func (p Policy) CanSee(ctx context.Context, id model.ItemID, target Target) bool {
	allowed, err := p.Check(ctx, id, target)
	return err == nil && allowed
}

func (p Policy) CanReadVersion(ctx context.Context, id model.ItemID, version int) bool {
	w, err := p.resolve(ctx, id)
	return err == nil && p.canSeeWork(Content, w, Viewer(ctx), w.scopeFor(Viewer(ctx), version, p.Readers))
}

func (w Work) scopeFor(viewer model.WriterID, version int, names map[model.WriterID]string) model.Audience {
	scope := w.Scope(version)
	if scope == model.Chosen {
		for _, r := range w.Readers {
			if names[viewer] != "" && r.ID == viewer && version >= r.FirstVersion && !r.Since.IsZero() {
				return model.Chosen
			}
		}
		return model.OwnerOnly
	}
	return scope
}

// Recipients never discloses the other readers to a chosen reader.
func (p Policy) Recipients(ctx context.Context, w Work, ids []model.WriterID) []model.Reader {
	if v := Viewer(ctx); v != Owner && v != w.Author {
		return nil
	}
	var out []model.Reader
	for _, r := range w.Readers {
		if ids != nil && !slices.Contains(ids, r.ID) {
			continue
		}
		r.Name = p.Readers[r.ID]
		if r.Name == "" {
			r.Name = string(r.ID)
		}
		out = append(out, r)
	}
	return out
}

// Snapshot is immutable. Legacy rows have no snapshot and only ever used owner/house.
type Snapshot struct {
	Scope   model.Audience
	IDs     []model.WriterID
	Created time.Time
}

// NewReview checks the readership shown to the owner, including changes
// from one chosen group to another on the same edition.
func (w Work) NewReview(version int, expected model.Audience, ids []model.WriterID, authorOnly bool, now time.Time) (Snapshot, bool) {
	if w.State != Published || version < 1 || (w.Latest > 0 && version > w.Latest) || w.Scope(version) != expected {
		return Snapshot{}, false
	}
	saved := Snapshot{Scope: expected, Created: now}
	if expected == model.Chosen {
		for _, r := range w.Readers {
			if r.FirstVersion <= version {
				saved.IDs = append(saved.IDs, r.ID)
			}
		}
	}
	slices.Sort(saved.IDs)
	if !slices.Equal(saved.IDs, slices.Sorted(slices.Values(ids))) {
		return Snapshot{}, false
	}
	if authorOnly {
		saved.Scope = model.OwnerOnly
		saved.IDs = nil
	}
	return saved, true
}

func (p Policy) Review(ctx context.Context, id model.ItemID, version int, created time.Time) (model.Audience, bool) {
	return p.StoredReview(ctx, id, version, created, Snapshot{})
}

func (p Policy) StoredReview(ctx context.Context, id model.ItemID, version int, created time.Time, saved Snapshot) (model.Audience, bool) {
	w, err := p.resolve(ctx, id)
	if err != nil {
		return "", false
	}
	scope := saved.Scope
	viewer := Viewer(ctx)
	if scope == "" {
		scope = w.ReviewScope(version, created)
	}
	if viewer != Owner && viewer != w.Author {
		current := w.scopeFor(viewer, version, p.Readers)
		switch scope {
		case model.Chosen:
			if current == model.OwnerOnly || p.Readers[viewer] == "" || !slices.Contains(saved.IDs, viewer) {
				return "", false
			}
		case model.House:
			if current != model.House {
				return "", false
			}
		default:
			return "", false
		}
	}
	return scope, p.canSeeWork(Content, w, viewer, scope)
}

func (p Policy) resolve(ctx context.Context, id model.ItemID) (Work, error) {
	if p.Lookup == nil || Viewer(ctx) == "" {
		return Work{}, nil
	}
	return p.Lookup(ctx, id)
}

// Check preserves lookup errors for callers that must distinguish a missing
// work from a temporary outage. Never expose these errors to a reader.
func (p Policy) Check(ctx context.Context, id model.ItemID, target Target) (bool, error) {
	work, err := p.resolve(ctx, id)
	if err != nil {
		return false, err
	}
	return p.canSeeWork(target, work, Viewer(ctx), work.scopeFor(Viewer(ctx), work.Latest, p.Readers)), nil
}

func (p Policy) canSeeWork(target Target, work Work, viewer model.WriterID, scope model.Audience) bool {
	if viewer == "" || !p.Authors.includes(work.Author) {
		return false
	}
	switch work.State {
	case Draft, Published, Withdrawn:
	default:
		return false
	}
	switch target {
	case Preview, Notice:
		return viewer == work.Author
	case Content, Score:
		if viewer == work.Author {
			return true
		}
		if work.State != Published {
			return false
		}
		return viewer == Owner || target == Content && (scope == model.House || scope == model.Chosen)
	}
	return false
}
