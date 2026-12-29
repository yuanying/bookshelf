package main

import (
	"net/http"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/works"
)

func registerReading(mux *http.ServeMux, idx *catalog.Index, shelf *works.Shelf) {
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
		if id := model.ItemID(r.PathValue("id")); id.IsWork() && shelf != nil {
			serveWorkImage(w, r, shelf, id, 0)
			return
		}
		serveCover(w, r, idx, covers)
	})
}
