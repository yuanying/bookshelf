package main

import (
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/epub"
	"github.com/yuanying/bookshelf/internal/model"
)

func registerDownloads(mux *http.ServeMux, idx *catalog.Index) {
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

func serveStory(w http.ResponseWriter, r *http.Request, idx *catalog.Index, item model.Item) {
	story := catalog.Hit{ID: item.ID, Title: item.Title, Authors: item.Authors, Collection: item.Collection, Date: item.Date, Rating: item.Rating, Tags: item.Tags}
	attachment(w, model.FormatEPUB, strings.NewReplacer("/", "／", `\`, "＼").Replace(item.Title)+".epub")
	if r.Method == http.MethodHead {
		return
	}
	if err := epub.Write(r.Context(), w, idx.FS(), item.Title, []catalog.Hit{story}); err != nil {
		if r.Context().Err() == nil {
			log.Printf("story: %v", err)
		}
		panic(http.ErrAbortHandler)
	}
}

var mediaTypes = map[model.Format]string{
	model.FormatEPUB: "application/epub+zip",
	model.FormatMOBI: "application/x-mobipocket-ebook",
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
