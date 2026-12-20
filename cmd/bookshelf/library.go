package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/yuanying/bookshelf/internal/reviews"
)

func registerLibrary(mux *http.ServeMux, store *reviews.Store) {
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		var since int64
		if raw := r.URL.Query().Get("since"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				respond(w, nil, reviews.ErrInvalidChange)
				return
			}
			since = n
		}
		page, err := store.Library(r.Context(), since)
		respond(w, page, err)
	})
	mux.HandleFunc("POST /api/library/changes", func(w http.ResponseWriter, r *http.Request) {
		if expected, err := url.PathUnescape(r.Header.Get("X-Library-Writer")); err != nil || (expected != "" && expected != string(reviews.Writer(r.Context()))) {
			respond(w, nil, reviews.ErrNoWriter)
			return
		}
		var changes []reviews.Change
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
		dec.DisallowUnknownFields()
		if dec.Decode(&changes) != nil || dec.Decode(new(any)) != io.EOF || changes == nil || len(changes) > 256 {
			respond(w, nil, reviews.ErrInvalidChange)
			return
		}
		results, err := store.Apply(r.Context(), changes)
		respond(w, results, err)
	})
}
