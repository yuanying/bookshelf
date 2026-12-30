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
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/storage"
)

type Index struct {
	Works    audience.Policy
	root     *os.Root
	db       *sql.DB
	scanning sync.Mutex
	dir      string
	warning  atomic.Pointer[string]
}

const schema = `
PRAGMA journal_mode=WAL;
CREATE TABLE IF NOT EXISTS story_attachments(
 id TEXT NOT NULL,
 name TEXT NOT NULL,
 PRIMARY KEY(id,name)
);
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
-- Keep private documents out of the corpus statistics used by FTS5 rank.
CREATE VIRTUAL TABLE IF NOT EXISTS work_terms USING fts5(title, authors, synopsis, tags, tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS index_work AFTER INSERT ON items WHEN new.collection='works' BEGIN
 INSERT INTO work_terms(rowid,title,authors,synopsis,tags)
 VALUES(new.rowid,json_extract(new.doc,'$.title'),(SELECT group_concat(value,char(10)) FROM json_each(new.doc,'$.authors')),
 json_extract(new.doc,'$.synopsis'),(SELECT group_concat(value,char(10)) FROM json_each(new.doc,'$.tags')));
END;
CREATE TRIGGER IF NOT EXISTS remove_work AFTER DELETE ON items WHEN old.collection='works' BEGIN
 DELETE FROM work_terms WHERE rowid=old.rowid;
END;
CREATE TRIGGER IF NOT EXISTS remove_terms AFTER DELETE ON items BEGIN
 DELETE FROM terms WHERE rowid=old.rowid;
END;
`

func Open(books, filename string) (*Index, error) {
	root, err := os.OpenRoot(filepath.Clean(books))
	if err != nil {
		return nil, err
	}
	db, err := storage.Open(books, filename, schema)
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return &Index{root: root, db: db, dir: filepath.Dir(filename)}, nil
}

// FS exposes the read-only bookshelf, confined to the catalog root.
func (idx *Index) FS() fs.FS { return idx.root.FS() }

func (idx *Index) Close() error { return errors.Join(idx.db.Close(), idx.root.Close()) }

func (idx *Index) GetItem(ctx context.Context, id model.ItemID) (model.Item, error) {
	var item model.Item
	var doc []byte
	var collection model.Collection
	err := idx.db.QueryRowContext(ctx, "SELECT collection,doc FROM items WHERE id=?", id).Scan(&collection, &doc)
	if errors.Is(err, sql.ErrNoRows) {
		return item, fs.ErrNotExist
	}
	if err != nil {
		return item, err
	}
	err = json.Unmarshal(doc, &item)
	// A newer edition may have opened between reading the row and checking access.
	if collection == model.CollectionWorks && !idx.Works.CanReadVersion(ctx, id, item.Version) {
		return model.Item{}, fs.ErrNotExist
	}
	return item, err
}

// ExistingItems returns true for indexed items and false for missing items.
// Omit inaccessible works entirely, including those no longer in the index.
func (idx *Index) ExistingItems(ctx context.Context, ids []model.ItemID) (map[model.ItemID]bool, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := idx.db.QueryContext(ctx, `SELECT DISTINCT requested.value,coalesce(items.collection,'')
 FROM json_each(?) requested LEFT JOIN items ON items.id=requested.value WHERE requested.value IS NOT NULL`, string(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	found := make(map[model.ItemID]bool, len(ids))
	for rows.Next() {
		var id model.ItemID
		var collection model.Collection
		if err := rows.Scan(&id, &collection); err != nil {
			return nil, err
		}
		if (collection == model.CollectionWorks || id.IsWork()) && !idx.Works.CanSee(ctx, id, audience.Content) {
			continue
		}
		found[id] = collection != ""
	}
	return found, rows.Err()
}

func (idx *Index) YukkuriError() string {
	if msg := idx.warning.Load(); msg != nil {
		return *msg
	}
	return ""
}

type Stats struct {
	YukkuriError string                   `json:"yukkuri_error,omitempty"`
	Counts       map[model.Collection]int `json:"counts"`
	Updated      int                      `json:"updated"`
	Removed      int                      `json:"removed"`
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
	// This scan reconciles only NFS originals, not resident repositories.
	rows, err := tx.QueryContext(ctx, "SELECT id,stamp,collection FROM items")
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id model.ItemID
		var stamp string
		var collection model.Collection
		if err := rows.Scan(&id, &stamp, &collection); err != nil {
			return Stats{}, err
		}
		if collection == model.CollectionWorks {
			if idx.Works.CanSee(ctx, id, audience.Content) {
				s.stats.Counts[collection]++
			}
			continue
		}
		s.old[id] = stamp
	}
	if err := rows.Err(); err != nil {
		return Stats{}, err
	}
	if err := s.kindle(); err != nil {
		return Stats{}, err
	}
	if err := s.narou(); err != nil {
		return Stats{}, err
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT yukkuri"); err != nil {
		return Stats{}, err
	}
	updated := s.stats.Updated
	if err := s.yukkuri(idx.dir); err != nil {
		log.Printf("scan yukkuri: %v", err)
		if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO yukkuri"); rollbackErr != nil {
			return Stats{}, rollbackErr
		}
		s.stats.Updated = updated
		s.stats.YukkuriError = "anko.db の形式またはデータが不正です"
		if errors.Is(err, fs.ErrNotExist) {
			s.stats.YukkuriError = "anko.db が見つかりません"
		}
		if errors.Is(err, fs.ErrPermission) {
			s.stats.YukkuriError = "anko.db または作品の読み取り権限がありません"
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE collection='yukkuri'").Scan(&count); err != nil {
			return Stats{}, err
		}
		s.stats.Counts[model.CollectionYukkuri] = count
	}
	for id := range s.old {
		if s.stats.YukkuriError != "" && strings.HasPrefix(string(id), "yukkuri:") {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id=?", id); err != nil {
			return Stats{}, err
		}
		s.stats.Removed++
	}
	if err := tx.Commit(); err != nil {
		return Stats{}, err
	}
	idx.warning.Store(new(s.stats.YukkuriError))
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
	if item.Collection == model.CollectionWorks {
		return nil
	}
	rowid, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(s.ctx, "INSERT INTO terms(rowid,title,authors,synopsis,tags) VALUES(?,?,?,?,?)", rowid, item.Title, strings.Join(item.Authors, "\n"), item.Synopsis, strings.Join(item.Tags, "\n"))
	s.stats.Updated++
	return err
}
