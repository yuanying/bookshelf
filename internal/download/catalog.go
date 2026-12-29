// Package download presents catalog entries without exposing storage paths.
package download

import (
	"context"
	"net/url"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

type Catalog struct {
	Index       *catalog.Index
	IncludeText bool
	Prefix      string // /files for Web, absolute for MCP, empty to omit URLs.
}

type File struct {
	Format model.Format `json:"format"`
	URL    string       `json:"url,omitempty"`
}

type Item struct {
	model.Item
	Files []File `json:"files"`
}

type Hit struct {
	catalog.Hit
	Files []File `json:"files"`
}

type Page struct {
	Items      []Hit  `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

func (c Catalog) files(id model.ItemID, collection model.Collection, originals []model.File) []File {
	if collection == model.CollectionYukkuri || collection == model.CollectionWorks {
		originals = []model.File{{Format: model.FormatEPUB}}
	}
	files := make([]File, 0, len(originals)+1)
	for _, original := range originals {
		files = append(files, File{Format: original.Format})
	}
	if c.IncludeText {
		files = append(files, File{Format: model.FormatTXT})
	}
	if c.Prefix != "" {
		base := c.Prefix + "/items/" + url.PathEscape(string(id)) + "."
		for i := range files {
			files[i].URL = base + string(files[i].Format)
		}
	}
	return files
}

func (c Catalog) GetItem(ctx context.Context, id model.ItemID) (Item, error) {
	item, err := c.Index.GetItem(ctx, id)
	return Item{item, c.files(item.ID, item.Collection, item.Files)}, err
}

func (c Catalog) Search(ctx context.Context, p catalog.SearchParams) (Page, error) {
	page, err := c.Index.Search(ctx, p)
	out := Page{Items: make([]Hit, len(page.Items)), NextCursor: page.NextCursor}
	for i, hit := range page.Items {
		out.Items[i] = Hit{hit, c.files(hit.ID, hit.Collection, hit.Files)}
	}
	return out, err
}
