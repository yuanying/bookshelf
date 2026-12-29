package main

import (
	"testing"
	"time"
)

func TestOversizedCoverDoesNotBlockTheNextCover(t *testing.T) {
	cache := newCoverCache()
	cache.maxBytes = 2
	if _, err := cache.get("large", func() ([]byte, error) { return []byte("big"), nil }); err != nil {
		t.Fatal(err)
	}
	next := make(chan string, 1)
	go func() {
		data, err := cache.get("small", func() ([]byte, error) { return []byte("ok"), nil })
		if err != nil {
			t.Error(err)
		}
		next <- string(data)
	}()
	select {
	case got := <-next:
		if got != "ok" {
			t.Fatalf("next cover: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("next cover blocked after an oversized image")
	}
}
