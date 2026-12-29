package reviews

import (
	"context"
	"crypto/rand"
	"database/sql"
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
CREATE INDEX IF NOT EXISTS notices_by_author ON notice_changes(author,seq);
CREATE TRIGGER IF NOT EXISTS forget_review AFTER DELETE ON work_reviews BEGIN
 DELETE FROM notice_changes WHERE item_id=old.item_id AND review=old.id;
END;
CREATE TRIGGER IF NOT EXISTS forget_score AFTER DELETE ON work_scores BEGIN
 DELETE FROM notice_changes WHERE item_id=old.item_id AND review='' AND score_version=old.version;
END;
CREATE TABLE IF NOT EXISTS notice_receipts (
 author TEXT NOT NULL,
 through_seq INTEGER NOT NULL,
 slots INTEGER NOT NULL,
 id TEXT NOT NULL UNIQUE,
 PRIMARY KEY(author,through_seq,slots)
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
	ID      string       `json:"id"`
	Time    time.Time    `json:"time"`
	Works   []NoticeWork `json:"works"`
	Through int64        `json:"-"`
}

type NoticeWork struct {
	ItemID       model.ItemID `json:"item_id"`
	Title        string       `json:"title"`
	Reviews      int          `json:"reviews"`
	ScoreChanged bool         `json:"score_changed"`
}

// WaitingForFirstNotice marks a live connection that started without a backlog.
const WaitingForFirstNotice = -1

// NextNotice returns a zero notice when idle. Pass 0 on connect to receive
// the backlog immediately, then the last Through or WaitingForFirstNotice.
func (s *Store) NextNotice(ctx context.Context, after int64) (Notice, error) {
	author := audience.Viewer(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Notice{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var n Notice
	var first sql.NullInt64
	var changed int64
	var slots int
	err = tx.QueryRowContext(ctx, `SELECT coalesce(max(seq),0),count(*),min(first_ns),coalesce(max(changed_ns),0) FROM notice_changes WHERE author=?`, author).Scan(&n.Through, &slots, &first, &changed)
	if err != nil || slots == 0 || n.Through <= after {
		return Notice{}, err
	}
	n.Time = time.Unix(0, changed).UTC()
	if after != 0 && first.Valid && time.Since(n.Time) < time.Minute && time.Since(time.Unix(0, first.Int64)) < 5*time.Minute {
		return Notice{}, nil
	}
	n.Works, err = pendingWorks(ctx, tx, author)
	if err != nil {
		return Notice{}, err
	}
	// Never allow a receipt to cover something we cannot show. Notice
	// authorization uses only the work state, never the sharing database.
	for _, w := range n.Works {
		if !s.index.Works.CanSee(ctx, w.ItemID, audience.Notice) {
			return Notice{}, nil
		}
	}
	// With a fixed high-water mark the set can only shrink (deletion or
	// partial ack). Its size distinguishes those snapshots on reconnect.
	err = tx.QueryRowContext(ctx, `SELECT id FROM notice_receipts WHERE author=? AND through_seq=? AND slots=?`, author, n.Through, slots).Scan(&n.ID)
	if errors.Is(err, sql.ErrNoRows) {
		n.ID = rand.Text()
		_, err = tx.ExecContext(ctx, `INSERT INTO notice_receipts(author,through_seq,slots,id) VALUES(?,?,?,?)`, author, n.Through, slots, n.ID)
	}
	if err != nil {
		return Notice{}, err
	}
	if first.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE notice_changes SET first_ns=NULL WHERE author=? AND first_ns IS NOT NULL`, author); err != nil {
			return Notice{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Notice{}, err
	}
	for i, w := range n.Works {
		n.Works[i].Title = s.noticeTitle(ctx, w.ItemID)
	}
	return n, nil
}

func pendingWorks(ctx context.Context, tx *sql.Tx, author model.WriterID) ([]NoticeWork, error) {
	rows, err := tx.QueryContext(ctx, `SELECT item_id,sum(review<>''),max(score_version>0)
 FROM notice_changes WHERE author=? GROUP BY item_id ORDER BY item_id`, author)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var works []NoticeWork
	for rows.Next() {
		var w NoticeWork
		if err := rows.Scan(&w.ItemID, &w.Reviews, &w.ScoreChanged); err != nil {
			return nil, err
		}
		works = append(works, w)
	}
	return works, rows.Err()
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
	var through int64
	err := s.db.QueryRowContext(ctx, `SELECT through_seq FROM notice_receipts WHERE author=? AND id=?`, author, id).Scan(&through)
	if errors.Is(err, sql.ErrNoRows) {
		return fs.ErrNotExist
	}
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM notice_changes WHERE author=? AND seq<=?`, author, through)
	return err
}
