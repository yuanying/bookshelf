package catalog_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

func sampleEPUB(t *testing.T) string {
	t.Helper()
	return epubWithMetadata(t, `<dc:title>架空の旅</dc:title><dc:creator>山の人</dc:creator><dc:creator>空の人</dc:creator>
 <dc:date>2026-02-03</dc:date><dc:description>緑の森</dc:description><dc:subject>冒険譚</dc:subject>
 <dc:identifier>urn:asin:B000000000</dc:identifier><dc:publisher>雲社</dc:publisher>`)
}

func epubWithMetadata(t *testing.T, metadata string) string {
	t.Helper()
	var book bytes.Buffer
	z := zip.NewWriter(&book)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/pkg/content.opf"/></rootfiles></container>`,
		"OPS/pkg/content.opf": `<package xmlns:dc="urn:dc"><metadata>` + metadata + `</metadata>
 <manifest><item id="cover" href="../front.jpg" properties="cover-image"/>
 <item id="a" href="a.xhtml"/><item id="b" href="b.xhtml"/>
 <item id="nav" properties="nav" href="../nav.xhtml"/></manifest>
 <spine><itemref idref="b"/><itemref idref="a"/></spine></package>`,
		"OPS/front.jpg": "cover",
		"OPS/nav.xhtml": `<html xmlns:epub="urn:epub"><nav epub:type="toc"><a href="pkg/a.xhtml">後</a><a href="pkg/b.xhtml#p">先</a></nav></html>`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return book.String()
}

func TestKindleReplacementKeepsASINAndRefreshesMetadata(t *testing.T) {
	root := t.TempDir()
	c := open(t, root)
	for _, title := range []string{"初版", "改訂増補版"} {
		book := epubWithMetadata(t, `<dc:identifier>urn:asin:B01234ABCD</dc:identifier><dc:title>`+title+`</dc:title>`)
		put(t, root, "kindle/book.epub", book)
		if _, err := c.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
		item, err := c.GetItem(t.Context(), "kindle:asin:B01234ABCD")
		if err != nil || item.Title != title {
			t.Fatalf("want %q under the same ASIN, got %q: %v", title, item.Title, err)
		}
	}
}

func TestKindleFindsBareASINAlongsideUUID(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/book.epub", epubWithMetadata(t, `<dc:identifier>urn:uuid:00000000-0000-4000-8000-000000000000</dc:identifier>
 <dc:identifier>B01234ABCD</dc:identifier>`))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetItem(t.Context(), "kindle:asin:B01234ABCD"); err != nil {
		t.Fatal(err)
	}
}

func TestKindleDuplicateASINFallsBackToBothContentHashes(t *testing.T) {
	root := t.TempDir()
	first := sampleEPUB(t)
	put(t, root, "kindle/one.epub", first)
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	second := epubWithMetadata(t, `<dc:identifier>B000000000</dc:identifier>`)
	put(t, root, "kindle/two.epub", second)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("duplicate ASIN: %+v %v", page, err)
	}
	for _, content := range []string{first, second} {
		id := model.ItemID(fmt.Sprintf("kindle:%x", sha256.Sum256([]byte(content))))
		if _, err := c.GetItem(t.Context(), id); err != nil {
			t.Fatalf("missing hash %s: %v", id, err)
		}
	}
}

func TestKindleWithoutASINKeepsContentHash(t *testing.T) {
	root := t.TempDir()
	book := epubWithMetadata(t, `<dc:identifier>123456789X</dc:identifier><dc:identifier>urn:uuid:00000000-0000-4000-8000-000000000000</dc:identifier>`)
	put(t, root, "kindle/book.epub", book)
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	id := model.ItemID(fmt.Sprintf("kindle:%x", sha256.Sum256([]byte(book))))
	if _, err := c.GetItem(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

func TestMovedAndRenamedKindleBookRetainsIDAfterRebuild(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/one.epub", sampleEPUB(t))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("before: %+v %v", page, err)
	}
	id := page.Items[0].ID
	if err := os.Mkdir(filepath.Join(root, "kindle/shelf"), 0700); err != nil {
		t.Fatal(err)
	}
	const moved = "kindle/shelf/renamed.epub"
	if err := os.Rename(filepath.Join(root, "kindle/one.epub"), filepath.Join(root, moved)); err != nil {
		t.Fatal(err)
	}
	for _, idx := range []*catalog.Index{c, open(t, root)} {
		if _, err := idx.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
		item, err := idx.GetItem(t.Context(), id)
		if err != nil || len(item.Files) != 1 || item.Files[0].Path != moved {
			t.Fatalf("moved: %+v %v", item, err)
		}
	}
}

func TestNestedEPUBUsesOPFAndSpineRatherThanFileOrder(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/x/one.epub", sampleEPUB(t))
	put(t, root, "kindle/x/one.mobi", "")
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{Query: "緑の森"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("synopsis search: %+v %v", page, err)
	}
	item, err := c.GetItem(t.Context(), page.Items[0].ID)
	if err != nil || item.Title != "架空の旅" || !slices.Equal(item.Authors, []string{"山の人", "空の人"}) ||
		item.Publisher != "雲社" || item.Date == nil || item.Date.Day() != 3 || !slices.Contains(item.Identifiers, "urn:asin:B000000000") ||
		item.Cover != "OPS/front.jpg" || !slices.Equal(item.Parts, []model.Part{{ID: "OPS/pkg/b.xhtml", Title: "先"}, {ID: "OPS/pkg/a.xhtml", Title: "後"}}) ||
		len(item.Files) != 2 || item.Files[1].Format != model.FormatMOBI {
		t.Fatalf("EPUB detail: %+v %v", item, err)
	}
}

func TestFailedReadKeepsLastCompleteIndex(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/one.epub", epubWithMetadata(t, ""))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	put(t, root, "kindle/two.epub", sampleEPUB(t))
	put(t, root, "kindle/unfinished.epub", "partial")
	if _, err := c.Scan(t.Context()); err == nil {
		t.Fatal("accepted partial book")
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "one" {
		t.Fatalf("partial scan visible %+v %v", page, err)
	}
}
