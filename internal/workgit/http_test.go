package workgit_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yuanying/bookshelf/internal/workgit"
)

func TestMissingWorksMountIsNotRecreated(t *testing.T) {
	root := filepath.Join(t.TempDir(), "offline")
	h := workgit.New(root, workgit.Limits{}).Handler(func(*http.Request) string { return "alice" })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/git/alice/info/refs?service=git-receive-pack", nil))
	if _, err := os.Stat(root); !os.IsNotExist(err) || w.Code != http.StatusInternalServerError {
		t.Fatalf("missing mount: status=%d stat=%v", w.Code, err)
	}
}

func TestExistingUnreadableRepositoryIsNeverReinitialized(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "alice.git")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	h := workgit.New(root, workgit.Limits{}).Handler(func(*http.Request) string { return "alice" })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/git/alice/info/refs?service=git-receive-pack", nil))
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); !os.IsNotExist(err) || w.Code != http.StatusInternalServerError {
		t.Fatalf("existing repository: status=%d stat=%v", w.Code, err)
	}
}

func TestUnknownSubjectCannotDiscoverRepositories(t *testing.T) {
	root := t.TempDir()
	h := workgit.New(root, workgit.Limits{}).Handler(func(*http.Request) string { return "" })
	for _, name := range []string{"alice", ".git"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/git/"+name+"/info/refs?service=git-upload-pack", nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
}
