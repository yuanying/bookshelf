package main

import (
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/download"
	"github.com/yuanying/bookshelf/internal/epub"
	"github.com/yuanying/bookshelf/internal/model"
)

func serveBundle(w http.ResponseWriter, r *http.Request, idx *catalog.Index) {
	p, err := searchParams(r.URL.RawQuery)
	q := r.URL.Query()
	if err != nil || q.Has("cursor") {
		respond(w, nil, catalog.ErrInvalidSearch)
		return
	}
	b := download.Bundle{SearchParams: p}
	if q.Has("rank_from") || q.Has("rank_to") {
		start, err1 := strconv.Atoi(q.Get("rank_from"))
		end, err2 := strconv.Atoi(q.Get("rank_to"))
		if err1 != nil || err2 != nil {
			respond(w, nil, catalog.ErrInvalidSearch)
			return
		}
		b.RankFrom, b.RankTo = &start, &end
	}
	p, first, err := b.Selection()
	if err != nil {
		respond(w, nil, err)
		return
	}
	stories, err := idx.StoriesFrom(r.Context(), p, first)
	if err != nil {
		respond(w, nil, err)
		return
	}
	if len(stories) == 0 {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	title := bundleTitle(p, first, len(stories))
	name := []rune(strings.NewReplacer("/", "／", `\`, "＼").Replace(title))
	attachment(w, model.FormatEPUB, string(name[:min(len(name), 60)])+".epub")
	if r.Method == http.MethodHead {
		return
	}
	if err := epub.Write(r.Context(), w, idx.FS(), title, stories); err != nil {
		if r.Context().Err() == nil {
			log.Printf("bundle: %v", err)
		}
		panic(http.ErrAbortHandler)
	}
}

func bundleTitle(p catalog.SearchParams, first, count int) string {
	var parts []string
	if p.Author != "" {
		parts = append(parts, p.Author)
	}
	if p.Query != "" {
		parts = append(parts, "「"+p.Query+"」")
	}
	if p.DateFrom != "" || p.DateTo != "" {
		parts = append(parts, p.DateFrom+"〜"+p.DateTo)
	}
	if p.MinRating != nil {
		parts = append(parts, fmt.Sprintf("good %d以上", *p.MinRating))
	}
	switch p.Sort {
	case "rating":
		parts = append(parts, "評価上位")
	case "date":
		parts = append(parts, "新着順")
	}
	if p.Limit != 0 {
		parts = append(parts, fmt.Sprintf("%d〜%d位", first, first+count-1))
	}
	return strings.Join(append(parts, "餡小話"), " ")
}
