// Package model defines the items and reviews shared by the catalog, Web, and MCP.
package model

import (
	"strings"
	"time"
)

type Collection string

const (
	CollectionKindle  Collection = "kindle"
	CollectionNarou   Collection = "narou"
	CollectionYukkuri Collection = "yukkuri"
	CollectionWorks   Collection = "works"
)

// ItemID identifies an item across collections, independently of its file formats.
type ItemID string

// IsWork also recognizes reviews whose item is no longer indexed.
func (id ItemID) IsWork() bool { return strings.HasPrefix(string(id), "works:") }

// WriterID is an authenticated review writer's ID, not a book author's name.
type WriterID string

type Format string

const (
	FormatEPUB Format = "epub"
	FormatMOBI Format = "mobi"
	FormatTXT  Format = "txt"
)

// File is a downloadable original. Path is slash-separated and relative to the books root.
type File struct {
	Format Format `json:"format"`
	Path   string `json:"path"`
}

// Part is a table of contents entry. ID is opaque and scoped to the item.
type Part struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	EPUBHref string `json:"epub_href,omitempty"`
}

// Reader identifies an individual recipient to the owner and author only.
type Reader struct {
	ID           WriterID  `json:"id"`
	Name         string    `json:"name"`
	FirstVersion int       `json:"first_version"`
	Since        time.Time `json:"-"`
}

// Audience is the author's choice of readers in addition to the author.
type Audience string

const (
	OwnerOnly Audience = "owner"
	House     Audience = "house"
	Chosen    Audience = "chosen"
)

// WorkInfo describes the latest handoff. Draft commits never enter the catalog.
type WorkInfo struct {
	Audience Audience `json:"audience,omitempty"`
	Version  int      `json:"version,omitempty"`
	Theme    string   `json:"theme,omitempty"`
	Contest  string   `json:"contest,omitempty"`
	Series   string   `json:"series,omitempty"`
}

type Item struct {
	ID          ItemID     `json:"id"`
	Collection  Collection `json:"collection"`
	Title       string     `json:"title"`
	Authors     []string   `json:"authors"`
	Date        *time.Time `json:"date"`   // Publication or posting time; nil when unknown.
	Rating      *int       `json:"rating"` // Yukkuri good count; nil means unrated.
	Synopsis    string     `json:"synopsis,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Files       []File     `json:"files"`
	Parts       []Part     `json:"parts,omitempty"` // In reading order.
	Publisher   string     `json:"publisher,omitempty"`
	Identifiers []string   `json:"identifiers,omitempty"`
	Cover       string     `json:"cover,omitempty"` // Path within the EPUB.
	Size        string     `json:"size,omitempty"`
	Subtitle    string     `json:"sub,omitempty"`
	WorkInfo
}

// WorkReview keeps the original quote and version even when the body changes.
type WorkReview struct {
	Readers        []Reader  `json:"readers,omitempty"`
	Audience       Audience  `json:"audience"`
	ID             string    `json:"id"`
	ItemID         ItemID    `json:"item_id"`
	Version        int       `json:"version"`
	Quote          string    `json:"quote,omitempty"`
	Position       string    `json:"position,omitempty"`
	Body           string    `json:"body"`
	UpdatedAt      time.Time `json:"updated_at"`
	Reply          *Reply    `json:"reply,omitempty"`
	VersionMissing bool      `json:"version_missing,omitempty"`
}

type Reply struct {
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WorkScore struct {
	Version int `json:"version"`
	Score   int `json:"score"`
}

// Review is unique per item and writer. UpdatedAt records the latest write.
type Review struct {
	ItemID    ItemID    `json:"item_id"`
	WriterID  WriterID  `json:"writer_id"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at"`
}
