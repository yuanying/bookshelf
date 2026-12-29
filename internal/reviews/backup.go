package reviews

import (
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
)

// Snapshot writes a standalone database to a new file in a private local directory.
func (s *Store) Snapshot(file string) error {
	if _, err := s.db.Exec("VACUUM INTO ?", file); err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(file), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("SQLite integrity_check failed")
	}
	return nil
}
