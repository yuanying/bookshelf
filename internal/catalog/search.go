package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/model"
)

type SearchParams struct {
	Query      string           `json:"query,omitempty"`
	Collection model.Collection `json:"collection,omitempty"`
	Author     string           `json:"author,omitempty"`
	DateFrom   string           `json:"date_from,omitempty"`
	DateTo     string           `json:"date_to,omitempty"`
	MinRating  *int             `json:"min_rating,omitempty"`
	Sort       string           `json:"sort,omitempty"`
	Limit      int              `json:"limit,omitempty"`
	Cursor     string           `json:"cursor,omitempty"`
}

type Page struct {
	Items      []Hit  `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type Hit struct {
	ID         model.ItemID     `json:"id"`
	Title      string           `json:"title"`
	Authors    []string         `json:"authors"`
	Collection model.Collection `json:"collection"`
	Date       *time.Time       `json:"date"`
	Rating     *int             `json:"rating"`
	Tags       []string         `json:"tags,omitempty"`
	Files      []model.File     `json:"files"`
}

var ErrInvalidSearch = errors.New("invalid search")
var japan = time.FixedZone("JST", 9*60*60)

func (idx *Index) Search(ctx context.Context, p SearchParams) (Page, error) {
	if p.Limit == 0 {
		p.Limit = 20
	}
	return idx.search(ctx, p, 100)
}

// Stories selects one ordered set of SS for export, not a page of search results.
func (idx *Index) Stories(ctx context.Context, p SearchParams) ([]Hit, error) {
	return idx.StoriesFrom(ctx, p, 1)
}

// StoriesFrom starts at a one-based rank within the filtered search results.
func (idx *Index) StoriesFrom(ctx context.Context, p SearchParams, first int) ([]Hit, error) {
	const maxStories = 500
	if first < 1 || p.Cursor != "" || p.Collection != "" && p.Collection != model.CollectionYukkuri {
		return nil, ErrInvalidSearch
	}
	if p.Limit > maxStories {
		return nil, ErrTooManyStories
	}
	p.Cursor = strconv.Itoa(first - 1)
	p.Collection = model.CollectionYukkuri
	all := p.Limit == 0
	if all {
		p.Limit = maxStories
	}
	page, err := idx.search(ctx, p, maxStories)
	if err != nil {
		return nil, err
	}
	if all && page.NextCursor != "" {
		return nil, ErrTooManyStories
	}
	return page.Items, nil
}

var ErrTooManyStories = errors.New("more than 500 stories; narrow the search or set a limit")

func (idx *Index) search(ctx context.Context, p SearchParams, maxLimit int) (Page, error) {
	if p.Limit < 1 || p.Limit > maxLimit || p.MinRating != nil && *p.MinRating < 0 {
		return Page{}, ErrInvalidSearch
	}
	var offset int
	if p.Cursor != "" {
		n, err := strconv.ParseInt(p.Cursor, 10, 32)
		if err != nil || n < 0 {
			return Page{}, ErrInvalidSearch
		}
		offset = int(n)
	}
	sql := "SELECT doc FROM items"
	var where []string
	var args []any
	add := func(expr string, arg any) { where = append(where, expr); args = append(args, arg) }
	order := "items.id"
	if q := strings.TrimSpace(p.Query); q != "" {
		sql += " JOIN terms ON terms.rowid=items.rowid"
		if utf8.RuneCountInString(q) >= 3 {
			add("terms MATCH ?", `"`+strings.ReplaceAll(q, `"`, `""`)+`"`)
			order = "rank, items.id"
		} else {
			where = append(where, "(instr(lower(title),lower(?)) OR instr(lower(authors),lower(?)) OR instr(lower(synopsis),lower(?)) OR instr(lower(tags),lower(?)))")
			args = append(args, q, q, q, q)
		}
	}
	switch p.Collection {
	case "":
	case model.CollectionKindle, model.CollectionTech, model.CollectionComics, model.CollectionNarou, model.CollectionYukkuri:
		add("collection=?", p.Collection)
	default:
		return Page{}, ErrInvalidSearch
	}
	if p.Author != "" {
		add("EXISTS(SELECT 1 FROM json_each(doc,'$.authors') WHERE value=?)", p.Author)
	}
	if p.DateFrom != "" && p.DateTo != "" && p.DateFrom > p.DateTo {
		return Page{}, ErrInvalidSearch
	}
	if p.DateFrom != "" {
		from, err := time.ParseInLocation(time.DateOnly, p.DateFrom, japan)
		if err != nil {
			return Page{}, ErrInvalidSearch
		}
		add("published>=?", from.Unix())
	}
	if p.DateTo != "" {
		to, err := time.ParseInLocation(time.DateOnly, p.DateTo, japan)
		if err != nil {
			return Page{}, ErrInvalidSearch
		}
		add("published<?", to.AddDate(0, 0, 1).Unix())
	}
	if p.MinRating != nil {
		add("rating>=?", *p.MinRating)
	}
	switch p.Sort {
	case "", "relevance":
	case "date":
		order = "published DESC, items.id"
	case "rating":
		order = "rating DESC, items.id"
	default:
		return Page{}, ErrInvalidSearch
	}
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	sql += fmt.Sprintf(" ORDER BY %s LIMIT ? OFFSET ?", order)
	rows, err := idx.db.QueryContext(ctx, sql, append(args, p.Limit+1, offset)...)
	if err != nil {
		return Page{}, err
	}
	defer func() { _ = rows.Close() }()
	page := Page{Items: []Hit{}}
	for rows.Next() {
		if len(page.Items) == p.Limit {
			page.NextCursor = strconv.Itoa(offset + p.Limit)
			break
		}
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return Page{}, err
		}
		var hit Hit
		if err := json.Unmarshal(doc, &hit); err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, hit)
	}
	return page, rows.Err()
}
