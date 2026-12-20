package catalog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
	"golang.org/x/sync/errgroup"
)

func (s *scan) yukkuri(dir string) error {
	entries, err := s.readAnko(dir)
	if err != nil {
		return err
	}
	summaries, err := s.summaries(entries)
	if err != nil {
		return err
	}
	for i, entry := range entries {
		summary := summaries[i]
		if err := s.add(entry, summary.stamp, func(item *model.Item) error {
			if summary.name == "" {
				return nil
			}
			data, err := fs.ReadFile(s.fs, summary.name)
			item.Synopsis = strings.TrimSpace(string(data))
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *scan) readAnko(dir string) ([]model.Item, error) {
	source, err := s.fs.Open("yukkuri/db/anko.db")
	if err != nil {
		return nil, err
	}
	defer func() { _ = source.Close() }()
	local, err := os.CreateTemp(dir, "anko-*.db")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(local.Name()) }()
	_, err = io.Copy(local, source)
	if closeErr := local.Close(); err != nil || closeErr != nil {
		return nil, errors.Join(err, closeErr)
	}
	filename, err := filepath.Abs(local.Name())
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(filename), RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	var check string
	if err := db.QueryRowContext(s.ctx, "PRAGMA quick_check").Scan(&check); err != nil {
		return nil, err
	}
	if check != "ok" {
		return nil, errors.New(check)
	}
	if err := s.copyAttachments(db); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(s.ctx, `SELECT w.no,w.title,coalesce(a.name,''),w.good,w.size,w.posted_at,w.genres,w.sub
 FROM works w LEFT JOIN authors a ON a.id=w.author_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var entries []model.Item
	for rows.Next() {
		var no uint32
		var author, date, genres string
		var rating int
		var item model.Item
		if err := rows.Scan(&no, &item.Title, &author, &rating, &item.Size, &date, &genres, &item.Subtitle); err != nil {
			return nil, err
		}
		posted, err := time.ParseInLocation(time.DateTime, date, japan)
		if err != nil {
			return nil, err
		}
		item.ID = model.ItemID(fmt.Sprintf("yukkuri:%d", no))
		item.Collection = model.CollectionYukkuri
		item.Title = cmp.Or(item.Title, fmt.Sprintf("anko%d", no))
		item.Date = &posted
		item.Rating = &rating
		if author != "" {
			item.Authors = []string{author}
		}
		if err := json.Unmarshal([]byte(genres), &item.Tags); err != nil {
			return nil, err
		}
		if item.Subtitle != "" {
			item.Tags = append(item.Tags, item.Subtitle)
		}
		entries = append(entries, item)
	}
	return entries, rows.Err()
}

func (s *scan) copyAttachments(db *sql.DB) error {
	if _, err := s.tx.ExecContext(s.ctx, "DELETE FROM story_attachments"); err != nil {
		return err
	}
	var exists bool
	if err := db.QueryRowContext(s.ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='attachments')").Scan(&exists); err != nil || !exists {
		return err
	}
	rows, err := db.QueryContext(s.ctx, "SELECT no,name FROM attachments")
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var no uint32
		var name string
		if err := rows.Scan(&no, &name); err != nil {
			return err
		}
		if _, err := s.tx.ExecContext(s.ctx, "INSERT INTO story_attachments(id,name) VALUES(?,?)", fmt.Sprintf("yukkuri:%d", no), name); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (idx *Index) StoryAttachments(ctx context.Context, id model.ItemID) ([]string, error) {
	rows, err := idx.db.QueryContext(ctx, "SELECT name FROM story_attachments WHERE id=? ORDER BY name", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// StoryDir returns the bookshelf-relative directory for a yukkuri item.
func StoryDir(id model.ItemID) (string, error) {
	number, ok := strings.CutPrefix(string(id), "yukkuri:")
	no, err := strconv.ParseUint(number, 10, 32)
	if !ok || err != nil {
		return "", fs.ErrInvalid
	}
	return fmt.Sprintf("yukkuri/db/ss/%02d/%d", no/1000, no), nil
}

type summaryFile struct{ name, stamp string }

func (s *scan) summaries(entries []model.Item) ([]summaryFile, error) {
	files := make([]summaryFile, len(entries))
	var group errgroup.Group
	group.SetLimit(8)
	for i, entry := range entries {
		group.Go(func() error {
			if err := s.ctx.Err(); err != nil {
				return err
			}
			dir, err := StoryDir(entry.ID)
			if err != nil {
				return err
			}
			name := path.Join(dir, "summary.txt")
			stamp, err := s.fileStamp(name)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			files[i] = summaryFile{name: name, stamp: stamp}
			return nil
		})
	}
	return files, group.Wait()
}
