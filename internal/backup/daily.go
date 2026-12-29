// Package backup publishes verified local snapshots without exposing partial copies.
package backup

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yuanying/bookshelf/internal/workgit"
)

const hourUTC = 6

type Daily struct {
	books, dir string
	snapshot   func(string) error
	warning    atomic.Pointer[string]
	repos      *workgit.Store
	authors    []string
}

func New(books, dir string, snapshot func(string) error) *Daily {
	return &Daily{books: books, dir: dir, snapshot: snapshot}
}

// Repositories must be called before Serve with the same Store used for HTTP.
func (d *Daily) Repositories(store *workgit.Store, authors ...string) {
	d.repos, d.authors = store, authors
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
	var failures []error
	var warnings []string
	report := func(label string, err error) {
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", label, err))
			warnings = append(warnings, reason(err)+"（"+label+"）")
		}
	}
	report("感想と読書記録", d.copyDaily(now, series{"reviews-", ".db"}, d.snapshot))
	if d.repos != nil {
		if err := d.repos.CleanInitializations(); err != nil {
			report("作品", fmt.Errorf("%w: %w", errCleanup, err))
		}
		for _, author := range d.authors {
			err := d.copyDaily(now, series{author + "-", ".tar"}, func(file string) error { return d.repos.Archive(author, file) })
			if errors.Is(err, workgit.ErrNoRepository) {
				continue
			}
			if err == nil {
				if pruneErr := d.repos.Prune(author); pruneErr != nil {
					err = fmt.Errorf("%w: %w", errCleanup, pruneErr)
				}
			}
			report(author, err)
		}
	}
	if len(failures) == 0 {
		d.warning.Store(nil)
		return nil
	}
	msg := strings.Join(warnings, "、")
	d.warning.Store(&msg)
	return errors.Join(failures...)
}

func reason(err error) string {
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
	case errors.Is(err, errCleanup):
		msg = "リポジトリの片付けに失敗しました"
	}
	return msg
}

var (
	errCleanup  = errors.New("repository cleanup")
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

type series struct{ prefix, suffix string }

func (s series) matches(name string) bool {
	date, err := time.Parse(time.DateOnly, strings.TrimSuffix(strings.TrimPrefix(name, s.prefix), s.suffix))
	return err == nil && name == s.prefix+date.Format(time.DateOnly)+s.suffix
}

func (d *Daily) copyDaily(now time.Time, s series, snapshot func(string) error) error {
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
	name := s.prefix + now.Format(time.DateOnly) + s.suffix
	copies, err := s.completed(dir, name)
	if err != nil {
		return err
	}
	var previous string
	if s.suffix == ".tar" && len(copies) > 0 {
		previous = copies[len(copies)-1]
	}
	target := filepath.Join(dir, name)
	info, err := os.Lstat(target)
	switch {
	case os.IsNotExist(err):
		err := publish(target, previous, snapshot)
		switch {
		case err == nil:
			copies = append(copies, target)
		case !errors.Is(err, errUnchanged):
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() == 0:
		return fmt.Errorf("invalid existing copy: %s", target)
	}
	for len(copies) > 14 {
		if err := os.Remove(copies[0]); err != nil {
			return fmt.Errorf("%w: %w", errPrune, err)
		}
		copies = copies[1:]
	}
	return nil
}

var errUnchanged = errors.New("unchanged snapshot")

func digest(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return string(h.Sum(nil)), err
}

func publish(target, previous string, snapshot func(string) error) error {
	local, err := os.CreateTemp("", "bookshelf-*")
	if err != nil {
		return fmt.Errorf("%w: %w", errSnapshot, err)
	}
	defer func() { _ = os.Remove(local.Name()) }()
	defer func() { _ = local.Close() }()
	if err := snapshot(local.Name()); err != nil {
		return fmt.Errorf("%w: %w", errSnapshot, err)
	}
	if previous != "" {
		old, err := digest(previous)
		if err != nil {
			return err
		}
		fresh, err := digest(local.Name())
		if err != nil {
			return err
		}
		if old == fresh {
			return errUnchanged
		}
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
func (s series) completed(dir, today string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var copies []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		if name <= today && s.matches(name) {
			copies = append(copies, filepath.Join(dir, name))
			continue
		}
		// Run is serial in the sole writer process, before creating any new temp.
		i := strings.LastIndexByte(name, '-')
		if i <= 1 || name[0] != '.' || !s.matches(name[1:i]) {
			continue
		}
		suffix := name[i+1:]
		n, err := strconv.ParseUint(suffix, 10, 32)
		if err == nil && strconv.FormatUint(n, 10) == suffix {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return nil, fmt.Errorf("%w: %w", errPrune, err)
			}
		}
	}
	return copies, nil
}
