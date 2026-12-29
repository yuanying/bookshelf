// Package audience decides which resident works a verified reader can see.
package audience

import (
	"context"
	"errors"
	"regexp"
	"strings"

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
	Author model.WriterID
	State  State
}

// Policy consults the authoritative records, never a decision stored in the index.
type Policy struct {
	Authors Authors
	Lookup  func(context.Context, model.ItemID) (Work, error)
}

// CanPreview checks an author's private namespace before opening a commit.
// Drafts have no handoff and thus no entry in Lookup.
func (p Policy) CanPreview(ctx context.Context, author model.WriterID) bool {
	return p.canSeeWork(Preview, Work{Author: author, State: Draft}, Viewer(ctx))
}

func (p Policy) CanSee(ctx context.Context, id model.ItemID, target Target) bool {
	allowed, err := p.Check(ctx, id, target)
	return err == nil && allowed
}

// Check preserves lookup errors for callers that must distinguish a missing
// work from a temporary outage. Never expose these errors to a reader.
func (p Policy) Check(ctx context.Context, id model.ItemID, target Target) (bool, error) {
	viewer := Viewer(ctx)
	if viewer == "" || p.Lookup == nil {
		return false, nil
	}
	work, err := p.Lookup(ctx, id)
	if err != nil {
		return false, err
	}
	return p.canSeeWork(target, work, viewer), nil
}

func (p Policy) canSeeWork(target Target, work Work, viewer model.WriterID) bool {
	if !p.Authors.includes(work.Author) {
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
		return viewer == Owner || target == Content
	}
	return false
}
