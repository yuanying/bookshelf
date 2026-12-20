package catalog_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/testanko"
)

func row(no, good int, date, author string) testanko.Work {
	return testanko.Work{No: no, Good: good, Title: fmt.Sprintf("海の物語 %d", no), Date: date, Author: author, Size: "3KB", Sub: "南の島", Genres: []string{"島めぐり", "風景"}}
}

func TestStoryNeighborsBeyondFirstHundredStayWithinAuthor(t *testing.T) {
	root := t.TempDir()
	var rows []testanko.Work
	for i := 1; i <= 102; i++ {
		rows = append(rows, row(i, i, "2023-01-02 00:00:00", "青"))
	}
	rows = append(rows, row(103, 3, "2023-01-02 00:00:00", "白"))
	put(t, root, testanko.Path, testanko.DB(t, rows...))
	idx := open(t, root)
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := idx.StoryNeighbors(t.Context(), "yukkuri:2", catalog.SearchParams{Author: "青", Sort: "rating"})
	if err != nil || got.Position != 101 || got.Prev == nil || got.Prev.ID != "yukkuri:3" || got.Next == nil || got.Next.ID != "yukkuri:1" {
		t.Fatal(got, err)
	}
}

func TestUntitledStoryCanBeFoundByItsAnkoNumber(t *testing.T) {
	root := t.TempDir()
	untitled := row(42, 1, "2023-01-02 00:00:00", "")
	untitled.Title = ""
	put(t, root, testanko.Path, testanko.DB(t, untitled))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{Query: "anko42"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "anko42" {
		t.Fatalf("untitled: %+v %v", page, err)
	}
}

func TestYukkuriAnonymousZeroRatingAndIndependentSummary(t *testing.T) {
	root := t.TempDir()
	put(t, root, testanko.Path, testanko.DB(t, row(1234, 0, "2023-01-02 23:59:59", "")))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	id := model.ItemID("yukkuri:1234")
	item, err := c.GetItem(t.Context(), id)
	if err != nil || len(item.Authors) != 0 || item.Rating == nil || *item.Rating != 0 || item.Size != "3KB" || item.Subtitle != "南の島" ||
		!slices.Contains(item.Tags, "風景") || item.Synopsis != "" {
		t.Fatalf("anonymous story: %+v %v", item, err)
	}
	summary := "yukkuri/db/ss/01/1234/summary.txt"
	put(t, root, summary, "星空の散歩")
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	item, err = c.GetItem(t.Context(), id)
	if err != nil || item.Synopsis != "星空の散歩" {
		t.Fatalf("new summary: %+v %v", item, err)
	}
	if err := os.Remove(filepath.Join(root, summary)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	item, err = c.GetItem(t.Context(), id)
	if err != nil || item.Synopsis != "" {
		t.Fatalf("removed summary: %+v %v", item, err)
	}
}

func TestSearchCombinesAuthorDateAndRatingAndPaginatesTies(t *testing.T) {
	root := t.TempDir()
	put(t, root, testanko.Path, testanko.DB(t,
		row(1, 6, "2023-01-02 23:59:59", "空"),
		row(2, 6, "2023-01-02 00:00:00", "空"),
		row(3, 5, "2023-01-02 12:00:00", "空"),
		row(4, 8, "2023-01-01 23:59:59", "空"),
		row(5, 9, "2023-01-03 00:00:00", "空"),
		row(6, 9, "2023-01-02 12:00:00", "港"),
		row(7, 7, "2023-01-02 12:00:00", "空")))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	p := catalog.SearchParams{Query: "島めぐり", Collection: model.CollectionYukkuri, Author: "空", MinRating: new(6), DateFrom: "2023-01-02", DateTo: "2023-01-02", Sort: "rating", Limit: 2}
	page, err := c.Search(t.Context(), p)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != "yukkuri:7" || page.Items[1].ID != "yukkuri:1" || page.NextCursor == "" {
		t.Fatalf("first: %+v %v", page, err)
	}
	p.Cursor = page.NextCursor
	page, err = c.Search(t.Context(), p)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "yukkuri:2" || page.NextCursor != "" {
		t.Fatalf("second: %+v %v", page, err)
	}
}

func TestAuthorsOfACollectionAreCountedWithTheirRatingsAndNewestDate(t *testing.T) {
	root := t.TempDir()
	put(t, root, testanko.Path, testanko.DB(t,
		row(1, 5, "2023-01-02 00:00:00", "青井"), row(2, 7, "2023-03-04 00:00:00", "青井"),
		row(3, 1, "2023-02-03 00:00:00", "白石"), row(4, 9, "2023-05-06 00:00:00", "")))
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	authors, err := c.Authors(t.Context(), model.CollectionYukkuri)
	if err != nil || len(authors) != 2 {
		t.Fatalf("authors = %+v, %v", authors, err)
	}
	first := authors[0]
	if first.Name != "青井" || first.Count != 2 || *first.Rating != 12 || first.Latest.Format("2006-01-02") != "2023-03-04" || authors[1].Name != "白石" {
		t.Fatalf("authors = %+v", authors)
	}
}

func TestUnreadableAnkoKeepsPreviousStoriesUntilRecovery(t *testing.T) {
	root := t.TempDir()
	db := testanko.DB(t, row(1, 3, "2023-01-01 00:00:00", "空"))
	put(t, root, testanko.Path, db)
	idx := open(t, root)
	if _, err := idx.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	put(t, root, testanko.Path, "broken")
	stats, err := idx.Scan(t.Context())
	if err != nil || stats.Counts["yukkuri"] != 1 {
		t.Fatalf("rescan: %+v %v", stats, err)
	}
	if _, err := idx.GetItem(t.Context(), "yukkuri:1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stats.YukkuriError, "anko.db") || idx.YukkuriError() != stats.YukkuriError {
		t.Fatalf("missing reason: %+v", stats)
	}
	put(t, root, testanko.Path, testanko.DB(t))
	stats, err = idx.Scan(t.Context())
	if err != nil || stats.Removed != 1 || idx.YukkuriError() != "" {
		t.Fatalf("recovery: %+v %v", stats, err)
	}
}
