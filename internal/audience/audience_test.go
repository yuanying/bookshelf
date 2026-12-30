package audience_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

func TestWorkAudience(t *testing.T) {
	const id = "works:example"
	p := audience.Policy{Authors: audience.Authors{"sa-a": "a", "sa-b": "b"}}
	for _, tc := range []struct {
		state   audience.State
		target  audience.Target
		allowed string
	}{
		{audience.Draft, audience.Content, "a"},
		{audience.Published, audience.Content, "a yuanying"},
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

func TestOnlyHouseEditionsAndNewFeedbackReachOtherResidents(t *testing.T) {
	opened := time.Unix(50, 0)
	before, after := opened.Add(-1), opened.Add(1)
	p := audience.Policy{Authors: audience.Authors{"sa-a": "a", "sa-b": "b"}, Lookup: func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: audience.Published, Latest: 3, FirstHouseVersion: 2, OpenedAt: opened}, nil
	}}
	for _, viewer := range []model.WriterID{audience.Owner, "a", "b", "c", ""} {
		ctx := audience.WithViewer(t.Context(), viewer)
		privileged := viewer == audience.Owner || viewer == "a"
		for _, tc := range []struct {
			version int
			created time.Time
			public  bool
		}{
			{1, after, false}, {2, before, false}, {2, after, true}, {3, after, true},
		} {
			_, visible := p.Review(ctx, "works:a", tc.version, tc.created)
			if visible != (privileged || viewer != "" && tc.public) {
				t.Errorf("%q review %+v: %v", viewer, tc, visible)
			}
		}
		if p.CanSee(ctx, "works:a", audience.Score) != privileged {
			t.Errorf("score for %q", viewer)
		}
	}
}

func TestUnreadableRecordsDoNotGrantAccess(t *testing.T) {
	failure := errors.New("unavailable")
	p := audience.Policy{Authors: audience.Authors{"sa-a": "a"}}
	p.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: audience.Published}, failure
	}
	if p.CanSee(audience.WithViewer(t.Context(), "a"), "works:a", audience.Content) {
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
