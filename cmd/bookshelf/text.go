package main

import (
	"net/http"
	"net/url"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/text"
)

func registerText(mux *http.ServeMux, idx *catalog.Index) {
	mux.HandleFunc("GET /api/items/{id}/text", func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, text.ErrInvalidCursor)
			return
		}
		page, err := text.Item(r.Context(), idx, model.ItemID(r.PathValue("id")), q.Get("cursor"))
		respond(w, page, err)
	})
	mux.HandleFunc("GET /api/text", func(w http.ResponseWriter, r *http.Request) {
		p, err := searchParams(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, err)
			return
		}
		page, err := text.Search(r.Context(), idx, p)
		respond(w, page, err)
	})
}
