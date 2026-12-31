package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func noticeStore(t *testing.T, dir string) (*catalog.Index, *reviews.Store) {
	t.Helper()
	idx, s, err := openStores(t.TempDir(), filepath.Join(dir, "index"), filepath.Join(dir, "reviews"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close(); _ = s.Close() })
	idx.Works = audience.Policy{Authors: audience.Authors{"sa-a": "a", "sa-b": "b"}, Lookup: func(_ context.Context, id model.ItemID) (audience.Work, error) {
		return audience.Work{Author: model.WriterID(strings.Split(string(id), ":")[1]), State: audience.Published}, nil
	}}
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	return idx, s
}

func TestMissingWorkDoesNotBlockOtherNoticesOrGetAcknowledged(t *testing.T) {
	idx, s := noticeStore(t, t.TempDir())
	owner, a := workReader(t, audience.Owner), workReader(t, "a")
	for _, id := range []model.ItemID{"works:a:missing", "works:a:available"} {
		if _, err := s.AddWorkReview(owner, id, 1, "test", "", "", "owner"); err != nil {
			t.Fatal(err)
		}
	}
	lookup := idx.Works.Lookup
	failure := fs.ErrPermission
	idx.Works.Lookup = func(ctx context.Context, id model.ItemID) (audience.Work, error) {
		if id == "works:a:missing" {
			return audience.Work{}, failure
		}
		return lookup(ctx, id)
	}
	if n, _ := s.NextNotice(a, 0); n.ID != "" {
		t.Fatalf("partial delivery during outage: %+v", n)
	}
	failure = fs.ErrNotExist
	n, err := s.NextNotice(a, 0)
	if err != nil || len(n.Works) != 1 || n.Works[0].Title != "available" {
		t.Fatal(n, err)
	}
	if err := s.AckNotice(a, n.ID); err != nil {
		t.Fatal(err)
	}
	idx.Works.Lookup = lookup
	restored, err := s.NextNotice(a, 0)
	if err != nil || len(restored.Works) != 1 || restored.Works[0].Title != "missing" {
		t.Fatal(restored, err)
	}
}

