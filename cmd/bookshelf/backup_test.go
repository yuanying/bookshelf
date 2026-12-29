package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/backup"
)

func TestBackupFailureWarnsOnShelfWithoutExposingInternalDetails(t *testing.T) {
	idx, _ := downloadShelf(t, nil)
	daily := backup.New(t.TempDir(), t.TempDir(), func(string) error { return errors.New("private path") })
	if err := daily.Run(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("expected failure")
	}
	h := newHandlerWithBackup(idx, nil, protection{web: asAlice}, "", daily)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search?collection=yukkuri", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"backup_error":"一時コピー`) || strings.Contains(w.Body.String(), "private path") {
		t.Fatalf("search: %d %s", w.Code, w.Body.String())
	}
}
