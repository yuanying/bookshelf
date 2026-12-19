package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/yuanying/bookshelf/internal/catalog"
)

func TestBundle(t *testing.T) {
	row := func(no int, title, author, date string, rating int) string {
		return fmt.Sprintf(`<tr><td><img src="icoBadge"></td><td>anko%d</td><td><a>%s</a></td><td><span>風景</span></td><td></td><td></td><td><a>%s</a></td><td>%d</td><td></td><td></td><td></td><td></td><td></td><td>%s 12:34:56</td></tr>`, no, title, author, rating, date)
	}
	_, h := downloadShelf(t, map[string]string{
		"yukkuri/db/raw/1.html": "<table>" +
			row(1, "空 &amp; 海", "A", "24/03/01", 7) +
			row(2, "雲", "A", "24/03/31", 9) +
			row(3, "雪", "B", "24/03/30", 10) +
			row(4, "雨", "A", "24/02/29", 11) +
			row(5, "霧", "A", "24/03/10", 8) +
			row(6, "星", "A", "24/03/20", 6) + "</table>",
		"yukkuri/db/ss/00/1/index.txt":  base64.StdEncoding.EncodeToString([]byte(`朝<br>水 &amp; 空<script>bad()</script>`)),
		"yukkuri/db/ss/00/1/index.yaml": ":images: [海.png]",
		"yukkuri/db/ss/00/1/海.png":      "image",
		"yukkuri/db/ss/00/2/index.txt":  "YQ==",
	})
	const query = "collection=yukkuri&author=A&date_from=2024-03-01&date_to=2024-03-31&sort=rating"
	t.Run("ranks refer to the filtered result in descending order", func(t *testing.T) {
		book := getBundle(t, h, query+"&rank_from=2&rank_to=3")
		if len(book.Spine) != 3 || book.Spine[1].Title != "霧" || book.Spine[2].Title != "空 & 海" {
			t.Fatalf("reading order and navigation = %+v", book.Spine)
		}
		cover, err := fs.ReadFile(book, book.Spine[0].Path)
		if err != nil || !bytes.Contains(cover, []byte("2〜3位")) {
			t.Fatalf("cover = %s, %v", cover, err)
		}
	})
	t.Run("an unavailable story keeps its place with an explanation", func(t *testing.T) {
		book := getBundle(t, h, "collection=yukkuri&query=霧")
		missing, err := fs.ReadFile(book, book.Spine[1].Path)
		if err != nil || !bytes.Contains(missing, []byte("本文未取得")) {
			t.Fatalf("missing story = %s, %v", missing, err)
		}
	})
	t.Run("top N starts with the highest rating", func(t *testing.T) {
		book := getBundle(t, h, query+"&limit=1")
		if len(book.Spine) != 2 || book.Spine[1].Title != "雲" {
			t.Fatalf("top = %+v", book.Spine)
		}
	})
	t.Run("chapter presents metadata and text without running source HTML", func(t *testing.T) {
		book := getBundle(t, h, "collection=yukkuri&query=海")
		if len(book.Spine) != 2 {
			t.Fatalf("chapters = %+v", book.Spine)
		}
		chapter, err := fs.ReadFile(book, book.Spine[1].Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"作者: A", "2024-03-01 12:34:56", "good: 7", "風景", "朝", "水 &amp; 空"} {
			if !strings.Contains(string(chapter), want) {
				t.Errorf("missing %q in %s", want, chapter)
			}
		}
		if bytes.Contains(chapter, []byte("bad()")) {
			t.Error("script included in chapter")
		}
	})
	t.Run("illustration resolves inside the book", func(t *testing.T) {
		book := getBundle(t, h, "collection=yukkuri&query=海")
		chapter, err := fs.ReadFile(book, book.Spine[1].Path)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Image struct {
				Src string `xml:"src,attr"`
			} `xml:"body>p>img"`
		}
		if err := xml.Unmarshal(chapter, &doc); err != nil {
			t.Fatal(err)
		}
		data, err := fs.ReadFile(book, doc.Image.Src)
		if err != nil || string(data) != "image" {
			t.Fatalf("illustration %q = %q, %v", doc.Image.Src, data, err)
		}
	})
	t.Run("no matching SS returns a JSON error instead of an empty book", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/files/bundle.epub?"+query+"&min_rating=10", nil))
		if w.Code != 404 || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("no matches = %d %s", w.Code, w.Body)
		}
	})
}

func getBundle(t *testing.T, h http.Handler, query string) *catalog.EPUB {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/files/bundle.epub?"+query, nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("download = %d %s", w.Code, w.Body)
	}
	files := fstest.MapFS{"book.epub": {Data: w.Body.Bytes()}}
	f, err := files.Open("book.epub")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	book, err := catalog.ReadEPUB(f)
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func TestBundleRejectsInvalidSelections(t *testing.T) {
	_, h := downloadShelf(t, nil)
	for _, query := range []string{
		"", "collection=tech", "collection=yukkuri&cursor=2", "collection=yukkuri&rank_from=2",
		"collection=yukkuri&rank_from=0&rank_to=1", "collection=yukkuri&rank_from=4&rank_to=3",
		"collection=yukkuri&limit=1&rank_from=1&rank_to=2",
		"collection=yukkuri&limit=501", "collection=yukkuri&rank_from=500&rank_to=1000",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/files/bundle.epub?"+query, nil))
		if w.Code != 400 || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%q = %d %s", query, w.Code, w.Body)
		}
	}
}
