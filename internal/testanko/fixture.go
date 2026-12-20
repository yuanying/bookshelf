package testanko

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

const Path = "yukkuri/db/anko.db"

type Work struct {
	No, Good                       int
	Title, Author, Date, Size, Sub string
	Genres, Attachments            []string
}

func DB(t *testing.T, works ...Work) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "anko.db")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE authors(id INTEGER PRIMARY KEY,name TEXT UNIQUE);
 CREATE TABLE works(no INTEGER PRIMARY KEY,title TEXT,author_id INTEGER,good INTEGER,size TEXT,posted_at TEXT,genres TEXT,sub TEXT,icon TEXT);
 BEGIN`)
	for _, w := range works {
		if w.Author != "" {
			exec(`INSERT OR IGNORE INTO authors(name) VALUES (?)`, w.Author)
		}
		genres, err := json.Marshal(w.Genres)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO works VALUES (?,?,(SELECT id FROM authors WHERE name=?),?,?,?,?,?,'')`, w.No, w.Title, w.Author, w.Good, w.Size, w.Date, string(genres), w.Sub)
		if len(w.Attachments) > 0 {
			exec(`CREATE TABLE IF NOT EXISTS attachments(no INTEGER,name TEXT,PRIMARY KEY(no,name))`)
			for _, name := range w.Attachments {
				exec(`INSERT INTO attachments VALUES (?,?)`, w.No, name)
			}
		}
	}
	exec("COMMIT")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
