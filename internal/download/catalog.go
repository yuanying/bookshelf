// Package download presents catalog entries without exposing storage paths.
package download

import (
	"context"
	"net/url"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

type Catalog struct {
	Index  *catalog.Index
	Prefix string // /files for Web, absolute for MCP, empty to omit URLs.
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
	if collection == model.CollectionYukkuri {
		originals = []model.File{{Format: model.FormatEPUB}}
	}
	files := make([]File, len(originals))
	for i, original := range originals {
		files[i].Format = original.Format
		if c.Prefix != "" {
			files[i].URL = c.Prefix + "/items/" + url.PathEscape(string(id)) + "." + string(original.Format)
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
