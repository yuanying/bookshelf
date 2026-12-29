package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/audience"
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
	model.WorkInfo
	ID         model.ItemID     `json:"id"`
	Title      string           `json:"title"`
	Authors    []string         `json:"authors"`
	Collection model.Collection `json:"collection"`
	Date       *time.Time       `json:"date"`
	Rating     *int             `json:"rating"`
	Tags       []string         `json:"tags,omitempty"`
	Files      []model.File     `json:"files"`
	Cover      string           `json:"cover,omitempty"` // Path within the EPUB; empty when the item has no cover.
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
	p, all, err := storyParams(p, first)
	if err != nil {
		return nil, err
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

const maxStories = 500

func storyParams(p SearchParams, first int) (SearchParams, bool, error) {
	if first < 1 || p.Cursor != "" || p.Collection != "" && p.Collection != model.CollectionYukkuri {
		return p, false, ErrInvalidSearch
	}
	if p.Limit > maxStories {
		return p, false, ErrTooManyStories
	}
	p.Cursor = strconv.Itoa(first - 1)
	p.Collection = model.CollectionYukkuri
	all := p.Limit == 0
	if all {
		p.Limit = maxStories
	}
	return p, all, nil
}

// ValidateStories checks the selection without querying the index.
func ValidateStories(p SearchParams, first int) error {
	p, _, err := storyParams(p, first)
	if err != nil {
		return err
	}
	_, _, _, err = searchQuery(p, maxStories, "")
	return err
}

var ErrTooManyStories = errors.New("more than 500 stories; narrow the search or set a limit")

func (idx *Index) search(ctx context.Context, p SearchParams, maxLimit int) (Page, error) {
	visible, err := idx.visibleWorks(ctx, p.Collection)
	if err != nil {
		return Page{}, err
	}
	sql, args, offset, err := searchQuery(p, maxLimit, visible)
	if err != nil {
		return Page{}, err
	}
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

// Pass only visible IDs to SQLite so filtering precedes ordering, limits and counts.
func (idx *Index) visibleWorks(ctx context.Context, collection model.Collection) (string, error) {
	if (collection != "" && collection != model.CollectionWorks) || audience.Viewer(ctx) == "" || idx.Works.Lookup == nil {
		return "", nil
	}
	rows, err := idx.db.QueryContext(ctx, "SELECT id FROM items WHERE collection='works'")
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	var ids []model.ItemID
	for rows.Next() {
		var id model.ItemID
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		if idx.Works.CanSee(ctx, id, audience.Content) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return "", err
	}
	data, err := json.Marshal(ids)
	return string(data), err
}

func searchQuery(p SearchParams, maxLimit int, visible string) (string, []any, int, error) {
	if p.Limit < 1 || p.Limit > maxLimit || p.MinRating != nil && *p.MinRating < 0 {
		return "", nil, 0, ErrInvalidSearch
	}
	var offset int
	if p.Cursor != "" {
		n, err := strconv.ParseInt(p.Cursor, 10, 32)
		if err != nil || n < 0 {
			return "", nil, 0, ErrInvalidSearch
		}
		offset = int(n)
	}
	from, order, args, err := searchSQL(p, visible)
	if err != nil {
		return "", nil, 0, err
	}
	sql := fmt.Sprintf("SELECT doc %s ORDER BY %s LIMIT ? OFFSET ?", from, order)
	return sql, args, offset, nil
}

func searchSQL(p SearchParams, visible string) (string, string, []any, error) {
	sql := "FROM items"
	var where []string
	var args []any
	add := func(expr string, arg any) { where = append(where, expr); args = append(args, arg) }
	order := "items.id"
	if q := strings.TrimSpace(p.Query); q != "" {
		if utf8.RuneCountInString(q) >= 3 {
			phrase := `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
			if visible == "" {
				sql += " JOIN terms ON terms.rowid=items.rowid"
				add("terms MATCH ?", phrase)
			} else {
				// FTS rank depends on every document in a table. Use a fixed
				// rank for works, so hidden works cannot reorder visible hits.
				sql += ` JOIN (SELECT rowid AS rid,rank FROM terms WHERE terms MATCH ?
 UNION ALL SELECT rowid,0 FROM work_terms WHERE work_terms MATCH ?) ON rid=items.rowid`
				args = append(args, phrase, phrase)
			}
			order = "rank, items.id"
		} else {
			if visible == "" {
				sql += " JOIN terms ON terms.rowid=items.rowid"
			} else {
				sql += ` JOIN (SELECT rowid AS rid,title,authors,synopsis,tags FROM terms
 UNION ALL SELECT rowid,title,authors,synopsis,tags FROM work_terms) ON rid=items.rowid`
			}
			where = append(where, "(instr(lower(title),lower(?)) OR instr(lower(authors),lower(?)) OR instr(lower(synopsis),lower(?)) OR instr(lower(tags),lower(?)))")
			args = append(args, q, q, q, q)
		}
	}
	if p.Collection == "" || p.Collection == model.CollectionWorks {
		if visible == "" {
			where = append(where, "collection<>'works'")
		} else {
			add("(collection<>'works' OR items.id IN (SELECT value FROM json_each(?)))", visible)
		}
	}
	switch p.Collection {
	case "":
	case model.CollectionKindle, model.CollectionNarou, model.CollectionYukkuri, model.CollectionWorks:
		add("collection=?", p.Collection)
	default:
		return "", "", nil, ErrInvalidSearch
	}
	if p.Author != "" {
		add("EXISTS(SELECT 1 FROM json_each(doc,'$.authors') WHERE value=?)", p.Author)
	}
	if p.DateFrom != "" && p.DateTo != "" && p.DateFrom > p.DateTo {
		return "", "", nil, ErrInvalidSearch
	}
	if p.DateFrom != "" {
		from, err := time.ParseInLocation(time.DateOnly, p.DateFrom, japan)
		if err != nil {
			return "", "", nil, ErrInvalidSearch
		}
		add("published>=?", from.Unix())
	}
	if p.DateTo != "" {
		to, err := time.ParseInLocation(time.DateOnly, p.DateTo, japan)
		if err != nil {
			return "", "", nil, ErrInvalidSearch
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
		return "", "", nil, ErrInvalidSearch
	}
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}

	return sql, order, args, nil
}

type StoryLink struct {
	ID    model.ItemID `json:"id"`
	Title string       `json:"title"`
}

type Neighbors struct {
	Prev     *StoryLink `json:"prev,omitempty"`
	Next     *StoryLink `json:"next,omitempty"`
	Position int        `json:"position"`
	Total    int        `json:"total"`
}

func (idx *Index) StoryNeighbors(ctx context.Context, id model.ItemID, p SearchParams) (Neighbors, error) {
	if p.Collection != "" && p.Collection != model.CollectionYukkuri || p.MinRating != nil && *p.MinRating < 0 || p.Limit != 0 || p.Cursor != "" {
		return Neighbors{}, ErrInvalidSearch
	}
	p.Collection = model.CollectionYukkuri
	from, order, args, err := searchSQL(p, "")
	if err != nil {
		return Neighbors{}, err
	}
	query := fmt.Sprintf(`WITH ranked AS (
 SELECT items.id, row_number() OVER (ORDER BY %s) AS pos, count(*) OVER () AS total %s
 )
 SELECT current.pos,current.total,near.pos,near.id,json_extract(items.doc,'$.title')
 FROM ranked current JOIN ranked near ON near.pos BETWEEN current.pos-1 AND current.pos+1
 JOIN items ON items.id=near.id WHERE current.id=?`, order, from)
	rows, err := idx.db.QueryContext(ctx, query, append(args, id)...)
	if err != nil {
		return Neighbors{}, err
	}
	defer func() { _ = rows.Close() }()
	var result Neighbors
	for rows.Next() {
		var link StoryLink
		var pos int
		if err := rows.Scan(&result.Position, &result.Total, &pos, &link.ID, &link.Title); err != nil {
			return Neighbors{}, err
		}
		if pos < result.Position {
			result.Prev = &link
		}
		if pos > result.Position {
			result.Next = &link
		}
	}
	if err := rows.Err(); err != nil {
		return Neighbors{}, err
	}
	if result.Position == 0 {
		return Neighbors{}, fs.ErrNotExist
	}
	return result, nil
}

// Author summarizes the items credited to one author within a collection.
type Author struct {
	Name   string     `json:"name"`
	Count  int        `json:"count"`
	Rating *int       `json:"rating"` // Sum of the items' ratings; nil when none is rated.
	Latest *time.Time `json:"latest"`
}

// Authors lists the authors of a collection, those with the most items first.
func (idx *Index) Authors(ctx context.Context, collection model.Collection) ([]Author, error) {
	switch collection {
	case model.CollectionKindle, model.CollectionNarou, model.CollectionYukkuri, model.CollectionWorks:
	default:
		return nil, ErrInvalidSearch
	}
	visible, err := idx.visibleWorks(ctx, collection)
	if err != nil {
		return nil, err
	}
	if visible == "" {
		visible = "[]"
	}
	rows, err := idx.db.QueryContext(ctx, `SELECT value, COUNT(*), SUM(rating), MAX(published)
 FROM items, json_each(items.doc,'$.authors') WHERE collection=? AND value IS NOT NULL
 AND (collection<>'works' OR items.id IN (SELECT value FROM json_each(?)))
 GROUP BY value ORDER BY COUNT(*) DESC, value`, collection, visible)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	authors := []Author{}
	for rows.Next() {
		var author Author
		var latest *int64
		if err := rows.Scan(&author.Name, &author.Count, &author.Rating, &latest); err != nil {
			return nil, err
		}
		if latest != nil {
			author.Latest = new(time.Unix(*latest, 0).In(japan))
		}
		authors = append(authors, author)
	}
	return authors, rows.Err()
}
