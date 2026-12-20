package reviews

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
)

const librarySchema = `
CREATE TABLE IF NOT EXISTS library (
 seq INTEGER PRIMARY KEY AUTOINCREMENT,
 writer_id TEXT NOT NULL,
 kind TEXT NOT NULL,
 id TEXT NOT NULL,
 updated_ms INTEGER NOT NULL,
 value BLOB,
 UNIQUE(writer_id,kind,id)
);
CREATE INDEX IF NOT EXISTS library_since ON library(writer_id,seq);
`

var ErrInvalidChange = errors.New("invalid library change")

type Change struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	UpdatedAt time.Time       `json:"updated_at"`
	Deleted   bool            `json:"deleted,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type LibraryPage struct {
	Writer  model.WriterID `json:"current_writer_id"`
	Changes []Change       `json:"changes"`
	Cursor  int64          `json:"cursor"`
}

type Result struct {
	Accepted bool   `json:"accepted"`
	Current  Change `json:"current"`
}

func (s *Store) Library(ctx context.Context, since int64) (LibraryPage, error) {
	page := LibraryPage{Changes: []Change{}, Cursor: since}
	writer := Writer(ctx)
	if writer == "" {
		return page, ErrNoWriter
	}
	page.Writer = writer
	rows, err := s.db.QueryContext(ctx, `SELECT seq,kind,id,updated_ms,value FROM library WHERE writer_id=? AND seq>? ORDER BY seq`, writer, since)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c Change
		var ms int64
		var value []byte
		if err := rows.Scan(&page.Cursor, &c.Kind, &c.ID, &ms, &value); err != nil {
			return page, err
		}
		c.UpdatedAt = time.UnixMilli(ms).UTC()
		c.Value = value
		c.Deleted = value == nil
		page.Changes = append(page.Changes, c)
	}
	return page, rows.Err()
}

func (s *Store) Apply(ctx context.Context, changes []Change) ([]Result, error) {
	writer := Writer(ctx)
	if writer == "" {
		return nil, ErrNoWriter
	}
	var ids []model.ItemID
	for i := range changes {
		books, err := changes[i].validate()
		if err != nil {
			return nil, err
		}
		ids = append(ids, books...)
	}
	if len(ids) > 0 {
		found, err := s.index.ExistingItems(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if !found[id] {
				return nil, ErrInvalidChange
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	results := make([]Result, 0, len(changes))
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, c := range changes {
		c.UpdatedAt = c.UpdatedAt.UTC().Truncate(time.Millisecond)
		if !c.UpdatedAt.Before(now.Add(5 * time.Minute)) {
			c.UpdatedAt = now
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO library(writer_id,kind,id,updated_ms,value) VALUES(?,?,?,?,?)
 ON CONFLICT(writer_id,kind,id) DO UPDATE SET seq=excluded.seq, updated_ms=excluded.updated_ms, value=excluded.value
 WHERE excluded.updated_ms>library.updated_ms`, writer, c.Kind, c.ID, c.UpdatedAt.UnixMilli(), []byte(c.Value))
		if err != nil {
			return nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == 0 {
			var ms int64
			var value []byte
			if err := tx.QueryRowContext(ctx, `SELECT updated_ms,value FROM library WHERE writer_id=? AND kind=? AND id=?`, writer, c.Kind, c.ID).Scan(&ms, &value); err != nil {
				return nil, err
			}
			c.UpdatedAt = time.UnixMilli(ms).UTC()
			c.Value = value
			c.Deleted = value == nil
		}
		results = append(results, Result{Accepted: n > 0, Current: c})
	}
	return results, tx.Commit()
}
