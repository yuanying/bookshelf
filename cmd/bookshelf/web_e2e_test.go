package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/works"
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

	var shelf *works.Shelf
	var revision string
	if synthetic {
		shelf = works.Open(t.TempDir(), idx, store, audience.Authors{"demo:a": "a", "demo:b": "b"}, map[model.WriterID]string{"a": "筆名甲", "b": "筆名乙"})
		idx.Works.Readers = map[model.WriterID]string{"a": "筆名甲", "b": "筆名乙", "c": "読者丙"}
		// Seed through git, not catalog rows, so old editions and contests also work.
		for _, author := range []string{"a", "b"} {
			server := httptest.NewServer(shelf.Git.Handler(func(*http.Request) string { return author }))
			t.Cleanup(server.Close)
			dir := t.TempDir()
			drafts := []string{firstDraft, firstDraft + "\n\n# 帰路\n　手紙を瓶に戻した。"}
			if author == "b" {
				drafts = []string{strings.Replace(firstDraft, "空の瓶", "波打ち際", 1) + "\n　砂に一行、返事を書いた。"}
			}
			scope := model.House
			if author == "b" {
				scope = model.OwnerOnly
			}
			for _, source := range drafts {
				commit := pushDraft(t, dir, server.URL+"/git/"+author, "X-Demo: seed", source)
				ctx := audience.WithViewer(t.Context(), model.WriterID(author))
				d, err := shelf.Deliver(ctx, testFolder, commit, scope, nil, "", false)
				if err == nil && d.Confirm != "" {
					_, err = shelf.Deliver(ctx, testFolder, commit, scope, nil, d.Confirm, false)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if author == "b" {
				revision = pushDraft(t, dir, server.URL+"/git/b", "X-Demo: seed", strings.Replace(drafts[0], "砂に一行", "貝殻に一行", 1))
			}
			server.Close()
		}
	}
	asOwner := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writer := "yuanying"
			if synthetic && strings.HasPrefix(r.URL.Path, "/api/library") {
				writer = cmp.Or(r.Header.Get("X-Test-Writer"), writer)
			}
			next.ServeHTTP(w, r.WithContext(reviews.WithWriter(audience.WithViewer(r.Context(), model.WriterID(writer)), model.WriterID(writer))))
		})
	}
	addr := cmp.Or(os.Getenv("BOOKSHELF_E2E_LISTEN"), "127.0.0.1:19385")
	mux := http.NewServeMux()
	mux.Handle("/", shelfHandler(idx, store, protection{web: asOwner, files: asOwner}, "", nil, shelf))
	if synthetic {
		mux.HandleFunc("POST /demo/reply/{id}", func(w http.ResponseWriter, r *http.Request) {
			ctx := reviews.WithWriter(audience.WithViewer(r.Context(), "b"), "b")
			_, err := store.Reply(ctx, works.ID("b", testFolder), r.PathValue("id"), "潮が満ちるまでの短い手紙です。")
			workUpdated(w, err)
		})
		mux.HandleFunc("POST /demo/open", func(w http.ResponseWriter, r *http.Request) {
			ctx := audience.WithViewer(r.Context(), "b")
			scope := model.House
			var readers []model.WriterID
			if r.URL.Query().Has("chosen") {
				scope = model.Chosen
				readers = []model.WriterID{"a"}
			}
			d, err := shelf.Deliver(ctx, testFolder, "", scope, readers, "", true)
			if err == nil && d.Confirm != "" {
				_, err = shelf.Deliver(ctx, testFolder, "", scope, readers, d.Confirm, true)
			}
			workUpdated(w, err)
		})
		mux.HandleFunc("POST /demo/publish", func(w http.ResponseWriter, r *http.Request) {
			d, err := shelf.Deliver(audience.WithViewer(r.Context(), "b"), testFolder, revision, model.House, nil, "", false)
			respond(w, d.Version.Number, err)
		})
	}
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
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
