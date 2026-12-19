package catalog_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
)

func put(t *testing.T, root, name, data string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, root string) *catalog.Index {
	t.Helper()
	c, err := catalog.Open(root, filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func TestScanOnlyIndexesBookFormatsInTheirCollections(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"tech/[A] Code.pdf", "tech/sample.zip", "tech/ignored.epub", "comics/ignored.epub", "tech/._junk.pdf", "tech/AozoraEpub3-1/tool.pdf", "refs/book.pdf", "kindle/book.pdf", "comics/vol/one.zip", "comics/__MACOSX/other.zip", "yukkuri/book/book.epub"} {
		put(t, root, file, "")
	}
	c := open(t, root)
	stats, err := c.Scan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Updated != 0 {
		t.Fatalf("indexed %+v", stats)
	}
}

func TestScanKeepsIdentityAfterTouchAndRemovesMissingBooks(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/[A] Code.epub", epubWithMetadata(t, ""))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{Query: "Code"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("search %+v: %v", page, err)
	}
	id := page.Items[0].ID
	stats, err := c.Scan(t.Context())
	if err != nil || stats.Updated != 0 {
		t.Fatalf("unchanged %+v: %v", stats, err)
	}
	changed := time.Unix(123456789, 0)
	if err := os.Chtimes(filepath.Join(root, "kindle/[A] Code.epub"), changed, changed); err != nil {
		t.Fatal(err)
	}
	stats, err = c.Scan(t.Context())
	if err != nil || stats.Updated != 1 {
		t.Fatalf("updated %+v: %v", stats, err)
	}
	item, err := c.GetItem(t.Context(), id)
	if err != nil || item.Title != "Code" || len(item.Authors) != 1 || item.Authors[0] != "A" || item.Files[0].Path != "kindle/[A] Code.epub" {
		t.Fatalf("detail %+v: %v", item, err)
	}
	if err := os.Remove(filepath.Join(root, item.Files[0].Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetItem(t.Context(), id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("removed item: %v", err)
	}
}

func TestDifferentContentAtSamePathDoesNotInheritReviews(t *testing.T) {
	root := t.TempDir()
	put(t, root, "kindle/book.epub", epubWithMetadata(t, "<dc:title>first</dc:title>"))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("before: %+v %v", page, err)
	}
	id := page.Items[0].ID
	put(t, root, "kindle/book.epub", epubWithMetadata(t, "<dc:title>replacement</dc:title>"))
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err = c.Search(t.Context(), catalog.SearchParams{})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID == id {
		t.Fatalf("replacement: %+v %v", page, err)
	}
}

func TestIndexCannotBeCreatedUnderBooksRoot(t *testing.T) {
	root := t.TempDir()
	if c, err := catalog.Open(root, filepath.Join(root, "index.db")); err == nil {
		_ = c.Close()
		t.Fatal("accepted an index inside the library")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("library modified: %v %v", entries, err)
	}
}
