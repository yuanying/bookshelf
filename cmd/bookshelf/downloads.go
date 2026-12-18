package main

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

func registerDownloads(mux *http.ServeMux, idx *catalog.Index) {
	mux.HandleFunc("GET /api/bundle.epub", func(w http.ResponseWriter, r *http.Request) {
		serveBundle(w, r, idx)
	})
	mux.HandleFunc("GET /api/items/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		item, err := idx.GetItem(r.Context(), model.ItemID(r.PathValue("id")))
		if err != nil {
			respond(w, nil, err)
			return
		}
		format := model.Format(r.URL.Query().Get("format"))
		for _, file := range item.Files {
			if file.Format == format {
				serveOriginal(w, r, idx.FS(), file)
				return
			}
		}
		respond(w, nil, fs.ErrNotExist)
	})
}

var mediaTypes = map[model.Format]string{
	model.FormatEPUB: "application/epub+zip",
	model.FormatMOBI: "application/x-mobipocket-ebook",
	model.FormatPDF:  "application/pdf",
	model.FormatZIP:  "application/zip",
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
