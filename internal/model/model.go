// Package model defines the items and reviews shared by the catalog, Web, and MCP.
package model

import "time"

type Collection string

const (
	CollectionKindle  Collection = "kindle"
	CollectionTech    Collection = "tech"
	CollectionNarou   Collection = "narou"
	CollectionYukkuri Collection = "yukkuri"
	CollectionComics  Collection = "comics"
)

// ItemID identifies an item across collections, independently of its file formats.
type ItemID string

// WriterID is an authenticated review writer's ID, not a book author's name.
type WriterID string

type Format string

const (
	FormatEPUB Format = "epub"
	FormatMOBI Format = "mobi"
	FormatPDF  Format = "pdf"
	FormatZIP  Format = "zip"
)

// File is a downloadable original. Path is slash-separated and relative to the books root.
type File struct {
	Format Format `json:"format"`
	Path   string `json:"path"`
}

// Part is a table of contents entry. ID is opaque and scoped to the item.
type Part struct {
	ID    string `json:"id"`
	Title string `json:"title"`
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
}

// Review is unique per item and writer. UpdatedAt records the latest write.
type Review struct {
	ItemID    ItemID    `json:"item_id"`
	WriterID  WriterID  `json:"writer_id"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at"`
}
