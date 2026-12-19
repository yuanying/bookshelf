package main

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

type reviewList struct {
	CurrentWriter model.WriterID  `json:"current_writer_id"`
	Reviews       []reviews.Entry `json:"reviews"`
}

func registerReviews(mux *http.ServeMux, store *reviews.Store) {
	mux.HandleFunc("GET /api/reviews/missing", func(w http.ResponseWriter, r *http.Request) {
		entries, err := store.Missing(r.Context())
		respond(w, reviewList{reviews.Writer(r.Context()), entries}, err)
	})
	mux.HandleFunc("GET /api/reviews", func(w http.ResponseWriter, r *http.Request) {
		const newest = 50
		entries, err := store.Recent(r.Context(), newest)
		respond(w, reviewList{reviews.Writer(r.Context()), entries}, err)
	})
	mux.HandleFunc("GET /api/items/{id}/reviews", func(w http.ResponseWriter, r *http.Request) {
		entries, err := store.ByItem(r.Context(), model.ItemID(r.PathValue("id")))
		respond(w, reviewList{reviews.Writer(r.Context()), entries}, err)
	})
	mux.HandleFunc("GET /api/writers/{writer}/reviews", func(w http.ResponseWriter, r *http.Request) {
		entries, err := store.ByWriter(r.Context(), model.WriterID(r.PathValue("writer")))
		respond(w, reviewList{reviews.Writer(r.Context()), entries}, err)
	})
	mux.HandleFunc("PUT /api/items/{id}/review", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Body string `json:"body"`
		}
		const maxEscapedJSON = 6*reviews.MaxBodyBytes + 1024
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEscapedJSON))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			respond(w, nil, reviews.ErrInvalidBody)
			return
		}
		review, err := store.Put(r.Context(), model.ItemID(r.PathValue("id")), input.Body)
		respond(w, review, err)
	})
	mux.HandleFunc("DELETE /api/items/{id}/review", func(w http.ResponseWriter, r *http.Request) {
		if err := store.Delete(r.Context(), model.ItemID(r.PathValue("id"))); err != nil {
			respond(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
