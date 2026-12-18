package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/web"
)

var version = "dev"

func main() {
	listen := flag.String("listen", cmp.Or(os.Getenv("BOOKSHELF_LISTEN"), "127.0.0.1:8080"), "Web listen address")
	books := flag.String("books", cmp.Or(os.Getenv("BOOKSHELF_BOOKS"), "/books"), "read-only books root")
	index := flag.String("index", cmp.Or(os.Getenv("BOOKSHELF_INDEX"), "bookshelf-index.db"), "SQLite index file outside the books root")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println(version)
		return
	}

	idx, err := catalog.Open(*books, *index)
	if err != nil {
		log.Fatal(err)
	}
	if err := scanBooks(idx); err != nil {
		log.Fatal(err)
	}
	go func() {
		for range time.Tick(time.Hour) {
			if err := scanBooks(idx); err != nil {
				log.Printf("scan: %v", err)
			}
		}
	}()

	server := &http.Server{
		Addr:              *listen,
		Handler:           newHandler(idx, nil),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("bookshelf %s listening on %s", version, *listen)
	log.Fatal(server.ListenAndServe())
}

func scanBooks(idx *catalog.Index) error {
	start := time.Now()
	stats, err := idx.Scan(context.Background())
	if err == nil {
		log.Printf("scan in %s: %v, updated=%d removed=%d", time.Since(start), stats.Counts, stats.Updated, stats.Removed)
	}
	return err
}

func newHandler(idx *catalog.Index, protect func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	var api http.Handler
	if protect == nil {
		api = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		})
	} else {
		api = protect(catalogAPI(idx))
	}
	mux.Handle("GET /api/", api)
	mux.Handle("POST /api/", api)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "ok")
	})
	mux.Handle("GET /", http.FileServerFS(web.Assets()))
	return mux
}
