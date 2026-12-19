package download

import (
	"net/url"
	"strconv"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

type Bundle struct {
	catalog.SearchParams
	RankFrom *int `json:"rank_from,omitempty"`
	RankTo   *int `json:"rank_to,omitempty"`
}

func (b Bundle) Selection() (catalog.SearchParams, int, error) {
	p := b.SearchParams
	if p.Collection != model.CollectionYukkuri || p.Cursor != "" {
		return p, 0, catalog.ErrInvalidSearch
	}
	if b.RankFrom == nil && b.RankTo == nil {
		return p, 1, nil
	}
	if b.RankFrom == nil || b.RankTo == nil || *b.RankFrom < 1 || *b.RankTo < *b.RankFrom || p.Limit != 0 {
		return p, 0, catalog.ErrInvalidSearch
	}
	p.Limit = *b.RankTo - *b.RankFrom + 1
	return p, *b.RankFrom, nil
}

func (b Bundle) Query() (string, error) {
	p, first, err := b.Selection()
	if err != nil {
		return "", err
	}
	if err := catalog.ValidateStories(p, first); err != nil {
		return "", err
	}
	q := url.Values{}
	for key, value := range map[string]string{
		"collection": string(b.Collection), "query": b.SearchParams.Query, "author": b.Author,
		"date_from": b.DateFrom, "date_to": b.DateTo, "sort": b.Sort,
	} {
		if value != "" {
			q.Set(key, value)
		}
	}
	if b.MinRating != nil {
		q.Set("min_rating", strconv.Itoa(*b.MinRating))
	}
	if b.Limit != 0 {
		q.Set("limit", strconv.Itoa(b.Limit))
	}
	if b.RankFrom != nil {
		q.Set("rank_from", strconv.Itoa(*b.RankFrom))
		q.Set("rank_to", strconv.Itoa(*b.RankTo))
	}
	return q.Encode(), nil
}
