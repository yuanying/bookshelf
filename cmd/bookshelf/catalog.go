package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/text"
)

func catalogAPI(idx *catalog.Index) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		p, err := searchParams(r.URL.RawQuery)
		if err != nil {
			respond(w, nil, err)
			return
		}
		page, err := idx.Search(r.Context(), p)
		respond(w, page, err)
	})
	mux.HandleFunc("GET /api/items/{id}", func(w http.ResponseWriter, r *http.Request) {
		item, err := idx.GetItem(r.Context(), model.ItemID(r.PathValue("id")))
		respond(w, item, err)
	})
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
	mux.HandleFunc("POST /api/scan", func(w http.ResponseWriter, r *http.Request) {
		stats, err := idx.Scan(r.Context())
		respond(w, stats, err)
	})
	return mux
}

func searchParams(raw string) (catalog.SearchParams, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return catalog.SearchParams{}, catalog.ErrInvalidSearch
	}
	p := catalog.SearchParams{
		Query: q.Get("query"), Collection: model.Collection(q.Get("collection")), Author: q.Get("author"),
		DateFrom: q.Get("date_from"), DateTo: q.Get("date_to"), Sort: q.Get("sort"), Cursor: q.Get("cursor"),
	}
	if q.Has("limit") {
		p.Limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || p.Limit < 1 {
			return p, catalog.ErrInvalidSearch
		}
	}
	if q.Has("min_rating") {
		rating, err := strconv.Atoi(q.Get("min_rating"))
		if err != nil {
			return p, catalog.ErrInvalidSearch
		}
		p.MinRating = &rating
	}
	return p, nil
}

func respond(w http.ResponseWriter, value any, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, value)
	case errors.Is(err, catalog.ErrInvalidSearch):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid search"})
	case errors.Is(err, text.ErrInvalidCursor):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": text.ErrInvalidCursor.Error()})
	case errors.Is(err, catalog.ErrTooManyStories):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": catalog.ErrTooManyStories.Error()})
	case errors.Is(err, text.ErrUnsupported):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": text.ErrUnsupported.Error()})
	case errors.Is(err, catalog.ErrScanning):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "scan in progress"})
	case errors.Is(err, fs.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		log.Printf("catalog: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "catalog error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
