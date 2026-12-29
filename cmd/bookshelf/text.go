package main

import (
	"net/http"
	"net/url"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/text"
	"github.com/yuanying/bookshelf/internal/works"
)

func registerText(mux *http.ServeMux, idx *catalog.Index, shelf *works.Shelf) {
	reader := text.Reader{Index: idx, Works: shelf}
	mux.HandleFunc("GET /api/items/{id}/text", func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, text.ErrInvalidCursor)
			return
		}
		page, err := reader.Item(r.Context(), model.ItemID(r.PathValue("id")), q.Get("cursor"))
		respond(w, page, err)
	})
	mux.HandleFunc("GET /api/text", func(w http.ResponseWriter, r *http.Request) {
		p, err := searchParams(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, err)
			return
		}
		page, err := reader.Search(r.Context(), p)
		respond(w, page, err)
	})
}
