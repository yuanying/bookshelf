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
	// A comment keeps idle connections alive without touching reviews.db.
	const keepAlive = 30 * time.Second
	heartbeat := time.NewTicker(keepAlive)
	defer heartbeat.Stop()
	var after int64
	for {
		n, err := store.NextNotice(ctx, after)
		if err != nil {
			if after == 0 {
				respond(w, nil, err)
			}
			return
		}
		if n.ID != "" || after == 0 {
			if err := writeNotice(w, control, n); err != nil {
				return
			}
			heartbeat.Reset(keepAlive)
			after = n.Through
			if after == 0 {
				after = reviews.WaitingForFirstNotice
			}
		}
		if !waitForNotice(r, w, control, n, heartbeat.C) {
			return
		}
	}
}

func waitForNotice(r *http.Request, w http.ResponseWriter, control *http.ResponseController, n reviews.Notice, heartbeat <-chan time.Time) bool {
	var due <-chan time.Time
	if !n.Due.IsZero() {
		timer := time.NewTimer(time.Until(n.Due))
		defer timer.Stop()
		due = timer.C
	}
	for {
		select {
		case <-r.Context().Done():
			return false
		case <-n.Changed:
			return true
		case <-due:
			return true
		case <-heartbeat:
			if err := writeNotice(w, control, reviews.Notice{}); err != nil {
				return false
			}
		}
	}
}

func writeNotice(w http.ResponseWriter, control *http.ResponseController, n reviews.Notice) error {
	_ = control.SetWriteDeadline(time.Now().Add(10 * time.Second))
	defer func() { _ = control.SetWriteDeadline(time.Time{}) }()
	if n.ID == "" {
		if _, err := fmt.Fprint(w, ":\n\n"); err != nil {
			return err
		}
	} else {
		data, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", n.ID, data); err != nil {
			return err
		}
	}
	return control.Flush()
}
