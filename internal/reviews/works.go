package reviews

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

const workSchema = `
CREATE TABLE IF NOT EXISTS work_reviews (
 id TEXT PRIMARY KEY NOT NULL,
 item_id TEXT NOT NULL,
 version INTEGER NOT NULL,
 quote TEXT NOT NULL,
 position TEXT NOT NULL,
 body TEXT NOT NULL,
 created_ns INTEGER NOT NULL,
 updated_ns INTEGER NOT NULL,
 reply TEXT,
 replied_ns INTEGER
);
CREATE INDEX IF NOT EXISTS work_by_item ON work_reviews(item_id, updated_ns DESC);
CREATE TABLE IF NOT EXISTS work_scores (
 item_id TEXT NOT NULL,
 version INTEGER NOT NULL,
 score INTEGER NOT NULL CHECK(score BETWEEN 0 AND 100),
 PRIMARY KEY(item_id, version)
);
`

const MaxReplyBytes = 4096

var ErrAudienceChanged = errors.New("公開範囲が変わりました。もう一度確認してください")

type snapshot struct{ audience.Snapshot }

func (s *snapshot) Scan(value any) error {
	if value == nil {
		return nil
	}
	raw, ok := value.(string)
	if !ok || json.Unmarshal([]byte(raw), &s.Snapshot) != nil || s.Created.IsZero() {
		return errors.New("invalid review recipients")
	}
	switch s.Scope {
	case model.Chosen:
		if len(s.IDs) > 0 {
			return nil
		}
	case model.OwnerOnly, model.House:
		if len(s.IDs) == 0 {
			return nil
		}
	}
	return errors.New("invalid review scope")
}

type WorkFeedback struct {
	Readers           []model.Reader     `json:"readers,omitempty"`
	Author            string             `json:"author,omitempty"`
	House             []string           `json:"house,omitempty"`
	FirstHouseVersion int                `json:"first_house_version,omitempty"`
	Reviews           []model.WorkReview `json:"reviews"`
	Scores            []model.WorkScore  `json:"scores,omitempty"`
}

