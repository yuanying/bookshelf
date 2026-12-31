package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strconv"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

func registerWorkReviews(mux *http.ServeMux, s *reviews.Store) {
	const base = "/api/works/{id}/"
	mux.HandleFunc("GET "+base+"reviews", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if reviews.Writer(ctx) != audience.Owner || audience.Viewer(ctx) != audience.Owner {
			respond(w, nil, fs.ErrNotExist)
			return
		}
		result, err := s.WorkReviews(ctx, model.ItemID(r.PathValue("id")))
		respond(w, result, err)
	})
	mux.HandleFunc("POST "+base+"reviews", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Audience   model.Audience   `json:"audience"`
			Readers    []model.WriterID `json:"readers"`
			AuthorOnly bool             `json:"author_only"`
			Version    int              `json:"version"`
			Body       string           `json:"body"`
			Quote      string           `json:"quote"`
			Position   string           `json:"position"`
		}
		if !decodeWorkInput(w, r, &in) {
			return
		}
		result, err := s.PostWorkReview(r.Context(), model.ItemID(r.PathValue("id")), in.Version, in.Body, in.Quote, in.Position, in.Audience, in.Readers, in.AuthorOnly)
		if err == reviews.ErrAudienceChanged {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			respond(w, nil, err)
			return
		}
		writeJSON(w, http.StatusCreated, result)
	})
	mux.HandleFunc("PUT "+base+"reviews/{review}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Body string `json:"body"`
		}
		if !decodeWorkInput(w, r, &in) {
			return
		}
		workUpdated(w, s.EditWorkReview(r.Context(), model.ItemID(r.PathValue("id")), r.PathValue("review"), in.Body))
	})
	mux.HandleFunc("DELETE "+base+"reviews/{review}", func(w http.ResponseWriter, r *http.Request) {
		workUpdated(w, s.DeleteWorkReview(r.Context(), model.ItemID(r.PathValue("id")), r.PathValue("review")))
	})
	score := func(w http.ResponseWriter, r *http.Request) {
		v, err := strconv.Atoi(r.PathValue("version"))
		if err != nil || v < 1 {
			respond(w, nil, reviews.ErrInvalidBody)
			return
		}
		var in struct {
			Score *int `json:"score"`
		}
		if r.Method == http.MethodPut {
			if !decodeWorkInput(w, r, &in) {
				return
			}
			if in.Score == nil {
				respond(w, nil, reviews.ErrInvalidBody)
				return
			}
		}
		workUpdated(w, s.SetScore(r.Context(), model.ItemID(r.PathValue("id")), v, in.Score))
	}
	mux.HandleFunc("PUT "+base+"scores/{version}", score)
	mux.HandleFunc("DELETE "+base+"scores/{version}", score)
}

func decodeWorkInput(w http.ResponseWriter, r *http.Request, in any) bool {
	const maxEscapedJSON = 3*6*reviews.MaxBodyBytes + 1024
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEscapedJSON))
	dec.DisallowUnknownFields()
	if dec.Decode(in) != nil || dec.Decode(new(any)) != io.EOF {
		respond(w, nil, reviews.ErrInvalidBody)
		return false
	}
	return true
}

func workUpdated(w http.ResponseWriter, err error) {
	if err != nil {
		respond(w, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
