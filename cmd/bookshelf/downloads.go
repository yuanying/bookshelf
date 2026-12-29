package main

import (
	"bytes"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/epub"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/text"
	"github.com/yuanying/bookshelf/internal/works"
)

func registerDownloads(mux *http.ServeMux, idx *catalog.Index, prefix string, shelf *works.Shelf) {
	if shelf != nil {
		registerWorkFiles(mux, shelf)
	}
	decoders := make(chan struct{}, 2)
	mux.HandleFunc("GET /files/items/{id}/images/{n}", func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || number < 1 {
			respond(w, nil, fs.ErrNotExist)
			return
		}
		select {
		case decoders <- struct{}{}:
			defer func() { <-decoders }()
		case <-r.Context().Done():
			return
		}
		if id := model.ItemID(r.PathValue("id")); id.IsWork() && shelf != nil {
			serveWorkImage(w, r, shelf, id, number)
			return
		}
		data, name, err := text.Image(r.Context(), idx, model.ItemID(r.PathValue("id")), number)
		if err != nil {
			respond(w, nil, err)
			return
		}
		mediaType := coverTypes[strings.ToLower(path.Ext(name))]
		if mediaType == "" {
			respond(w, nil, fs.ErrNotExist)
			return
		}
		data = shrink(data, 1600, 1600)
		serveImage(w, r, data, mediaType)
	})
	mux.HandleFunc("GET /files/bundle.epub", func(w http.ResponseWriter, r *http.Request) {
		serveBundle(w, r, idx)
	})
	mux.HandleFunc("GET /files/items/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		ext := path.Ext(name)
		item, err := idx.GetItem(r.Context(), model.ItemID(strings.TrimSuffix(name, ext)))
		if err != nil {
			respond(w, nil, err)
			return
		}
		format := model.Format(strings.TrimPrefix(ext, "."))
		if item.Collection == model.CollectionWorks && shelf != nil {
			serveWork(w, r, shelf, item.ID, format, prefix)
			return
		}
		if format == model.FormatTXT {
			serveText(w, r, text.Reader{Index: idx, Prefix: prefix}, item)
			return
		}
		if item.Collection == model.CollectionYukkuri && format == model.FormatEPUB {
			serveStory(w, r, idx, item)
			return
		}
		for _, file := range item.Files {
			if file.Format == format {
				serveOriginal(w, r, idx.FS(), file)
				return
			}
		}
		respond(w, nil, fs.ErrNotExist)
	})
}

func serveImage(w http.ResponseWriter, r *http.Request, data []byte, mediaType string) {
	if data == nil {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	if http.DetectContentType(data) == "image/jpeg" {
		mediaType = "image/jpeg"
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

func serveText(w http.ResponseWriter, r *http.Request, reader text.Reader, item model.Item) {
	attachment(w, model.FormatTXT, strings.NewReplacer("/", "／", `\`, "＼").Replace(item.Title)+".txt")
	if r.Method == http.MethodHead {
		return
	}
	started := false
	err := reader.WriteItem(r.Context(), item, func(s string) error {
		if s == "" {
			return nil
		}
		started = true
		_, err := io.WriteString(w, s)
		return err
	})
	if err == nil {
		return
	}
	if !started {
		w.Header().Del("Content-Disposition")
		respond(w, nil, err)
		return
	}
	if r.Context().Err() == nil {
		log.Printf("text: %v", err)
	}
	panic(http.ErrAbortHandler)
}

func serveStory(w http.ResponseWriter, r *http.Request, idx *catalog.Index, item model.Item) {
	story := catalog.Hit{ID: item.ID, Title: item.Title, Authors: item.Authors, Collection: item.Collection, Date: item.Date, Rating: item.Rating, Tags: item.Tags}
	attachment(w, model.FormatEPUB, strings.NewReplacer("/", "／", `\`, "＼").Replace(item.Title)+".epub")
	if r.Method == http.MethodHead {
		return
	}
	if err := epub.Write(r.Context(), w, idx, item.Title, []catalog.Hit{story}); err != nil {
		if r.Context().Err() == nil {
			log.Printf("story: %v", err)
		}
		panic(http.ErrAbortHandler)
	}
}

var mediaTypes = map[model.Format]string{
	model.FormatEPUB: "application/epub+zip",
	model.FormatMOBI: "application/x-mobipocket-ebook",
	model.FormatTXT:  "text/plain; charset=utf-8",
}

func attachment(w http.ResponseWriter, format model.Format, name string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", mediaTypes[format])
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

func serveOriginal(w http.ResponseWriter, r *http.Request, books fs.FS, file model.File) {
	f, err := books.Open(file.Path)
	if err != nil {
		respond(w, nil, err)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		respond(w, nil, err)
		return
	}
	content, ok := f.(io.ReadSeeker)
	if !ok || !info.Mode().IsRegular() {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	name := path.Base(file.Path)
	attachment(w, file.Format, name)
	http.ServeContent(w, r, name, info.ModTime(), content)
}
