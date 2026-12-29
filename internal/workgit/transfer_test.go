package workgit_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yuanying/bookshelf/internal/workgit"
)

func pushRequest(author string, body io.Reader) *http.Request {
	r := httptest.NewRequest("POST", "/git/"+author+"/git-receive-pack", body)
	r.Header.Set("Content-Type", "application/x-git-receive-pack-request")
	return r
}

func TestSlowPushDoesNotBlockVersionLookup(t *testing.T) {
	c := setup(t, workgit.Limits{})
	h := c.store.Handler(func(*http.Request) string { return "alice" })
	reader, writer := io.Pipe()
	finished := make(chan struct{})
	go func() { defer close(finished); h.ServeHTTP(httptest.NewRecorder(), pushRequest("alice", reader)) }()
	defer func() { _ = writer.Close(); <-finished }()
	if _, err := io.WriteString(writer, "0"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := c.store.Versions("alice", "story"); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lookup stalled behind push body")
	}
}

func TestPushWaitsBeforeReadingAnotherAuthorsBody(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := workgit.New(root, workgit.Limits{})
		a, b := io.Pipe()
		defer func() { _ = b.Close() }()
		go s.Handler(func(*http.Request) string { return "alice" }).ServeHTTP(httptest.NewRecorder(), pushRequest("alice", a))
		synctest.Wait()
		body, sender := io.Pipe()
		read := make(chan error, 1)
		go func() {
			_, err := io.WriteString(sender, "0000")
			read <- err
			_ = sender.Close()
		}()
		go s.Handler(func(*http.Request) string { return "bob" }).ServeHTTP(httptest.NewRecorder(), pushRequest("bob", body))
		synctest.Wait()
		select {
		case err := <-read:
			t.Fatalf("second body read while first push was still arriving: %v", err)
		default:
		}
		select {
		case err := <-read:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Minute): // virtual time
			t.Fatal("stalled push did not time out")
		}
	})
}

type stalledWriter struct {
	*httptest.ResponseRecorder
	started, resume chan struct{}
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	if w.Body.Len() == 0 {
		close(w.started)
		<-w.resume
	}
	return w.ResponseRecorder.Write(p)
}

func TestSlowFetchDoesNotBlockReadingWork(t *testing.T) {
	c := setup(t, workgit.Limits{})
	id := c.git("rev-parse", "HEAD")
	h := c.store.Handler(func(*http.Request) string { return "alice" })
	want := "want " + id + "\n"
	body := fmt.Sprintf("%04x%s00000009done\n", 4+len(want), want)
	r := httptest.NewRequest("POST", "/git/alice/git-upload-pack", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	w := &stalledWriter{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	finished := make(chan struct{})
	go func() { defer close(finished); h.ServeHTTP(w, r) }()
	select {
	case <-w.started:
	case <-finished:
		t.Fatal("fetch returned no data")
	}
	done := make(chan error, 1)
	go func() { _, err := c.store.Files("alice", "story", id); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Error("reading work stalled behind fetch response")
	}
	close(w.resume)
	<-finished
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "PACK") {
		t.Fatalf("fetch: %d %q", w.Code, w.Body.String())
	}
}
