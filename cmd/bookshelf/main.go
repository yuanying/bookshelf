package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/backup"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/study"
	"github.com/yuanying/bookshelf/internal/works"
	"github.com/yuanying/bookshelf/web"
)

var version = "dev"

func main() {
	listen := flag.String("listen", cmp.Or(os.Getenv("BOOKSHELF_LISTEN"), "127.0.0.1:8080"), "HTTP listen address")
	books := flag.String("books", cmp.Or(os.Getenv("BOOKSHELF_BOOKS"), "/books"), "read-only books root")
	index := flag.String("index", cmp.Or(os.Getenv("BOOKSHELF_INDEX"), "bookshelf-index.db"), "SQLite index file outside the books root")
	reviewFile := flag.String("reviews", cmp.Or(os.Getenv("BOOKSHELF_REVIEWS"), "bookshelf-reviews.db"), "persistent SQLite reviews file outside the books root")
	backupDir := flag.String("backup", os.Getenv("BOOKSHELF_BACKUP"), "daily backup directory outside the books root (disabled if empty)")
	workDir := flag.String("works", os.Getenv("BOOKSHELF_WORKS"), "existing writable repository directory outside the books root (disabled if empty)")
	names := flag.String("work-names", os.Getenv("BOOKSHELF_WORK_NAMES"), "comma-separated work author ID=display name mappings")
	readers := flag.String("work-readers", os.Getenv("BOOKSHELF_WORK_READERS"), "comma-separated gated ServiceAccount=resident=display name mappings including authors")
	authors := flag.String("work-authors", os.Getenv("BOOKSHELF_WORK_AUTHORS"), "comma-separated gated ServiceAccount=work author mappings")
	writers := flag.String("gated-writers", os.Getenv("BOOKSHELF_GATED_WRITERS"), "comma-separated gated subject=writer mappings")
	mcpSubject := flag.String("mcp-subject", os.Getenv("BOOKSHELF_MCP_SUBJECT"), "allowed relay ServiceAccount username (MCP disabled if empty)")
	publicURL := flag.String("public-url", os.Getenv("BOOKSHELF_PUBLIC_URL"), "public HTTPS origin for MCP download links")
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

	prefix, err := filesPrefix(*publicURL)
	if err != nil {
		log.Fatal(err)
	}
	protect, err := gatedProtection(*writers, *mcpSubject, *authors, nil, *readers)
	if err != nil {
		log.Fatal(err)
	}
	idx, store, err := openStores(*books, *index, *reviewFile)
	if err != nil {
		log.Fatal(err)
	}
	shelf, err := openWorks(*books, *workDir, idx, store, protect.authors, *names, protect.readers)
	if err != nil {
		log.Fatal(err)
	}
	if err := scanBooks(idx); err != nil {
		log.Fatal(err)
	}
	go func() {
		for range time.Tick(time.Hour) {
			shelf.Scan()
			if err := scanBooks(idx); err != nil {
				log.Printf("scan: %v", err)
			}
		}
	}()

	daily := backup.New(*books, *backupDir, store.Snapshot)
	if shelf != nil {
		var ids []string
		for _, id := range protect.authors {
			ids = append(ids, string(id))
		}
		daily.Repositories(shelf.Git, ids...)
	}
	go daily.Serve()

	server := &http.Server{
		Addr:              *listen,
		Handler:           shelfHandler(idx, store, protect, prefix, daily, shelf),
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

func filesPrefix(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" && u.Path != "/" || strings.ContainsAny(raw, "?#") {
		return "", errors.New("public-url must be an HTTPS origin")
	}
	return "https://" + u.Host + "/files", nil
}

func newHandler(idx *catalog.Index, store *reviews.Store, protect protection, prefix string) http.Handler {
	return newHandlerWithBackup(idx, store, protect, prefix, nil)
}

func newHandlerWithBackup(idx *catalog.Index, store *reviews.Store, protect protection, prefix string, daily *backup.Daily) http.Handler {
	return shelfHandler(idx, store, protect, prefix, daily, nil)
}

func shelfHandler(idx *catalog.Index, store *reviews.Store, protect protection, prefix string, daily *backup.Daily, shelf *works.Shelf) http.Handler {
	mux := http.NewServeMux()
	if shelf != nil && protect.author != nil {
		mux.Handle("/git/", protect.author(shelf.Git.Handler(func(r *http.Request) string {
			return string(audience.Viewer(r.Context()))
		})))
	}
	if protect.web == nil {
		mux.HandleFunc("/api/", unauthorized)
	} else {
		api := http.NewServeMux()
		registerCatalog(api, idx, daily, shelf)
		if shelf != nil {
			registerWorkCatalog(api, shelf)
		}
		registerText(api, idx, shelf)
		registerReading(api, idx, shelf)
		registerReviews(api, store)
		registerWorkReviews(api, store)
		registerLibrary(api, store)
		mux.Handle("/api/", protect.web(api))
	}
	if protect.files == nil {
		mux.HandleFunc("/files/", unauthorized)
	} else {
		files := http.NewServeMux()
		registerDownloads(files, idx, prefix, shelf)
		mux.Handle("/files/", protect.files(files))
	}
	if protect.author != nil && idx.Works.Lookup != nil {
		mux.Handle("/notices/", protect.author(noticeHandler(store)))
	}
	if protect.mcp != nil {
		mux.Handle("/mcp", protect.mcp(study.NewHandler(idx, store, prefix, shelf)))
	}
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "ok")
	})
	public.Handle("GET /", withoutForeignScripts(http.FileServerFS(web.Assets())))
	mux.Handle("/", public)
	return mux
}

// The reader renders EPUB pages in same-origin frames, which inherit this policy.
// It keeps a book's own scripts from running with the owner's session.
func withoutForeignScripts(next http.Handler) http.Handler {
	const policy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' blob:; " +
		"img-src 'self' blob: data:; font-src 'self' blob: data:; media-src 'self' blob:; frame-src blob:; " +
		"object-src 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		next.ServeHTTP(w, r)
	})
}

func unauthorized(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
}
