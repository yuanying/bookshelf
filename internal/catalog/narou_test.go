package catalog_test

import (
	"slices"
	"testing"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

func TestNarouHasChaptersWithoutConvertedFiles(t *testing.T) {
	root := t.TempDir()
	put(t, root, "narou/.narou/database.yaml", `4:
  title: 月の庭
  author: 山田
  sitename: カクヨム
  file_title: 123 月の庭
  general_firstup: 2021-01-02 00:01:00.000000000 +09:00
  tags: [星の世界]
`)
	dir := "narou/小説データ/カクヨム/123 月の庭/"
	put(t, root, dir+"toc.yaml", `story: 月で花が咲く
subtitles:
- index: '99887766554433221100'
  subtitle: 目覚め
- index: '3'
  subtitle: 朝
`)
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{Query: "星の世界"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("tag search %+v %v", page, err)
	}
	item, err := c.GetItem(t.Context(), page.Items[0].ID)
	if err != nil || item.Synopsis != "月で花が咲く" || len(item.Files) != 0 || item.Date == nil || item.Date.Year() != 2021 ||
		!slices.Equal(item.Parts, []model.Part{{ID: "99887766554433221100", Title: "目覚め"}, {ID: "3", Title: "朝"}}) {
		t.Fatalf("narou work: %+v %v", item, err)
	}
}

func TestNarouRescanFindsChangedTOCAndNewFormatsForTheSameWork(t *testing.T) {
	root := t.TempDir()
	put(t, root, "narou/.narou/database.yaml", "0: {title: Sun, author: Ray, sitename: Site, file_title: n123 Sun}")
	dir := "narou/小説データ/Site/n123 Sun/"
	put(t, root, dir+"toc.yaml", "story: old")
	c := open(t, root)
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), catalog.SearchParams{Query: "old"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("before: %+v %v", page, err)
	}
	id := page.Items[0].ID
	put(t, root, dir+"toc.yaml", "story: updated")
	put(t, root, dir+"[Ray] Sun.epub", "")
	put(t, root, dir+"[Ray] Sun.mobi", "")
	put(t, root, dir+"._[Ray] Sun.epub", "")
	if _, err := c.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	item, err := c.GetItem(t.Context(), id)
	if err != nil || item.Synopsis != "updated" || len(item.Files) != 2 {
		t.Fatalf("after: %+v %v", item, err)
	}
	page, err = c.Search(t.Context(), catalog.SearchParams{Query: "old"})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("stale search: %+v %v", page, err)
	}
}
