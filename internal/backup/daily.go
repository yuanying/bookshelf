// Package backup publishes verified local snapshots without exposing partial copies.
package backup

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

const hourUTC = 6

type Daily struct {
	books, dir string
	snapshot   func(string) error
	warning    atomic.Pointer[string]
}

func New(books, dir string, snapshot func(string) error) *Daily {
	return &Daily{books: books, dir: dir, snapshot: snapshot}
}

func (d *Daily) Warning() string {
	if d != nil {
		if msg := d.warning.Load(); msg != nil {
			return *msg
		}
	}
	return ""
}

// Serve checks for a missed copy on startup and retries failures in the same day.
func (d *Daily) Serve() {
	if d.dir == "" {
		return
	}
	for {
		now := time.Now().UTC()
		next := time.Date(now.Year(), now.Month(), now.Day(), hourUTC, 0, 0, 0, time.UTC)
		if !now.Before(next) {
			next = next.AddDate(0, 0, 1)
		}
		if err := d.Run(now); err != nil {
			log.Printf("backup: %v", err)
			time.Sleep(30 * time.Minute)
		} else {
			time.Sleep(time.Until(next))
		}
	}
}

// Run is called serially. Only the warning is shared with HTTP handlers.
func (d *Daily) Run(now time.Time) error {
	now = now.UTC()
	if d.dir == "" || now.Hour() < hourUTC {
		return nil
	}
	err := d.copyDaily(now, reviewLayout, d.snapshot)
	if err == nil {
		d.warning.Store(nil)
		return nil
	}
	msg := "保存先への書き込みに失敗しました"
	switch {
	case errors.Is(err, os.ErrPermission):
		msg = "読み書きの権限がありません"
	case errors.Is(err, errBooks):
		msg = "保存先が本の原本の中にあります"
	case errors.Is(err, errSnapshot):
		msg = "一時コピーの作成または整合性の検査に失敗しました"
	case errors.Is(err, errPrune):
		msg = "古いコピーを整理できませんでした"
	}
	d.warning.Store(&msg)
	return err
}

var (
	errBooks    = errors.New("backup must be outside the books root")
	errSnapshot = errors.New("create and verify local snapshot")
	errPrune    = errors.New("prune old copies")
)

func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

const reviewLayout = "reviews-2006-01-02.db"

func (d *Daily) copyDaily(now time.Time, layout string, snapshot func(string) error) error {
	root, err := realPath(d.books)
	if err != nil {
		return err
	}
	dir, err := realPath(d.dir)
	create := os.IsNotExist(err)
	if create {
		// Require the parent mount to exist. Check it before writing anything.
		dir, err = realPath(filepath.Dir(filepath.Clean(d.dir)))
	}
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || filepath.IsLocal(rel) {
		return errBooks
	}
	if create {
		dir = filepath.Join(dir, filepath.Base(d.dir))
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	name := now.Format(layout)
	target := filepath.Join(dir, name)
	info, err := os.Lstat(target)
	switch {
	case os.IsNotExist(err):
		if err := publish(target, snapshot); err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() == 0:
		return fmt.Errorf("invalid existing copy: %s", target)
	}
	if err := prune(dir, layout, name); err != nil {
		return fmt.Errorf("%w: %w", errPrune, err)
	}
	return nil
}

func publish(target string, snapshot func(string) error) error {
	local, err := os.CreateTemp("", "bookshelf-*")
	if err != nil {
		return fmt.Errorf("%w: %w", errSnapshot, err)
	}
	defer func() { _ = os.Remove(local.Name()) }()
	defer func() { _ = local.Close() }()
	if err := snapshot(local.Name()); err != nil {
		return fmt.Errorf("%w: %w", errSnapshot, err)
	}
	out, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(out.Name()) }()
	_, err = io.Copy(out, local)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(out.Name(), target)
}

// ReadDir sorts by name; the ISO date puts the newest completed copy last.
func prune(dir, layout, today string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	kept := 0
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if entry.Name() > today || !entry.Type().IsRegular() {
			continue
		}
		date, err := time.Parse(layout, entry.Name())
		if err != nil || date.Format(layout) != entry.Name() {
			continue
		}
		kept++
		if kept > 14 {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