func TestChangeBetweenCheckingAndWaitingWakesBothReaders(t *testing.T) {
	_, s := noticeStore(t, t.TempDir())
	a := workReader(t, "a")
	first, err := s.NextNotice(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.NextNotice(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkReview(workReader(t, audience.Owner), "works:a:one", 1, "test", "", "", "owner"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []reviews.Notice{first, second} {
		select {
		case <-n.Changed:
		default:
			t.Fatal("lost change before wait")
		}
	}
}

func TestNoticeReplayAndLateAckPreserveNewEdits(t *testing.T) {
	dir := t.TempDir()
	idx, s := noticeStore(t, dir)
	owner, a := workReader(t, audience.Owner), workReader(t, "a")
	const id = "works:a:one"
	r, err := s.AddWorkReview(owner, id, 1, "first", "", "", "owner")
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.NextNotice(a, 0)
	if err != nil || first.ID == "" {
		t.Fatal(first, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	_ = idx.Close()
	_, s = noticeStore(t, dir)
	replay, err := s.NextNotice(a, 0)
	if err != nil || replay.ID != first.ID {
		t.Fatal(replay, err)
	}
	if err := s.EditWorkReview(owner, id, r.ID, "second"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.AckNotice(a, first.ID); err != nil {
			t.Fatal(err)
		}
	}
	edit, err := s.NextNotice(a, 0)
	if err != nil || edit.ID == "" || edit.ID == first.ID || edit.Works[0].Reviews != 1 {
		t.Fatal(edit, err)
	}
	if err := s.AckNotice(a, edit.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reply(a, id, r.ID, "reply"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.NextNotice(a, 0); err != nil || got.ID != "" {
		t.Fatal(got, err)
	}
}

func TestConcurrentReadersShareReceiptButNotLaterScoreChange(t *testing.T) {
	_, s := noticeStore(t, t.TempDir())
	owner, a := workReader(t, audience.Owner), workReader(t, "a")
	const id = "works:a:one"
	score := 0
	if err := s.SetScore(owner, id, 1, &score); err != nil {
		t.Fatal(err)
	}
	ids := make(chan string, 2)
	for range 2 {
		go func() {
			n, err := s.NextNotice(a, 0)
			if err != nil {
				t.Error(err)
			}
			ids <- n.ID
		}()
	}
	first, second := <-ids, <-ids
	if first == "" || first != second {
		t.Fatal(first, second)
	}
	score = 50
	if err := s.SetScore(owner, id, 1, &score); err != nil {
		t.Fatal(err)
	}
	if err := s.AckNotice(a, first); err != nil {
		t.Fatal(err)
	}
	n, err := s.NextNotice(a, 0)
	if err != nil || n.ID == first || len(n.Works) != 1 || !n.Works[0].ScoreChanged || n.Works[0].Reviews != 0 {
		t.Fatal(n, err)
	}
}

func TestDeletedFeedbackDoesNotGenerateNotice(t *testing.T) {
	_, s := noticeStore(t, t.TempDir())
	owner := workReader(t, audience.Owner)
	const id = "works:a:one"
	r, err := s.AddWorkReview(owner, id, 1, "first", "", "", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorkReview(owner, id, r.ID); err != nil {
		t.Fatal(err)
	}
	score := 42
	for _, n := range []*int{&score, nil} {
		if err := s.SetScore(owner, id, 1, n); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.NextNotice(workReader(t, "a"), 0); err != nil || got.ID != "" {
		t.Fatal(got, err)
	}
}

func TestNoticeStreamAndAckAreAuthorOnly(t *testing.T) {
	idx, s := noticeStore(t, t.TempDir())
	owner := workReader(t, audience.Owner)
	for _, id := range []model.ItemID{"works:a:one", "works:a:two", "works:b:hidden"} {
		r, err := s.AddWorkReview(owner, id, 1, "private", "quote", "location", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.EditWorkReview(owner, id, r.ID, "edit"); err != nil {
			t.Fatal(err)
		}
	}
	score := 72
	if err := s.SetScore(owner, "works:a:one", 1, &score); err != nil {
		t.Fatal(err)
	}
	visibleWorks(idx) // a's work is now withdrawn.
	key, tr := testGated(t)
	const sa = "system:serviceaccount:test:"
	p, err := gatedProtection("github:yuanying=yuanying", sa+"relay", sa+"a=a,"+sa+"b=b", tr, "")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(idx, s, p, "")
	request := func(sub, body string) *httptest.ResponseRecorder {
		method, path := "POST", "/notices/ack"
		if body == "" {
			method, path = "GET", "/notices/stream"
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		now := time.Now().Unix()
		r.Header.Set("Gated-Assertion", sign(key, assertionHeader, fmt.Sprintf(`{"iss":"https://auth.fraction.jp","sub":%q,"aud":"books.fraction.jp","iat":%d,"exp":%d}`, sub, now, now+60)))
		w := httptest.NewRecorder()
		h.ServeHTTP(cancelOnFlush{w, cancel}, r)
		return w
	}
	for _, sub := range []string{"github:yuanying", sa + "relay", sa + "other"} {
		if w := request(sub, ""); w.Code != 401 {
			t.Fatal(sub, w.Code)
		}
	}
	w := request(sa+"a", "")
	var data struct {
		ID   string
		Time time.Time
	}
	_, payload, _ := strings.Cut(w.Body.String(), "data: ")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" || json.Unmarshal([]byte(payload), &data) != nil || data.ID == "" || data.Time.IsZero() {
		t.Fatal(w.Body)
	}
	want := fmt.Sprintf("id: %s\ndata: {\"id\":%q,\"time\":%q,\"works\":[", data.ID, data.ID, data.Time.Format(time.RFC3339Nano)) + `{"item_id":"works:a:one","title":"one","reviews":1,"score_changed":true},{"item_id":"works:a:two","title":"two","reviews":1,"score_changed":false}]}` + "\n\n"
	if w.Body.String() != want {
		t.Fatal(w.Body)
	}
	ack := fmt.Sprintf(`{"id":%q}`, data.ID)
	for _, c := range []struct {
		sub, body string
		code      int
	}{{sa + "other", ack, 401}, {sa + "b", ack, 404}, {sa + "a", "{}", 400}, {sa + "a", ack, 204}} {
		if w := request(c.sub, c.body); w.Code != c.code {
			t.Error(c, w.Code)
		}
	}
}

type cancelOnFlush struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w cancelOnFlush) Flush() { w.ResponseRecorder.Flush(); w.cancel() }

type timedStream struct {
	*httptest.ResponseRecorder
	start  time.Time
	events []time.Duration
}

func (w *timedStream) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "id: ") {
		w.events = append(w.events, time.Since(w.start))
	}
	return w.ResponseRecorder.Write(p)
}

func TestStreamBatchesUntilQuietButBoundsContinuousEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, s := noticeStore(t, t.TempDir())
		owner := workReader(t, audience.Owner)
		ctx, cancel := context.WithCancel(workReader(t, "a"))
		defer cancel()
		w := &timedStream{ResponseRecorder: httptest.NewRecorder(), start: time.Now()}
		go streamNotices(w, httptest.NewRequestWithContext(ctx, "GET", "/notices/stream", nil), s)
		synctest.Wait()
		const id = "works:a:one"
		r, err := s.AddWorkReview(owner, id, 1, "first", "", "", "owner")
		if err != nil {
			t.Fatal(err)
		}
		for i := range 10 {
			time.Sleep(30 * time.Second)
			// Let the five-minute tick finish before starting the next burst.
			synctest.Wait()
			if err := s.EditWorkReview(owner, id, r.ID, fmt.Sprint(i)); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(95 * time.Second)
		cancel()
		synctest.Wait()
		if len(w.events) != 2 || w.events[0] != 5*time.Minute || w.events[1] != 6*time.Minute || strings.Count(w.Body.String(), ":\n\n") < 2 {
			t.Fatalf("events at %v: %s", w.events, w.Body)
		}
	})
}
