package main

import (
	"bytes"
	"image"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/text"
)

func TestEPUBIllustrationsFollowTextAcrossChapters(t *testing.T) {
	book := fixtureBook{title: "旅", coverPhoto: true, chapters: []fixtureChapter{
		{"朝", `前<img src="https://example.org/x"/><svg><g><image xlink:href="../image/cover.jpg"/></g></svg>後`},
		{"夜", `海`},
	}}
	idx, h := downloadShelf(t, map[string]string{"kindle/book.epub": string(fixtureEPUB(t, book))})
	page, err := idx.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	id := page.Items[0].ID
	body, err := (text.Reader{Index: idx}).Item(t.Context(), id, "")
	if err != nil || !strings.Contains(body.Text, "前\n［挿絵 1］\n後\n# 夜\n海\n［挿絵 2］\n") {
		t.Fatal(body, err)
	}
	base := "/files/items/" + string(id) + "/images/"
	t.Run("large portrait is reduced", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", base+"1", nil))
		cfg, _, err := image.DecodeConfig(w.Body)
		if w.Code != 200 || err != nil || cfg.Height != 1600 || cfg.Width != 1066 {
			t.Fatal(w.Code, cfg, err)
		}
	})
	t.Run("second image is the lighthouse", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", base+"2", nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || w.Body.String() != fixtureIllustration {
			t.Fatal(w.Code, w.Header())
		}
	})
	for _, invalid := range []string{"0", "3", "item%2Fimage%2Fcover.jpg"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", base+invalid, nil))
		if w.Code != 404 {
			t.Errorf("%s: %d", invalid, w.Code)
		}
	}
}

func TestNarouIllustrationUsesLocalMiteminFile(t *testing.T) {
	const dir = "narou/小説データ/S/42 Book/"
	data := fixturePNG(t)
	_, h := downloadShelf(t, map[string]string{
		"narou/.narou/database.yaml": "1: {sitename: S, file_title: 42 Book}",
		dir + "toc.yaml":             `subtitles: [{index: 1, subtitle: 朝}]`,
		dir + "本文/1 朝.yaml":          `element: {body: '<img src="//123.mitemin.net/userpageimage/viewimagebig/icode/i12/"/>'}`,
		dir + "挿絵/i12.png":           string(data),
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/files/items/narou:S:42/images/1", nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatal(w.Code)
	}
}
