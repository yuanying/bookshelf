package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func workReader(t *testing.T, id model.WriterID) context.Context {
	return audience.WithViewer(reviews.WithWriter(t.Context(), id), id)
}

func TestWorkWritesRequireDeliveredVersionAndBodyQuote(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	ctx := workReader(t, audience.Owner)
	if _, err := s.AddWorkReview(ctx, "works:b", 1, "ok", "", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	s.CheckVersion = func(_ context.Context, _ model.ItemID, v int, q string) bool { return v == 1 && q != "note" }
	for _, input := range []struct {
		v          int
		quote, pos string
	}{{2, "", ""}, {1, "note", "p"}, {1, "line", ""}, {1, "", "p"}} {
		if _, err := s.AddWorkReview(ctx, "works:b", input.v, "ok", input.quote, input.pos); err == nil {
			t.Errorf("accepted %+v", input)
		}
	}
	n := 1
	if err := s.SetScore(ctx, "works:b", 2, &n); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestWorkReviewAPIKeepsIndependentCommentsOnReadVersion(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	h := newHandler(idx, s, protection{web: func(h http.Handler) http.Handler { return h }}, "")
	ctx := workReader(t, audience.Owner)
	request := func(method, path, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, "/api/works/works:b/"+path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	first := request("POST", "reviews", `{"version":1,"quote":"line","position":"cfi","body":"one"}`, 201)
	var r model.WorkReview
	if err := json.Unmarshal([]byte(first), &r); err != nil || r.ID == "" {
		t.Fatal(first)
	}
	request("POST", "reviews", `{"version":1,"body":"two"}`, 201)
	request("PUT", "reviews/"+r.ID, `{"version":2,"body":"move"}`, 400)
	request("PUT", "reviews/"+r.ID, `{"body":"edit"}`, 204)
	got := request("GET", "reviews", "", 200)
	for _, part := range []string{`"body":"edit"`, `"body":"two"`, `"quote":"line"`, `"position":"cfi"`, `"version":1`} {
		if !strings.Contains(got, part) {
			t.Fatal(got)
		}
	}
	if err := s.Reply(workReader(t, "b"), "works:b", r.ID, "answer"); err != nil {
		t.Fatal(err)
	}
	request("DELETE", "reviews/"+r.ID, "", 204)
	if got := request("GET", "reviews", "", 200); strings.Contains(got, "answer") || strings.Contains(got, "edit") || !strings.Contains(got, "two") {
		t.Fatal(got)
	}
}

func TestScoreClearingLeavesNoTrace(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	h := newHandler(idx, s, protection{web: func(h http.Handler) http.Handler { return h }}, "")
	request := func(method, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		path := "/api/works/works:b/reviews"
		if method != "GET" {
			path = "/api/works/works:b/scores/2"
		}
		h.ServeHTTP(w, httptest.NewRequestWithContext(workReader(t, audience.Owner), method, path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		return w.Body.String()
	}
	before := request("GET", "", 200)
	for _, bad := range []string{`{}`, `{"score":null}`, `{"score":-1}`, `{"score":101}`} {
		request("PUT", bad, 400)
	}
	for _, n := range []int{0, 100} {
		request("PUT", fmt.Sprintf(`{"score":%d}`, n), 204)
		got := request("GET", "", 200)
		var feedback reviews.WorkFeedback
		if err := json.Unmarshal([]byte(got), &feedback); err != nil || len(feedback.Scores) != 1 || feedback.Scores[0] != (model.WorkScore{Version: 2, Score: n}) {
			t.Fatal(got)
		}
	}
	request("DELETE", "", 204)
	if got := request("GET", "", 200); got != before {
		t.Fatal(got)
	}
}

func TestMissingVersionRetainsQuoteWithoutMovingIt(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	owner := workReader(t, audience.Owner)
	if _, err := s.AddWorkReview(owner, "works:b", 1, "one", "line", "p"); err != nil {
		t.Fatal(err)
	}
	s.CheckVersion = func(_ context.Context, _ model.ItemID, v int, _ string) bool { return v == 2 }
	got, err := s.WorkReviews(owner, "works:b")
	if err != nil || len(got.Reviews) != 1 {
		t.Fatal(got, err)
	}
	r := got.Reviews[0]
	if !r.VersionMissing || r.Version != 1 || r.Quote != "line" {
		t.Fatal(r)
	}
}

func TestOwnerCanDeleteButNotEditReviewOfMissingVersion(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	owner := workReader(t, audience.Owner)
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	r, err := s.AddWorkReview(owner, "works:b", 2, "comment", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.CheckVersion = func(_ context.Context, _ model.ItemID, v int, _ string) bool { return v == 1 }
	if err := s.EditWorkReview(owner, "works:b", r.ID, "changed"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("edit: %v", err)
	}
	if err := s.DeleteWorkReview(owner, "works:b", r.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	got, err := s.WorkReviews(owner, "works:b")
	if err != nil || len(got.Reviews) != 0 {
		t.Fatal(got, err)
	}
}

func TestAuthorCannotChangeOwnersFeedback(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	r, err := s.AddWorkReview(workReader(t, audience.Owner), "works:b", 1, "one", "", "")
	if err != nil {
		t.Fatal(err)
	}
	author := workReader(t, "b")
	_, add := s.AddWorkReview(author, "works:b", 1, "other", "", "")
	n := 1
	for _, err := range []error{add, s.EditWorkReview(author, "works:b", r.ID, "edit"), s.DeleteWorkReview(author, "works:b", r.ID), s.SetScore(author, "works:b", 1, &n)} {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

func TestSharedWorkToolsSeparateRepliesAndScores(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	idx.Works.Shared = s.Shared
	state := audience.Published
	idx.Works.Lookup = func(_ context.Context, id model.ItemID) (audience.Work, error) {
		switch id {
		case "works:a", "works:later":
			return audience.Work{Author: "a", State: state}, nil
		case "works:b":
			return audience.Work{Author: "b", State: audience.Published}, nil
		}
		return audience.Work{}, fs.ErrNotExist
	}
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	owner := workReader(t, audience.Owner)
	r, err := s.AddWorkReview(owner, "works:a", 1, "comment", "", "")
	if err != nil {
		t.Fatal(err)
	}
	n := 47
	if err := s.SetScore(owner, "works:a", 1, &n); err != nil {
		t.Fatal(err)
	}
	h := newHandler(idx, s, protection{mcp: func(h http.Handler) http.Handler { return h }}, "")
	call := func(resident, tool, args string) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Kutara-Resident", resident)
		req.Header.Set("Kutara-Room", "study")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		return w.Body.String()
	}
	list := func(resident string) string { return call(resident, "list_work_reviews", `{"item_id":"works:a"}`) }
	absent := call("b", "list_work_reviews", `{"item_id":"works:absent"}`)
	if got := list("b"); got != absent {
		t.Fatal(got)
	}
	if err := s.ShareWorks(owner, []model.ItemID{"works:a", "works:b"}); err != nil {
		t.Fatal(err)
	}
	t.Run("sharing is reciprocal and does not expand to later works", func(t *testing.T) {
		if !idx.Works.CanSee(workReader(t, "a"), "works:b", audience.Content) || idx.Works.CanSee(workReader(t, "b"), "works:later", audience.Content) {
			t.Fatal("wrong sharing scope")
		}
	})
	reply := func(resident, body string) string {
		return call(resident, "reply_review", fmt.Sprintf(`{"item_id":"works:a","review_id":%q,"body":%q}`, r.ID, body))
	}
	// The peer sees only the author's latest reply and no scores.
	reply("a", "first")
	reply("a", "edited")
	reply("b", "forged")
	if got := list("b"); !strings.Contains(got, "edited") || strings.Contains(got, "first") || strings.Contains(got, "score") {
		t.Fatal(got)
	}
	state = audience.Withdrawn
	if got := list("b"); got != absent {
		t.Fatal(got)
	}
	if got := list("a"); !strings.Contains(got, "comment") || !strings.Contains(got, `"score":47`) {
		t.Fatal(got)
	}
	reply("a", "")
	if got := list("a"); strings.Contains(got, "edited") || !strings.Contains(got, "comment") {
		t.Fatal(got)
	}
	state = audience.Published
	entries, err := s.ByWriter(workReader(t, "b"), audience.Owner)
	if err != nil || len(entries) != 1 || entries[0].Body != "comment" {
		t.Fatal(entries, err)
	}
}

func TestCommonListsHideWithdrawnReviewEvenWithoutIndexEntry(t *testing.T) {
	idx, s := workStores(t)
	visibleWorks(idx)
	state := audience.Published
	idx.Works.Lookup = func(context.Context, model.ItemID) (audience.Work, error) {
		return audience.Work{Author: "a", State: state}, nil
	}
	s.CheckVersion = func(context.Context, model.ItemID, int, string) bool { return true }
	owner := workReader(t, audience.Owner)
	if _, err := s.AddWorkReview(owner, "works:gone", 1, "comment", "", ""); err != nil {
		t.Fatal(err)
	}
	state = audience.Withdrawn
	for _, get := range []func() ([]reviews.Entry, error){
		func() ([]reviews.Entry, error) { return s.Recent(owner, 50) },
		func() ([]reviews.Entry, error) { return s.ByWriter(owner, audience.Owner) },
		func() ([]reviews.Entry, error) { return s.Missing(owner) },
	} {
		entries, err := get()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Body == "comment" {
				t.Fatal(entries)
			}
		}
	}
	state = audience.Published
	entries, err := s.ByWriter(owner, audience.Owner)
	if err != nil || len(entries) != 1 || entries[0].Body != "comment" {
		t.Fatal(entries, err)
	}
}