func (s *Store) WorkReviews(ctx context.Context, id model.ItemID) (WorkFeedback, error) {
	if !id.IsWork() || !s.index.Works.CanSee(ctx, id, audience.Content) {
		return WorkFeedback{}, fs.ErrNotExist
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,version,quote,position,body,created_ns,updated_ns,reply,replied_ns,recipients
 FROM work_reviews WHERE item_id=? ORDER BY updated_ns DESC,id`, id)
	if err != nil {
		return WorkFeedback{}, err
	}
	defer func() { _ = rows.Close() }()
	out := WorkFeedback{Reviews: []model.WorkReview{}}
	work, err := s.index.Works.Lookup(ctx, id)
	if err != nil {
		return WorkFeedback{}, fs.ErrNotExist
	}
	if audience.Viewer(ctx) == audience.Owner {
		out.FirstHouseVersion = work.FirstHouseVersion
		out.Readers = s.index.Works.Recipients(ctx, work, nil)
		out.Author = s.index.Works.AuthorName(work.Author)
		for id, name := range s.index.Works.Readers {
			if id != work.Author {
				out.House = append(out.House, name)
			}
		}
		slices.Sort(out.House)
	}
	for rows.Next() {
		r := model.WorkReview{ItemID: id}
		var ns, created int64
		var saved snapshot
		var reply sql.NullString
		var replied sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Version, &r.Quote, &r.Position, &r.Body, &created, &ns, &reply, &replied, &saved); err != nil {
			return WorkFeedback{}, err
		}
		scope, ok := s.index.Works.StoredReview(ctx, id, r.Version, time.Unix(0, created), saved.Snapshot)
		if !ok {
			continue
		}
		r.Audience = scope
		if scope == model.Chosen {
			r.Readers = s.index.Works.Recipients(ctx, work, saved.IDs)
		}
		r.UpdatedAt = time.Unix(0, ns).UTC()
		if reply.Valid {
			r.Reply = &model.Reply{Body: reply.String, UpdatedAt: time.Unix(0, replied.Int64).UTC()}
		}
		out.Reviews = append(out.Reviews, r)
	}
	if err := rows.Err(); err != nil {
		return WorkFeedback{}, err
	}
	// Do not hold the store's single connection across policy or git lookups.
	missing := map[int]bool{}
	for i, r := range out.Reviews {
		if _, ok := missing[r.Version]; !ok {
			missing[r.Version] = !s.delivered(ctx, id, r.Version, "")
		}
		out.Reviews[i].VersionMissing = missing[r.Version]
	}
	if s.index.Works.CanSee(ctx, id, audience.Score) {
		out.Scores, err = s.scores(ctx, id)
	}
	return out, err
}

func (s *Store) scores(ctx context.Context, id model.ItemID) ([]model.WorkScore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version,score FROM work_scores WHERE item_id=? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var scores []model.WorkScore
	for rows.Next() {
		var score model.WorkScore
		if err := rows.Scan(&score.Version, &score.Score); err != nil {
			return nil, err
		}
		scores = append(scores, score)
	}
	return scores, rows.Err()
}

func (s *Store) delivered(ctx context.Context, id model.ItemID, v int, quote string) bool {
	return v > 0 && s.CheckVersion != nil && s.CheckVersion(ctx, id, v, quote)
}

func (s *Store) owner(ctx context.Context, id model.ItemID, target audience.Target) bool {
	return id.IsWork() && Writer(ctx) == audience.Owner && audience.Viewer(ctx) == audience.Owner && s.index.Works.CanSee(ctx, id, target)
}

func validText(text string, max int) bool {
	return len(text) <= max && utf8.ValidString(text) && strings.TrimSpace(text) != ""
}

func (s *Store) AddWorkReview(ctx context.Context, id model.ItemID, v int, body, quote, pos string, expected model.Audience) (model.WorkReview, error) {
	return s.PostWorkReview(ctx, id, v, body, quote, pos, expected, nil, false)
}

func (s *Store) PostWorkReview(ctx context.Context, id model.ItemID, v int, body, quote, pos string, expected model.Audience, ids []model.WriterID, authorOnly bool) (model.WorkReview, error) {
	if !s.owner(ctx, id, audience.Content) {
		return model.WorkReview{}, fs.ErrNotExist
	}
	if !validText(body, MaxBodyBytes) || ((quote != "" || pos != "") && (!validText(quote, MaxBodyBytes) || !validText(pos, MaxBodyBytes))) {
		return model.WorkReview{}, ErrInvalidBody
	}
	if !s.delivered(ctx, id, v, quote) {
		return model.WorkReview{}, fs.ErrNotExist
	}
	if expected != model.House && expected != model.OwnerOnly && expected != model.Chosen {
		return model.WorkReview{}, ErrInvalidBody
	}
	// Rendering a quote may trigger a rescan. Only lock after that check.
	if s.LockPublication != nil {
		work, err := s.index.Works.Lookup(ctx, id)
		if err != nil {
			return model.WorkReview{}, fs.ErrNotExist
		}
		unlock := s.LockPublication(work.Author)
		defer unlock()
	}
	work, err := s.index.Works.Lookup(ctx, id)
	if err != nil || work.State != audience.Published {
		return model.WorkReview{}, fs.ErrNotExist
	}
	now := time.Now().UTC()
	saved, ok := work.NewReview(v, expected, ids, authorOnly, now)
	if !ok {
		return model.WorkReview{}, ErrAudienceChanged
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return model.WorkReview{}, err
	}
	// v0.7 determines visibility solely by created_ns > opened_at. Epoch
	// keeps restricted feedback private there; real time lives in the snapshot.
	var legacy int64
	if saved.Scope == model.House {
		legacy = now.UnixNano()
	}
	r := model.WorkReview{ID: rand.Text(), ItemID: id, Version: v, Audience: saved.Scope, Body: body, Quote: quote, Position: pos, UpdatedAt: now}
	if saved.Scope == model.Chosen {
		r.Readers = s.index.Works.Recipients(ctx, work, saved.IDs)
	}
	err = s.changeWork(ctx, id, r.ID, 0, "INSERT INTO work_reviews(id,item_id,version,quote,position,body,created_ns,updated_ns,recipients) VALUES(?,?,?,?,?,?,?,?,?)", r.ID, id, v, quote, pos, body, legacy, now.UnixNano(), string(raw))
	return r, err
}

func (s *Store) checkReview(ctx context.Context, id model.ItemID, rid string) (model.Audience, error) {
	var v int
	var created int64
	var saved snapshot
	err := s.db.QueryRowContext(ctx, `SELECT version,created_ns,recipients FROM work_reviews WHERE item_id=? AND id=?`, id, rid).Scan(&v, &created, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fs.ErrNotExist
	}
	if err != nil {
		return "", err
	}
	scope, ok := s.index.Works.StoredReview(ctx, id, v, time.Unix(0, created), saved.Snapshot)
	if !ok || !s.delivered(ctx, id, v, "") {
		return "", fs.ErrNotExist
	}
	return scope, nil
}

func (s *Store) EditWorkReview(ctx context.Context, id model.ItemID, rid, body string) error {
	if !s.owner(ctx, id, audience.Content) {
		return fs.ErrNotExist
	}
	if !validText(body, MaxBodyBytes) {
		return ErrInvalidBody
	}
	if _, err := s.checkReview(ctx, id, rid); err != nil {
		return err
	}
	return s.changeWork(ctx, id, rid, 0, `UPDATE work_reviews SET body=?,updated_ns=? WHERE item_id=? AND id=?`, body, time.Now().UnixNano(), id, rid)
}

func (s *Store) DeleteWorkReview(ctx context.Context, id model.ItemID, rid string) error {
	if !s.owner(ctx, id, audience.Content) {
		return fs.ErrNotExist
	}
	// A git restore can leave the review without its version. The owner
	// can still remove it while the work itself is visible.
	err := requireReview(s.db.ExecContext(ctx, `DELETE FROM work_reviews WHERE item_id=? AND id=?`, id, rid))
	if err == nil {
		s.signalNotices()
	}
	return err
}

// Reply replaces the author's single reply. An empty string removes it.
func (s *Store) Reply(ctx context.Context, id model.ItemID, rid, body string) (model.Audience, error) {
	if !id.IsWork() || !s.index.Works.CanSee(ctx, id, audience.Content) {
		return "", fs.ErrNotExist
	}
	w, err := s.index.Works.Lookup(ctx, id)
	if err != nil || Writer(ctx) != w.Author || audience.Viewer(ctx) != w.Author {
		return "", fs.ErrNotExist
	}
	scope, err := s.checkReview(ctx, id, rid)
	if err != nil {
		return "", err
	}
	var reply, ns any
	if body != "" {
		if !validText(body, MaxReplyBytes) {
			return "", ErrInvalidBody
		}
		reply, ns = body, time.Now().UnixNano()
	}
	return scope, requireReview(s.db.ExecContext(ctx, `UPDATE work_reviews SET reply=?,replied_ns=? WHERE item_id=? AND id=?`, reply, ns, id, rid))
}

func requireReview(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return fs.ErrNotExist
	}
	return err
}

func (s *Store) SetScore(ctx context.Context, id model.ItemID, v int, score *int) error {
	if !s.owner(ctx, id, audience.Score) || !s.delivered(ctx, id, v, "") {
		return fs.ErrNotExist
	}
	if score == nil {
		return s.noticeDeleted(s.db.ExecContext(ctx, `DELETE FROM work_scores WHERE item_id=? AND version=?`, id, v))
	}
	if *score < 0 || *score > 100 {
		return ErrInvalidBody
	}
	return s.changeWork(ctx, id, "", v, `INSERT INTO work_scores(item_id,version,score) VALUES(?,?,?)
 ON CONFLICT(item_id,version) DO UPDATE SET score=excluded.score WHERE score<>excluded.score`, id, v, *score)
}

func (s *Store) changeWork(ctx context.Context, id model.ItemID, review string, scoreVersion int, query string, args ...any) error {
	work, err := s.index.Works.Lookup(ctx, id)
	if err != nil || work.State != audience.Published {
		return fs.ErrNotExist
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err := s.RecordChange(ctx, tx, work.Author, id, review, scoreVersion); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if n > 0 {
		s.signalNotices()
	}
	return nil
}
