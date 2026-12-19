package main

import (
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/epub"
	"github.com/yuanying/bookshelf/internal/model"
)

func registerReading(mux *http.ServeMux, idx *catalog.Index) {
	mux.HandleFunc("GET /api/items/{id}/neighbors", func(w http.ResponseWriter, r *http.Request) {
		p, err := searchParams(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, err)
			return
		}
		around, err := idx.StoryNeighbors(r.Context(), model.ItemID(r.PathValue("id")), p)
		respond(w, around, err)
	})
	mux.HandleFunc("GET /api/authors", func(w http.ResponseWriter, r *http.Request) {
		authors, err := idx.Authors(r.Context(), model.Collection(r.URL.Query().Get("collection")))
		respond(w, map[string]any{"authors": authors}, err)
	})
	covers := newCoverCache()
	mux.HandleFunc("GET /api/items/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		serveCover(w, r, idx, covers)
	})
	mux.HandleFunc("GET /api/items/{id}/story.epub", func(w http.ResponseWriter, r *http.Request) {
		item, err := idx.GetItem(r.Context(), model.ItemID(r.PathValue("id")))
		if err == nil && item.Collection != model.CollectionYukkuri {
			err = fs.ErrNotExist
		}
		if err != nil {
			respond(w, nil, err)
			return
		}
		story := catalog.Hit{ID: item.ID, Title: item.Title, Authors: item.Authors, Collection: item.Collection, Date: item.Date, Rating: item.Rating, Tags: item.Tags}
		attachment(w, model.FormatEPUB, strings.NewReplacer("/", "／", `\`, "＼").Replace(item.Title)+".epub")
		if err := epub.Write(r.Context(), w, idx.FS(), item.Title, []catalog.Hit{story}); err != nil {
			if r.Context().Err() == nil {
				log.Printf("story: %v", err)
			}
			panic(http.ErrAbortHandler)
		}
	})
}
