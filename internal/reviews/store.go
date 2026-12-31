package reviews

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/storage"
)

const MaxBodyBytes = 64 << 10

var (
	ErrInvalidBody = errors.New("invalid review body")
	ErrNoWriter    = errors.New("authenticated writer required")
)

type writerKey struct{}

// WithWriter records the writer identified by the Web or MCP authenticator.
func WithWriter(ctx context.Context, id model.WriterID) context.Context {
	return context.WithValue(ctx, writerKey{}, id)
}

func Writer(ctx context.Context) model.WriterID {
	id, _ := ctx.Value(writerKey{}).(model.WriterID)
	return id
}

type Store struct {
	db    *sql.DB
	index *catalog.Index

	noticeMu sync.Mutex
	changed  chan struct{}

	// LockPublication serializes review creation with opening an edition to the house.
	LockPublication func(model.WriterID) func()
	// CheckVersion checks delivery, and, for a nonempty quote, that it is from the body.
	CheckVersion func(ctx context.Context, id model.ItemID, version int, quote string) bool
}

const schema = workSchema + noticeSchema + librarySchema + `
CREATE TABLE IF NOT EXISTS reviews (
 item_id TEXT NOT NULL,
 writer_id TEXT NOT NULL,
 body TEXT NOT NULL,
 updated_ns INTEGER NOT NULL,
 PRIMARY KEY(item_id, writer_id)
);
CREATE INDEX IF NOT EXISTS by_writer ON reviews(writer_id, updated_ns DESC);
`

func Open(books, filename string, index *catalog.Index) (*Store, error) {
	db, err := storage.Open(books, filename, schema)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// v0.7 inserts explicit columns and ignores this nullable addition.
	var present int
	err = db.QueryRow("SELECT count(*) FROM pragma_table_info('work_reviews') WHERE name='recipients'").Scan(&present)
	if err == nil && present == 0 {
		_, err = db.Exec("ALTER TABLE work_reviews ADD COLUMN recipients TEXT")
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, index: index, changed: make(chan struct{})}, nil
}

func (s *Store) Close() error {
	err := s.db.Close()
	s.signalNotices()
	return err
}

func (s *Store) Put(ctx context.Context, id model.ItemID, body string) (model.Review, error) {
	writer := Writer(ctx)
	if writer == "" {
		return model.Review{}, ErrNoWriter
	}
	if len(body) > MaxBodyBytes || !utf8.ValidString(body) || strings.TrimSpace(body) == "" {
		return model.Review{}, ErrInvalidBody
	}
	if id.IsWork() {
		return model.Review{}, fs.ErrNotExist
	}
	found, err := s.index.ExistingItems(ctx, []model.ItemID{id})
	if err != nil {
		return model.Review{}, err
	}
	if !found[id] {
		return model.Review{}, fs.ErrNotExist
	}
	r := model.Review{ItemID: id, WriterID: writer, Body: body, UpdatedAt: time.Now().UTC()}
	_, err = s.db.ExecContext(ctx, `INSERT INTO reviews(item_id, writer_id, body, updated_ns) VALUES(?,?,?,?)
		ON CONFLICT(item_id, writer_id) DO UPDATE SET body=excluded.body, updated_ns=excluded.updated_ns`,
		id, writer, body, r.UpdatedAt.UnixNano())
	return r, err
}

func (s *Store) Delete(ctx context.Context, id model.ItemID) error {
	writer := Writer(ctx)
	if writer == "" {
		return ErrNoWriter
	}
	// Deleting an absent review is also a no-op.
	if id.IsWork() {
		return nil
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM reviews WHERE item_id=? AND writer_id=?", id, writer)
	return err
}

type Entry struct {
	model.Review
	Audience    model.Audience `json:"audience,omitempty"`
	ItemMissing bool           `json:"item_missing"`
	ReviewID    string         `json:"review_id,omitempty"`
	Version     int            `json:"version,omitempty"`
}

func (s *Store) ByItem(ctx context.Context, id model.ItemID) ([]Entry, error) {
	return s.list(ctx, "item_id=?", string(id))
}

func (s *Store) ByWriter(ctx context.Context, writer model.WriterID) ([]Entry, error) {
	return s.list(ctx, "writer_id=?", string(writer))
}

// Recent returns the newest reviews by every writer.
func (s *Store) Recent(ctx context.Context, limit int) ([]Entry, error) {
	entries, err := s.list(ctx, "writer_id<>?", "")
	return entries[:min(limit, len(entries))], err
}

func (s *Store) Missing(ctx context.Context) ([]Entry, error) {
	entries, err := s.list(ctx, "writer_id<>?", "")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(e Entry) bool { return !e.ItemMissing }), nil
}

func (s *Store) list(ctx context.Context, filter, value string) ([]Entry, error) {
	if Writer(ctx) == "" {
		return nil, ErrNoWriter
	}
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
 SELECT item_id, writer_id, body, updated_ns, '' AS review_id, 0 AS version, 0 AS created_ns, NULL AS recipients FROM reviews
 UNION ALL
 SELECT item_id, ?, body, updated_ns, id, version, created_ns, recipients FROM work_reviews
 ) WHERE `+filter+` ORDER BY updated_ns DESC, item_id, writer_id, review_id`, audience.Owner, value)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	entries := []Entry{}
	var ids []model.ItemID
	for rows.Next() {
		var entry Entry
		var ns, created int64
		var saved snapshot
		if err := rows.Scan(&entry.ItemID, &entry.WriterID, &entry.Body, &ns, &entry.ReviewID, &entry.Version, &created, &saved); err != nil {
			return nil, err
		}
		if entry.ItemID.IsWork() {
			var ok bool
			entry.Audience, ok = s.index.Works.StoredReview(ctx, entry.ItemID, entry.Version, time.Unix(0, created), saved.Snapshot)
			if !ok {
				continue
			}
		}
		entry.UpdatedAt = time.Unix(0, ns).UTC()
		entries = append(entries, entry)
		ids = append(ids, entry.ItemID)
	}
	if err := rows.Err(); err != nil || len(entries) == 0 {
		return entries, err
	}
	found, err := s.index.ExistingItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	visible := entries[:0]
	for _, entry := range entries {
		exists, visibleItem := found[entry.ItemID]
		if !visibleItem {
			continue
		}
		entry.ItemMissing = !exists
		visible = append(visible, entry)
	}
	return visible, nil
}
