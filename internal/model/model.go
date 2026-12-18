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
	Format Format
	Path   string
}

// Part is a table of contents entry. ID is opaque and scoped to the item.
type Part struct {
	ID    string
	Title string
}

type Item struct {
	ID         ItemID
	Collection Collection
	Title      string
	Authors    []string
	Date       *time.Time // Publication or posting time; nil when unknown.
	Rating     *int       // Yukkuri good count; nil means unrated.
	Synopsis   string
	Tags       []string
	Files      []File
	Parts      []Part // In reading order.
}

// Review is unique per item and writer. UpdatedAt records the latest write.
type Review struct {
	ItemID    ItemID
	WriterID  WriterID
	Body      string
	UpdatedAt time.Time
}
