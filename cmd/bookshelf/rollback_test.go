//go:build rollback

package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/works"
)

// Building another release requires its tag and takes longer than the unit suite.
func TestWorkRollback(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	run := func(cwd string, args ...string) {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = cwd
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("../..", "git", "archive", "--output="+filepath.Join(old, "source.tar"), "v0.7.0", "go.mod", "go.sum", "internal", "cmd", "web/assets.go")
	run(old, "tar", "-xf", "source.tar")
	run(old, "mkdir", "-p", "web/_ui")
	run("", "cp", "-R", "../../web/_ui/dist", filepath.Join(old, "web/_ui"))
	run("", "cp", "testdata/v070_test.go", filepath.Join(old, "cmd/bookshelf"))
	run(old, "go", "test", "-c", "-o", "legacy", "./cmd/bookshelf")
	run(old, "env", "FIXTURE="+dir, "SEED=1", "./legacy", "-test.run=^TestLegacyShelf$")
	idx, store, err := openStores(t.TempDir(), filepath.Join(t.TempDir(), "index"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	shelf := works.Open(dir, idx, store, audience.Authors{"one": "a", "two": "b"}, nil)
	idx.Works.Readers = map[model.WriterID]string{"a": "A", "b": "B"}
	author, owner := workReader(t, "a"), workReader(t, audience.Owner)
	id := works.ID("a", testFolder)
	feedback, err := store.WorkReviews(workReader(t, "other"), id)
	if err != nil || len(feedback.Reviews) != 1 || feedback.Reviews[0].Body != "old public" || feedback.Reviews[0].Reply == nil || feedback.Reviews[0].Reply.Body != "old reply" {
		t.Fatal(feedback, err)
	}
	all, err := store.WorkReviews(owner, id)
	if err != nil || len(all.Reviews) != 2 || len(all.Scores) != 1 || all.Scores[0].Score != 75 {
		t.Fatal(all, err)
	}
	notice, err := store.NextNotice(author, 0)
	if err != nil || len(notice.Works) != 1 || notice.Works[0].Reviews != 2 || !notice.Works[0].ScoreChanged {
		t.Fatal(notice, err)
	}
	r, err := store.PostWorkReview(owner, id, 1, "new private", "", "", "house", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reply(author, id, r.ID, "private reply"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(shelf.Git.Handler(func(*http.Request) string { return "b" }))
	defer server.Close()
	commit := pushDraft(t, t.TempDir(), server.URL+"/git/b", "X-Test: seed", firstDraft)
	send := func(token string) works.Delivery {
		d, err := shelf.Deliver(workReader(t, "b"), testFolder, commit, "chosen", []model.WriterID{"a"}, token, false)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if send(send("").Confirm).Version.Number != 1 {
		t.Fatal("not delivered")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}
	run(old, "env", "FIXTURE="+dir, "./legacy", "-test.run=^TestLegacyShelf$")
}
