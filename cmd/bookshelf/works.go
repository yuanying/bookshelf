package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/manuscript"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/works"
)

func openWorks(books, root string, idx *catalog.Index, store *reviews.Store, authors audience.Authors, mapping string) (*works.Shelf, error) {
	names := map[model.WriterID]string{}
	if mapping != "" {
		ids := slices.Collect(maps.Values(authors))
		for pair := range strings.SplitSeq(mapping, ",") {
			id, value, ok := strings.Cut(pair, "=")
			author := model.WriterID(id)
			if !ok || !slices.Contains(ids, author) || names[author] != "" || strings.TrimSpace(value) == "" || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) || strings.ContainsAny(value, "=\ufffe\uffff") {
				return nil, errors.New("work names must be unique configured author ID=display name pairs separated by commas")
			}
			names[author] = strings.TrimSpace(value)
		}
	}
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
	return works.Open(root, idx, store, authors, names), nil
}

func registerWorkCatalog(mux *http.ServeMux, shelf *works.Shelf) {
	mux.HandleFunc("GET /api/works/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		list, err := shelf.Editions(r.Context(), model.ItemID(r.PathValue("id")))
		respond(w, list, err)
	})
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

func readEdition(r *http.Request, shelf *works.Shelf, id model.ItemID, prefix string, cover bool) (manuscript.Result, error) {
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
	if cover {
		return shelf.Cover(r.Context(), id, v)
	}
	return shelf.Read(r.Context(), id, v, prefix)
}

func serveWork(w http.ResponseWriter, r *http.Request, shelf *works.Shelf, id model.ItemID, format model.Format, prefix string) {
	if format != model.FormatEPUB && format != model.FormatTXT {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	result, err := readEdition(r, shelf, id, prefix, false)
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

// Resizing also allocates full-size decoded pixels, even for cached books.
var workCovers = &coverCache{images: make(map[string][]byte), decoders: make(chan struct{}, 2), maxBytes: 4 << 20}

func serveWorkImage(w http.ResponseWriter, r *http.Request, shelf *works.Shelf, id model.ItemID, n int) {
	image, err := workImage(r, shelf, id, n)
	if err != nil {
		respond(w, nil, err)
		return
	}
	serveImage(w, r, image.Data, image.MediaType)
}

func workImage(r *http.Request, shelf *works.Shelf, id model.ItemID, n int) (manuscript.Image, error) {
	select {
	case workCovers.decoders <- struct{}{}:
		defer func() { <-workCovers.decoders }()
	case <-r.Context().Done():
		return manuscript.Image{}, r.Context().Err()
	}
	book, err := readEdition(r, shelf, id, "", n == 0)
	if err != nil || n > len(book.Images) {
		return manuscript.Image{}, fs.ErrNotExist
	}
	image := book.Cover
	if n > 0 {
		image = book.Images[n-1]
		image.Data = shrink(image.Data, 1600, 1600)
	} else if value := r.URL.Query().Get("w"); value != "" {
		width := coverWidths[value]
		if width == 0 {
			return manuscript.Image{}, catalog.ErrInvalidSearch
		}
		key := fmt.Sprintf("%s-%x-%d", id, sha256.Sum256(image.Data), width)
		image.Data, err = workCovers.get(key, func() ([]byte, error) { return shrink(image.Data, width, 0), nil })
	}
	return image, err
}
