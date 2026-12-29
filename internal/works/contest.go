package works

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

type Contest struct {
	Name   string      `json:"contest"`
	Works  []Candidate `json:"works"`
	Shared bool        `json:"shared"`
}

type Candidate struct {
	ID       model.ItemID   `json:"id"`
	Author   string         `json:"author"`
	AuthorID model.WriterID `json:"author_id"`
	Title    string         `json:"title"`
}

func (s *Shelf) candidates(ctx context.Context) map[string][]Candidate {
	groups := make(map[string][]Candidate)
	for author, repo := range s.authors {
		for _, e := range repo.current.Load().works {
			item := e.item
			if item.Contest != "" && !e.latest().Withdrawn && s.index.Works.CanSee(ctx, item.ID, audience.Content) {
				groups[item.Contest] = append(groups[item.Contest], Candidate{item.ID, s.name(author), author, item.Title})
			}
		}
	}
	for name, group := range groups {
		if !slices.ContainsFunc(group, func(c Candidate) bool { return c.AuthorID != group[0].AuthorID }) {
			delete(groups, name)
		}
	}
	return groups
}

func (s *Shelf) Contests(ctx context.Context) ([]Contest, error) {
	if reviews.Writer(ctx) != audience.Owner || audience.Viewer(ctx) != audience.Owner {
		return nil, fs.ErrNotExist
	}
	s.contests.Lock()
	defer s.contests.Unlock()
	groups := s.candidates(ctx)
	out := []Contest{}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		group := groups[name]
		slices.SortFunc(group, func(a, b Candidate) int { return strings.Compare(string(a.ID), string(b.ID)) })
		shared := true
		for _, item := range group {
			for _, peer := range group {
				if item.AuthorID == peer.AuthorID {
					continue
				}
				ok, err := s.reviews.Shared(ctx, item.ID, peer.AuthorID)
				if err != nil {
					return nil, err
				}
				if !ok {
					shared = false
					break
				}
			}
			if !shared {
				break
			}
		}
		out = append(out, Contest{name, group, shared})
	}
	return out, nil
}

var ErrChanged = errors.New("競作の候補をもう一度確認してください")

func (s *Shelf) Share(ctx context.Context, name string, ids []model.ItemID) error {
	if reviews.Writer(ctx) != audience.Owner || audience.Viewer(ctx) != audience.Owner {
		return fs.ErrNotExist
	}
	s.contests.Lock()
	defer s.contests.Unlock()
	group := s.candidates(ctx)[name]
	if len(group) == 0 || len(group) != len(ids) {
		return ErrChanged
	}
	expected := make(map[model.ItemID]bool)
	for _, item := range group {
		expected[item.ID] = true
	}
	for _, id := range ids {
		if !expected[id] {
			return ErrChanged
		}
		delete(expected, id)
	}
	return s.reviews.ShareWorks(ctx, ids)
}
