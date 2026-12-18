package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/study"
	"github.com/yuanying/bookshelf/web"
)

var version = "dev"

func main() {
	listen := flag.String("listen", cmp.Or(os.Getenv("BOOKSHELF_LISTEN"), "127.0.0.1:8080"), "Web listen address")
	books := flag.String("books", cmp.Or(os.Getenv("BOOKSHELF_BOOKS"), "/books"), "read-only books root")
	index := flag.String("index", cmp.Or(os.Getenv("BOOKSHELF_INDEX"), "bookshelf-index.db"), "SQLite index file outside the books root")
	reviewFile := flag.String("reviews", cmp.Or(os.Getenv("BOOKSHELF_REVIEWS"), "bookshelf-reviews.db"), "persistent SQLite reviews file outside the books root")
	writers := flag.String("gated-writers", os.Getenv("BOOKSHELF_GATED_WRITERS"), "comma-separated gated subject=writer mappings")
	mcpListen := flag.String("mcp-listen", os.Getenv("BOOKSHELF_MCP_LISTEN"), "internal MCP listen address (disabled if empty)")
	mcpAudience := flag.String("mcp-audience", os.Getenv("BOOKSHELF_MCP_AUDIENCE"), "audience for the relay token")
	mcpSubject := flag.String("mcp-subject", os.Getenv("BOOKSHELF_MCP_SUBJECT"), "allowed relay ServiceAccount username")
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

	protect, err := webProtection(*writers, nil)
	if err != nil {
		log.Fatal(err)
	}
	idx, store, err := openStores(*books, *index, *reviewFile)
	if err != nil {
		log.Fatal(err)
	}
	var mcpHandler http.Handler
	if *mcpListen != "" {
		mcpHandler, err = study.NewHandler(idx, store, *mcpAudience, *mcpSubject)
		if err != nil {
			log.Fatal(err)
		}
	}
	if err := scanBooks(idx); err != nil {
		log.Fatal(err)
	}
	if mcpHandler != nil {
		mcpServer := &http.Server{Addr: *mcpListen, Handler: mcpHandler, ReadHeaderTimeout: 5 * time.Second}
		log.Printf("bookshelf MCP listening on %s", *mcpListen)
		go func() { log.Fatal(mcpServer.ListenAndServe()) }()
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
		Handler:           newHandler(idx, store, protect),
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

func openStores(books, index, file string) (*catalog.Index, *reviews.Store, error) {
	index, file = filepath.Clean(index), filepath.Clean(file)
	idx, err := catalog.Open(books, index)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Stat(index)
	if err != nil {
		_ = idx.Close()
		return nil, nil, err
	}
	other, err := os.Stat(file)
	if err != nil && !os.IsNotExist(err) {
		_ = idx.Close()
		return nil, nil, err
	}
	if err == nil && os.SameFile(info, other) {
		_ = idx.Close()
		return nil, nil, errors.New("reviews must use a separate database from the index")
	}
	store, err := reviews.Open(books, file, idx)
	if err != nil {
		_ = idx.Close()
		return nil, nil, err
	}
	return idx, store, nil
}

func newHandler(idx *catalog.Index, store *reviews.Store, protect func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	if protect == nil {
		mux.HandleFunc("/api/", unauthorized)
	} else {
		api := http.NewServeMux()
		registerCatalog(api, idx)
		registerText(api, idx)
		registerDownloads(api, idx)
		registerReviews(api, store)
		mux.Handle("/api/", protect(api))
	}
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "ok")
	})
	public.Handle("GET /", http.FileServerFS(web.Assets()))
	mux.Handle("/", public)
	return mux
}

func unauthorized(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
}
