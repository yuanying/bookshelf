package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

// TestWebE2E serves the synthetic shelf to Playwright and to `make demo`.
// BOOKSHELF_E2E_BOOKS serves another shelf read-only instead, with the index
// and the reviews in a temporary directory.
func TestWebE2E(t *testing.T) {
	if os.Getenv("BOOKSHELF_E2E") != "1" {
		t.Skip("started by Playwright or make demo")
	}
	root, dir := os.Getenv("BOOKSHELF_E2E_BOOKS"), t.TempDir()
	synthetic := root == ""
	if synthetic {
		root = t.TempDir()
		writeFixture(t, root)
	}
	idx, store, err := openStores(root, filepath.Join(dir, "index.db"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close(); _ = idx.Close() }()
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if synthetic {
		for _, review := range []struct {
			writer model.WriterID
			id     model.ItemID
			body   string
		}{
			{"mana", "narou:カクヨム:123", "最後の手紙が好き。"},
			{"natsumi", "kindle:asin:B0FIXTURE2", "流氷の場面の静けさがよかった。日誌の筆跡が変わるところで声が出た。"},
			{"mana", "yukkuri:4107", "短いのに潮の匂いがする。"},
		} {
			if _, err := store.Put(reviews.WithWriter(t.Context(), review.writer), review.id, review.body); err != nil {
				t.Fatal(err)
			}
		}
	}

	asOwner := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writer := "yuanying"
			if synthetic && strings.HasPrefix(r.URL.Path, "/api/library") {
				writer = cmp.Or(r.Header.Get("X-Test-Writer"), writer)
			}
			next.ServeHTTP(w, r.WithContext(reviews.WithWriter(r.Context(), model.WriterID(writer))))
		})
	}
	addr := cmp.Or(os.Getenv("BOOKSHELF_E2E_LISTEN"), "127.0.0.1:19385")
	server := &http.Server{Addr: addr, Handler: newHandler(idx, store, protection{web: asOwner, files: asOwner}, ""), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(t.Context(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	fmt.Printf("bookshelf with %s is at http://%s\n", root, addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}
