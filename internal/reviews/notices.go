package reviews

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

// A review or scored version occupies one pending slot. Replacing it must
// never reuse a sequence number, even after the last slot was acknowledged.
const noticeSchema = `
CREATE TABLE IF NOT EXISTS notice_changes (
 seq INTEGER PRIMARY KEY AUTOINCREMENT,
 author TEXT NOT NULL,
 item_id TEXT NOT NULL,
 review TEXT NOT NULL,
 score_version INTEGER NOT NULL,
 first_ns INTEGER,
 changed_ns INTEGER NOT NULL,
 UNIQUE(item_id, review, score_version)
);
CREATE INDEX IF NOT EXISTS notices_by_author ON notice_changes(author,item_id,seq);
CREATE TRIGGER IF NOT EXISTS forget_review AFTER DELETE ON work_reviews BEGIN
 DELETE FROM notice_changes WHERE item_id=old.item_id AND review=old.id;
END;
CREATE TRIGGER IF NOT EXISTS forget_score AFTER DELETE ON work_scores BEGIN
 DELETE FROM notice_changes WHERE item_id=old.item_id AND review='' AND score_version=old.version;
END;
CREATE TABLE IF NOT EXISTS notice_receipts (
 author TEXT NOT NULL,
 sequences TEXT NOT NULL,
 id TEXT NOT NULL UNIQUE,
 PRIMARY KEY(author,sequences)
);
`

// RecordChange preserves the start of a burst even when the same review
// is edited repeatedly. A sent slot (NULL first_ns) starts a new burst.
func (s *Store) RecordChange(ctx context.Context, tx *sql.Tx, author model.WriterID, id model.ItemID, review string, scoreVersion int) error {
	now := time.Now().UnixNano()
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO notice_changes(author,item_id,review,score_version,first_ns,changed_ns)
 VALUES(?,?,?,?,coalesce((SELECT first_ns FROM notice_changes WHERE item_id=? AND review=? AND score_version=?),?),?)`, author, id, review, scoreVersion, id, review, scoreVersion, now, now)
	return err
}

type Notice struct {
	ID      string          `json:"id"`
	Time    time.Time       `json:"time"`
	Works   []NoticeWork    `json:"works"`
	Through int64           `json:"-"`
	Changed <-chan struct{} `json:"-"`
	Due     time.Time       `json:"-"`
}

type NoticeWork struct {
	ItemID       model.ItemID `json:"item_id"`
	Title        string       `json:"title"`
	Reviews      int          `json:"reviews"`
	ScoreChanged bool         `json:"score_changed"`
}

// WaitingForFirstNotice marks a live connection that started without a backlog.
const WaitingForFirstNotice = -1

// Closing the previous channel wakes all streams, including readers that
// have checked the database but have not entered their select yet.
func (s *Store) signalNotices() {
	s.noticeMu.Lock()
	defer s.noticeMu.Unlock()
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Store) noticeDeleted(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if n > 0 {
		s.signalNotices()
	}
	return err
}

// NextNotice subscribes before reading. Wait for Changed or Due (if set)
// before checking again. Pass 0 on connect to get the backlog immediately.
func (s *Store) NextNotice(ctx context.Context, after int64) (Notice, error) {
	s.noticeMu.Lock()
	idle := Notice{Changed: s.changed}
	s.noticeMu.Unlock()
	author := audience.Viewer(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Notice{}, err
	}
	defer func() { _ = tx.Rollback() }()

	n, seqs, err := s.pendingNotice(ctx, tx, author)
	if err != nil || len(seqs) == 0 || n.Through <= after {
		return idle, err
	}
	if after != 0 && time.Now().Before(n.Due) {
		idle.Due = n.Due
		return idle, nil
	}
	n.Changed = idle.Changed
	// Only these immutable sequence numbers may be acknowledged. A missing
	// work can return later, and editing a review replaces its sequence.
	data, err := json.Marshal(seqs)
	if err != nil {
		return Notice{}, err
	}
	key := string(data)
	err = tx.QueryRowContext(ctx, `SELECT id FROM notice_receipts WHERE author=? AND sequences=?`, author, key).Scan(&n.ID)
	if errors.Is(err, sql.ErrNoRows) {
		n.ID = rand.Text()
		_, err = tx.ExecContext(ctx, `INSERT INTO notice_receipts(author,sequences,id) VALUES(?,?,?)`, author, key, n.ID)
	}
	if err != nil {
		return Notice{}, err
	}
	if !n.Due.IsZero() {
		if _, err := tx.ExecContext(ctx, `UPDATE notice_changes SET first_ns=NULL WHERE seq IN (SELECT value FROM json_each(?))`, key); err != nil {
			return Notice{}, err
		}
		n.Due = time.Time{}
	}
	if err := tx.Commit(); err != nil {
		return Notice{}, err
	}
	for i, w := range n.Works {
		n.Works[i].Title = s.noticeTitle(ctx, w.ItemID)
	}
	return n, nil
}

func (s *Store) pendingNotice(ctx context.Context, tx *sql.Tx, author model.WriterID) (Notice, []int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT item_id,seq,review<>'',first_ns,changed_ns
 FROM notice_changes WHERE author=? ORDER BY item_id,seq`, author)
	if err != nil {
		return Notice{}, nil, err
	}
	defer func() { _ = rows.Close() }()
	var n Notice
	var seqs []int64
	var previous model.ItemID
	var visible bool
	var first time.Time
	for rows.Next() {
		var id model.ItemID
		var seq, changed int64
		var review bool
		var start sql.NullInt64
		if err := rows.Scan(&id, &seq, &review, &start, &changed); err != nil {
			return Notice{}, nil, err
		}
		if id != previous {
			previous = id
			// A restore may permanently remove one work. A transient lookup
			// failure instead ends the stream so the receiver retries the batch.
			visible, err = s.index.Works.Check(ctx, id, audience.Notice)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return Notice{}, nil, err
			}
			if visible {
				n.Works = append(n.Works, NoticeWork{ItemID: id})
			}
		}
		if !visible {
			continue
		}
		w := &n.Works[len(n.Works)-1]
		if review {
			w.Reviews++
		} else {
			w.ScoreChanged = true
		}
		seqs = append(seqs, seq)
		n.Through = max(n.Through, seq)
		if t := time.Unix(0, changed).UTC(); t.After(n.Time) {
			n.Time = t
		}
		if t := time.Unix(0, start.Int64); start.Valid && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	if !first.IsZero() {
		n.Due = n.Time.Add(time.Minute)
		if limit := first.Add(5 * time.Minute); limit.Before(n.Due) {
			n.Due = limit
		}
	}
	return n, seqs, rows.Err()
}

func (s *Store) noticeTitle(ctx context.Context, id model.ItemID) string {
	if item, err := s.index.GetItem(ctx, id); err == nil && item.Title != "" {
		return item.Title
	}
	return strings.TrimPrefix(string(id), "works:"+string(audience.Viewer(ctx))+":")
}

// Keep issued IDs so retrying an ack succeeds even after newer acks.
func (s *Store) AckNotice(ctx context.Context, id string) error {
	author := audience.Viewer(ctx)
	var sequences string
	err := s.db.QueryRowContext(ctx, `SELECT sequences FROM notice_receipts WHERE author=? AND id=?`, author, id).Scan(&sequences)
	if errors.Is(err, sql.ErrNoRows) {
		return fs.ErrNotExist
	}
	if err != nil {
		return err
	}
	return s.noticeDeleted(s.db.ExecContext(ctx, `DELETE FROM notice_changes WHERE author=? AND seq IN (SELECT value FROM json_each(?))`, author, sequences))
}
