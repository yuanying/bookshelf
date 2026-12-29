package main

import (
	"bytes"
	"errors"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/manuscript"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/works"
)

func openWorks(books, root string, idx *catalog.Index, store *reviews.Store, authors audience.Authors) (*works.Shelf, error) {
	if root == "" {
		return nil, nil
	}
	resolve := func(dir string) (string, error) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		return filepath.EvalSymlinks(abs)
	}
	books, err := resolve(books)
	if err != nil {
		return nil, err
	}
	root, err = resolve(root)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(books, root); err != nil || filepath.IsLocal(rel) {
		return nil, errors.New("works must be outside the books root")
	}
	if len(authors) == 0 {
		return nil, nil
	}
	for _, author := range authors {
		if strings.HasSuffix(string(author), ".git") {
			return nil, errors.New("work author cannot end with .git")
		}
	}
	return works.Open(root, idx, store, authors), nil
}

func registerContests(mux *http.ServeMux, shelf *works.Shelf) {
	mux.HandleFunc("GET /api/contests", func(w http.ResponseWriter, r *http.Request) {
		groups, err := shelf.Contests(r.Context())
		respond(w, map[string]any{"contests": groups}, err)
	})
	mux.HandleFunc("POST /api/contests", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Contest string         `json:"contest"`
			IDs     []model.ItemID `json:"ids"`
		}
		if !decodeWorkInput(w, r, &input) {
			return
		}
		err := shelf.Share(r.Context(), input.Contest, input.IDs)
		if errors.Is(err, works.ErrChanged) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		workUpdated(w, err)
	})
}

func registerWorkFiles(mux *http.ServeMux, shelf *works.Shelf) {
	mux.HandleFunc("GET /files/items/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		serveWorkImage(w, r, shelf, model.ItemID(r.PathValue("id")), 0)
	})
	mux.HandleFunc("GET /files/previews/{commit}/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		ext := path.Ext(name)
		if ext != ".epub" && ext != ".html" {
			respond(w, nil, fs.ErrNotExist)
			return
		}
		result, err := shelf.Preview(r.Context(), strings.TrimSuffix(name, ext), r.PathValue("commit"))
		if err != nil {
			respond(w, nil, err)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if ext == ".epub" {
			serveEdition(w, r, result, model.FormatEPUB)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; script-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'")
		data := result.HTML
		if issues := works.Issues(result); len(issues) > 0 {
			notice := "<body><pre>" + html.EscapeString(strings.Join(issues, "\n")) + "</pre>"
			data = bytes.Replace(data, []byte("<body>"), []byte(notice), 1)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}

func readEdition(r *http.Request, shelf *works.Shelf, id model.ItemID, prefix string) (manuscript.Result, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return manuscript.Result{}, fs.ErrNotExist
	}
	v := 0
	if q.Has("version") {
		v, err = strconv.Atoi(q.Get("version"))
		if err != nil || v < 1 || len(q["version"]) != 1 {
			return manuscript.Result{}, fs.ErrNotExist
		}
	}
	return shelf.Read(r.Context(), id, v, prefix)
}

func serveWork(w http.ResponseWriter, r *http.Request, shelf *works.Shelf, id model.ItemID, format model.Format, prefix string) {
	if format != model.FormatEPUB && format != model.FormatTXT {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	result, err := readEdition(r, shelf, id, prefix)
	if err != nil {
		respond(w, nil, err)
		return
	}
	serveEdition(w, r, result, format)
}

func serveEdition(w http.ResponseWriter, r *http.Request, result manuscript.Result, format model.Format) {
	name := strings.NewReplacer("/", "／", `\`, "＼").Replace(result.Title) + "." + string(format)
	attachment(w, format, name)
	if format == model.FormatTXT {
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(result.Text))
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(result.EPUB))
}

func serveWorkImage(w http.ResponseWriter, r *http.Request, shelf *works.Shelf, id model.ItemID, n int) {
	book, err := readEdition(r, shelf, id, "")
	if err != nil || n > len(book.Images) {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	image := book.Cover
	if n > 0 {
		image = book.Images[n-1]
		image.Data = shrink(image.Data, 1600, 1600)
	} else if value := r.URL.Query().Get("w"); value != "" {
		width := coverWidths[value]
		if width == 0 {
			respond(w, nil, catalog.ErrInvalidSearch)
			return
		}
		image.Data = shrink(image.Data, width, 0)
	}
	serveImage(w, r, image.Data, image.MediaType)
}
