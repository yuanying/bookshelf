package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func TestWebE2E(t *testing.T) {
	if os.Getenv("BOOKSHELF_E2E") != "1" {
		t.Skip("started by Playwright")
	}
	root, dir := t.TempDir(), t.TempDir()
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("narou/.narou/database.yaml", `1:
  title: 月の庭
  author: 椿 透
  sitename: カクヨム
  file_title: 123 月の庭
  general_firstup: 2024-07-18 00:01:00.000000000 +09:00
  tags: [庭園, 短編]
`)
	const novel = "narou/小説データ/カクヨム/123 月の庭/"
	write(novel+"toc.yaml", `story: 満月の夜だけ門が開く庭。見習い庭師の灯は、百年前に届いた手紙の返事を探す。
subtitles:
- {index: '1', subtitle: 白い門}
- {index: '2', subtitle: 夜の温室}
- {index: '3', subtitle: 朝の手紙}
`)
	write(novel+"[椿 透] 月の庭.epub", "epub fixture")
	write(novel+"[椿 透] 月の庭.mobi", "mobi fixture")
	write("tech/[森 洋] 雲の観測ノート.pdf", "clouds")
	write("comics/[小野] ちいさな港.zip", "port")
	rows := "<table>"
	for i, title := range []string{"朝焼けの丘", "潮だまりの地図", "空の時計", "風のたより", "雨やどり", "水辺の家"} {
		rows += fmt.Sprintf(`<tr><td><img src="icoBadge"></td><td>anko%d</td><td><a>%s</a></td>
<td></td><td></td><td></td><td><a>青井</a></td><td>%d</td><td></td><td></td><td></td><td></td>
<td></td><td>24/05/%02d 12:00:00</td></tr>`, i+1, title, 40-i*6, i+1)
		write(fmt.Sprintf("yukkuri/db/ss/00/%d/index.txt", i+1), "YWJj")
	}
	write("yukkuri/db/raw/1.html", rows+"</table>")
	idx, store, err := openStores(root, filepath.Join(dir, "index.db"), filepath.Join(dir, "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close(); _ = idx.Close() }()
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := idx.Search(t.Context(), catalog.SearchParams{Collection: "narou"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("novel: %+v %v", page, err)
	}
	if _, err := store.Put(reviews.WithWriter(t.Context(), "bob"), page.Items[0].ID, "最後の手紙が好き。"); err != nil {
		t.Fatal(err)
	}

	server := &http.Server{Addr: "127.0.0.1:19385", Handler: newHandler(idx, store, protection{web: asAlice}), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(t.Context(), syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}
