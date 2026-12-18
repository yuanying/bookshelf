package catalog

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
)

// Shared listings can describe thousands of items. Keep the parsed rows apart
// from per-item metadata, which can change without touching the listing.
func listing[T any](s *scan, name string, parse func([]byte) (T, error)) (T, error) {
	return cachedFile(s, name, "", func() (T, error) {
		data, err := fs.ReadFile(s.fs, name)
		if err != nil {
			var zero T
			return zero, err
		}
		return parse(data)
	})
}

func cachedFile[T any](s *scan, name, prefix string, read func() (T, error)) (T, error) {
	var result T
	info, err := fs.Stat(s.fs, name)
	if err != nil {
		return result, err
	}
	mtime, size := info.ModTime().UnixNano(), info.Size()
	key := prefix + name
	var cached []byte
	err = s.tx.QueryRowContext(s.ctx, "SELECT entries FROM listings WHERE path=? AND mtime=? AND size=?", key, mtime, size).Scan(&cached)
	if err == nil {
		err = json.Unmarshal(cached, &result)
		return result, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	result, err = read()
	if err != nil {
		return result, fmt.Errorf("read %s: %w", name, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = s.tx.ExecContext(s.ctx, "INSERT OR REPLACE INTO listings(path,mtime,size,entries) VALUES(?,?,?,?)", key, mtime, size, string(encoded))
	return result, err
}
