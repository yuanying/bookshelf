package works

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/yuanying/bookshelf/internal/manuscript"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/workgit"
)

// Commits span several folders. The same commit may also be handed off again
// with a different date, version and illustration links. Never cache access.
type editionKey struct {
	id             model.ItemID
	commit, images string
	number         int
	date           time.Time
	coverOnly      bool
}

type edition struct {
	key  editionKey
	book manuscript.Result
	size int
}

// A small FIFO, bounded by both retained bytes and number of editions.
type editions struct {
	mu    sync.Mutex
	queue []edition
	bytes int
}

func (c *editions) get(key editionKey) (manuscript.Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.queue {
		if e.key == key {
			return e.book, true
		}
	}
	return manuscript.Result{}, false
}

func (c *editions) put(key editionKey, book manuscript.Result) {
	const budget = 48 << 20
	size := book.RetainedBytes() + len(key.id) + len(key.commit) + len(key.images)
	if size > budget {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.bytes+size > budget || len(c.queue) >= 64 {
		c.bytes -= c.queue[0].size
		c.queue[0] = edition{}
		c.queue = c.queue[1:]
	}
	c.queue = append(c.queue, edition{key, book, size})
	c.bytes += size
}

// Bound both file snapshots and conversion, including drafts and validation.
func (s *Shelf) acquire(ctx context.Context) error {
	select {
	case s.converting <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Shelf) release() { <-s.converting }

type renderMode int

const (
	fullBook renderMode = iota
	coverOnly
	scanMetadata
)

func (s *Shelf) render(ctx context.Context, author model.WriterID, folder string, v workgit.Version, images string, mode renderMode) (manuscript.Result, error) {
	key := editionKey{ID(author, folder), v.Commit, images, v.Number, v.PublishedAt, mode != fullBook}
	if mode != scanMetadata {
		if book, ok := s.cache.get(key); ok {
			return book, nil
		}
	}
	if err := s.acquire(ctx); err != nil {
		return manuscript.Result{}, err
	}
	defer s.release()
	// Another request may have completed the conversion while we waited.
	// Scans must still verify that the original files are readable.
	book, hit := s.cache.get(key)
	if hit && mode != scanMetadata {
		return book, nil
	}
	files, err := s.Git.Files(string(author), folder, v.Commit)
	if err != nil {
		return manuscript.Result{}, err
	}
	if hit {
		return book, nil
	}
	book, err = manuscript.Render(files, manuscript.Info{Author: s.name(author), Published: v.PublishedAt, ImageURL: images, ImageVersion: v.Number})
	if err != nil {
		return manuscript.Result{}, err
	}
	if !book.Publishable() {
		return manuscript.Result{}, errors.New("invalid published manuscript")
	}
	// Only the separate, author-only preview endpoint needs inline base64 HTML.
	book.HTML = nil
	book.Issues = nil
	// Do not retain a whole EPUB and its illustrations just to show the shelf.
	if key.coverOnly {
		book = manuscript.Result{Fields: book.Fields, Cover: book.Cover, CoverName: book.CoverName}
	}
	s.cache.put(key, book)
	return book, nil
}
