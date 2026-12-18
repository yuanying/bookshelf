// Package catalog indexes a read-only bookshelf in a disposable SQLite file.
package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yuanying/bookshelf/internal/model"
	_ "modernc.org/sqlite"
)

type Index struct {
	root     *os.Root
	db       *sql.DB
	scanning sync.Mutex
}

const schema = `
PRAGMA journal_mode=WAL;
CREATE TABLE IF NOT EXISTS listings(
 path TEXT PRIMARY KEY,
 mtime INTEGER NOT NULL,
 size INTEGER NOT NULL,
 entries TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS items(
 id TEXT NOT NULL UNIQUE,
 stamp BLOB NOT NULL,
 doc TEXT NOT NULL,
 collection TEXT NOT NULL,
 published INTEGER,
 rating INTEGER
);
CREATE VIRTUAL TABLE IF NOT EXISTS terms USING fts5(title, authors, synopsis, tags, tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS remove_terms AFTER DELETE ON items BEGIN
 DELETE FROM terms WHERE rowid=old.rowid;
END;
`

func Open(books, filename string) (*Index, error) {
	root, err := filepath.Abs(books)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	file, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	file = filepath.Join(dir, filepath.Base(file))
	if rel, err := filepath.Rel(root, file); err != nil || filepath.IsLocal(rel) {
		return nil, errors.New("index must be outside the books root")
	}
	if info, err := os.Lstat(file); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("index must be a regular file")
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = r.Close()
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(file)}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	idx := &Index{root: r, db: db}
	if _, err := db.Exec(schema); err != nil {
		_ = idx.Close()
		return nil, err
	}
	return idx, nil
}

// FS exposes the read-only bookshelf, confined to the catalog root.
func (idx *Index) FS() fs.FS { return idx.root.FS() }

func (idx *Index) Close() error { return errors.Join(idx.db.Close(), idx.root.Close()) }

func (idx *Index) GetItem(ctx context.Context, id model.ItemID) (model.Item, error) {
	var item model.Item
	var doc []byte
	err := idx.db.QueryRowContext(ctx, "SELECT doc FROM items WHERE id=?", id).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return item, fs.ErrNotExist
	}
	if err != nil {
		return item, err
	}
	err = json.Unmarshal(doc, &item)
	return item, err
}

type Stats struct {
	Counts  map[model.Collection]int `json:"counts"`
	Updated int                      `json:"updated"`
	Removed int                      `json:"removed"`
}

var ErrScanning = errors.New("scan in progress")

type scan struct {
	ctx   context.Context
	fs    fs.FS
	tx    *sql.Tx
	old   map[model.ItemID]string
	stats Stats
}

func (idx *Index) Scan(ctx context.Context) (Stats, error) {
	if !idx.scanning.TryLock() {
		return Stats{}, ErrScanning
	}
	defer idx.scanning.Unlock()
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = tx.Rollback() }()
	s := scan{ctx: ctx, tx: tx, fs: idx.root.FS(), old: make(map[model.ItemID]string), stats: Stats{Counts: make(map[model.Collection]int)}}
	rows, err := tx.QueryContext(ctx, "SELECT id,stamp FROM items")
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id model.ItemID
		var stamp string
		if err := rows.Scan(&id, &stamp); err != nil {
			return Stats{}, err
		}
		s.old[id] = stamp
	}
	if err := rows.Err(); err != nil {
		return Stats{}, err
	}
	for _, collection := range []model.Collection{model.CollectionKindle, model.CollectionTech, model.CollectionComics} {
		if err := s.books(collection); err != nil {
			return Stats{}, err
		}
	}
	if err := s.narou(); err != nil {
		return Stats{}, err
	}
	if err := s.yukkuri(); err != nil {
		return Stats{}, err
	}
	for id := range s.old {
		if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id=?", id); err != nil {
			return Stats{}, err
		}
		s.stats.Removed++
	}
	if err := tx.Commit(); err != nil {
		return Stats{}, err
	}
	return s.stats, nil
}

func (s *scan) fileStamp(name string) (string, error) {
	info, err := fs.Stat(s.fs, name)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\x00%d:%d\n", name, info.Size(), info.ModTime().UnixNano()), nil
}

// The seed includes metadata from shared listings. Each entry also tracks its
// own files so a changed summary or TOC does not invalidate the whole listing.
func (s *scan) add(item model.Item, metadataStamp string, read func(*model.Item) error) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	digest := sha256.New()
	if err := json.NewEncoder(digest).Encode(item); err != nil {
		return err
	}
	for _, file := range item.Files {
		stamp, err := s.fileStamp(file.Path)
		if err != nil {
			return err
		}
		digest.Write([]byte(stamp))
	}
	digest.Write([]byte(metadataStamp))
	stamp := digest.Sum(nil)
	old := s.old[item.ID]
	delete(s.old, item.ID)
	s.stats.Counts[item.Collection]++
	if old == string(stamp) {
		return nil
	}
	if read != nil {
		if err := read(&item); err != nil {
			return fmt.Errorf("read %s: %w", item.ID, err)
		}
	}
	if old != "" {
		if _, err := s.tx.ExecContext(s.ctx, "DELETE FROM items WHERE id=?", item.ID); err != nil {
			return err
		}
	}
	doc, err := json.Marshal(item)
	if err != nil {
		return err
	}
	var published *int64
	if item.Date != nil {
		published = new(item.Date.Unix())
	}
	result, err := s.tx.ExecContext(s.ctx, "INSERT INTO items(id,stamp,doc,collection,published,rating) VALUES(?,?,?,?,?,?)", item.ID, stamp, string(doc), item.Collection, published, item.Rating)
	if err != nil {
		return err
	}
	rowid, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(s.ctx, "INSERT INTO terms(rowid,title,authors,synopsis,tags) VALUES(?,?,?,?,?)", rowid, item.Title, strings.Join(item.Authors, "\n"), item.Synopsis, strings.Join(item.Tags, "\n"))
	s.stats.Updated++
	return err
}
