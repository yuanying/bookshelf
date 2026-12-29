package audience_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

func TestWorkAudience(t *testing.T) {
	const id = "works:example"
	p := audience.Policy{Authors: audience.Authors{"sa-a": "a", "sa-b": "b", "sa-c": "c"}, Shared: func(_ context.Context, item model.ItemID, viewer model.WriterID) (bool, error) {
		return item == id && viewer == "b", nil
	}}
	for _, tc := range []struct {
		state   audience.State
		target  audience.Target
		allowed string
	}{
		{audience.Draft, audience.Content, "a"},
		{audience.Published, audience.Content, "a b yuanying"},
		{audience.Published, audience.Score, "a yuanying"},
		{audience.Published, audience.Preview, "a"},
		{audience.Published, audience.Notice, "a"},
		{audience.Withdrawn, audience.Content, "a"},
		{audience.Withdrawn, audience.Score, "a"},
	} {
		p.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
			return audience.Work{Author: "a", State: tc.state}, nil
		}
		var allowed []string
		for _, v := range []model.WriterID{"a", "b", "c", audience.Owner} {
			if p.CanSee(audience.WithViewer(t.Context(), v), id, tc.target) {
				allowed = append(allowed, string(v))
			}
		}
		if got := strings.Join(allowed, " "); got != tc.allowed {
			t.Errorf("%v/%v: got %q want %q", tc.state, tc.target, got, tc.allowed)
		}
		if p.CanSee(t.Context(), id, tc.target) {
			t.Error("viewer absent")
		}
	}
}

func TestUnreadableRecordsDoNotGrantAccess(t *testing.T) {
	ctx := audience.WithViewer(t.Context(), "b")
	failure := errors.New("unavailable")
	p := audience.Policy{Authors: audience.Authors{"sa-a": "a", "sa-b": "b"}, Lookup: func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: audience.Published}, nil
	}, Shared: func(context.Context, model.ItemID, model.WriterID) (bool, error) { return true, failure }}
	if p.CanSee(ctx, "works:a", audience.Content) || !p.CanSee(audience.WithViewer(ctx, "a"), "works:a", audience.Content) {
		t.Error("sharing failure should affect only peers")
	}
	p.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: audience.Published}, failure
	}
	if p.CanSee(audience.WithViewer(ctx, "a"), "works:a", audience.Content) {
		t.Error("unreadable publication exposed to author")
	}
}

func TestRejectAmbiguousOrPrivilegedAuthors(t *testing.T) {
	const sa = "system:serviceaccount:test:"
	for _, mapping := range []string{sa + "one=a," + sa + "two=a", sa + "one=a," + sa + "one=b", sa + "relay=a", sa + "one=yuanying", "github:yuanying=a", sa + "one=../a", sa + "one=", sa + "one=a=b"} {
		if _, err := audience.ParseAuthors(mapping, sa+"relay"); err == nil {
			t.Errorf("accepted %q", mapping)
		}
	}
}
