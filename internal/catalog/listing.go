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
	var result T
	info, err := fs.Stat(s.fs, name)
	if err != nil {
		return result, err
	}
	mtime, size := info.ModTime().UnixNano(), info.Size()
	var cached []byte
	err = s.tx.QueryRowContext(s.ctx, "SELECT entries FROM listings WHERE path=? AND mtime=? AND size=?", name, mtime, size).Scan(&cached)
	if err == nil {
		err = json.Unmarshal(cached, &result)
		return result, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	data, err := fs.ReadFile(s.fs, name)
	if err != nil {
		return result, err
	}
	result, err = parse(data)
	if err != nil {
		return result, fmt.Errorf("parse %s: %w", name, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = s.tx.ExecContext(s.ctx, "INSERT OR REPLACE INTO listings(path,mtime,size,entries) VALUES(?,?,?,?)", name, mtime, size, string(encoded))
	return result, err
}
