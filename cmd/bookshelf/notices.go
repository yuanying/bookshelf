package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/yuanying/bookshelf/internal/reviews"
)

func noticeHandler(store *reviews.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /notices/stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		streamNotices(w, r, store)
	})
	mux.HandleFunc("POST /notices/ack", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !decodeWorkInput(w, r, &in) {
			return
		}
		if in.ID == "" {
			respond(w, nil, reviews.ErrInvalidBody)
			return
		}
		workUpdated(w, store.AckNotice(r.Context(), in.ID))
	})
	return mux
}

func streamNotices(w http.ResponseWriter, r *http.Request, store *reviews.Store) {
	ctx := r.Context()
	control := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var after int64
	var lastWrite time.Time
	for {
		n, err := store.NextNotice(ctx, after)
		if err != nil {
			if lastWrite.IsZero() {
				respond(w, nil, err)
			}
			return
		}
		if n.ID != "" || time.Since(lastWrite) >= 15*time.Second {
			_ = control.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if n.ID != "" {
				data, err := json.Marshal(n)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", n.ID, data); err != nil {
					return
				}
				after = n.Through
			} else if _, err := fmt.Fprint(w, ":\n\n"); err != nil {
				return
			}
			if err := control.Flush(); err != nil {
				return
			}
			_ = control.SetWriteDeadline(time.Time{})
			lastWrite = time.Now()
		}
		if after == 0 {
			after = reviews.WaitingForFirstNotice
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
