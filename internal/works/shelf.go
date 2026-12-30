// Package works connects authenticated handoffs in git to the disposable catalog.
package works

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/manuscript"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/workgit"
)

type Shelf struct {
	Git        *workgit.Store
	root       string
	index      *catalog.Index
	authors    map[model.WriterID]*repository
	names      map[model.WriterID]string
	cache      editions
	converting chan struct{}
}

type repository struct {
	update  sync.Mutex // serialize a change and its rescan, including periodic scans
	current atomic.Pointer[snapshot]
}

type snapshot struct {
	works       map[string]entry
	warning     string
	unavailable bool // No reliable reference listing, distinct from a single bad work.
}

type entry struct {
	item     model.Item
	versions []workgit.Version
	hidden   bool
}

func (e entry) latest() workgit.Version { return e.versions[len(e.versions)-1] }

func ID(author model.WriterID, folder string) model.ItemID {
	return model.ItemID("works:" + string(author) + ":" + folder)
}

func (s *Shelf) name(id model.WriterID) string {
	if n := s.names[id]; n != "" {
		return n
	}
	return string(id)
}

func Open(root string, idx *catalog.Index, store *reviews.Store, authors audience.Authors, names map[model.WriterID]string) *Shelf {
	s := &Shelf{Git: workgit.New(root, workgit.Limits{}), root: root, index: idx,
		authors: make(map[model.WriterID]*repository), names: maps.Clone(names), converting: make(chan struct{}, 1)}
	for _, id := range authors {
		s.authors[id] = new(repository)
	}
	idx.Works = audience.Policy{Authors: authors, Lookup: s.lookup}
	store.CheckVersion = s.checkVersion
	store.LockPublication = func(author model.WriterID) func() {
		repo := s.authors[author]
		repo.update.Lock()
		return repo.update.Unlock
	}
	s.Scan()
	return s
}

// Lookup runs even while iterating SQLite rows. Never acquire a repository
// lock, consult the database, or wait for a push/fetch here.
func (s *Shelf) find(id model.ItemID) (model.WriterID, string, entry, error) {
	rest, ok := strings.CutPrefix(string(id), "works:")
	name, folder, sep := strings.Cut(rest, ":")
	author := model.WriterID(name)
	if !ok || !sep || folder == "" {
		return "", "", entry{}, fs.ErrNotExist
	}
	repo := s.authors[author]
	if repo == nil {
		return "", "", entry{}, ErrRefresh
	}
	snap := repo.current.Load()
	if snap == nil || snap.unavailable {
		return "", "", entry{}, ErrRefresh
	}
	e, found := snap.works[folder]
	if !found {
		return "", "", entry{}, fs.ErrNotExist
	}
	if e.hidden {
		return "", "", entry{}, ErrRefresh
	}
	return author, folder, e, nil
}

func (s *Shelf) lookup(_ context.Context, id model.ItemID) (audience.Work, error) {
	author, _, e, err := s.find(id)
	if err != nil {
		return audience.Work{}, err
	}
	state := audience.Published
	if e.latest().Withdrawn {
		state = audience.Withdrawn
	}
	v := e.latest()
	return audience.Work{Author: author, State: state, Latest: v.Number, FirstHouseVersion: v.FirstHouseVersion, OpenedAt: v.OpenedAt}, nil
}

func (s *Shelf) Scan() {
	if s == nil {
		return
	}
	for author := range s.authors {
		s.rescan(author)
	}
}

func (s *Shelf) rescan(author model.WriterID) {
	repo := s.authors[author]
	repo.update.Lock()
	defer repo.update.Unlock()
	_ = s.refresh(author, repo) // logs and records each failure independently
}

func (s *Shelf) Warning(ctx context.Context) string {
	if s == nil || audience.Viewer(ctx) != audience.Owner {
		return ""
	}
	var warnings []string
	for _, repo := range s.authors {
		if w := repo.current.Load().warning; w != "" {
			warnings = append(warnings, w)
		}
	}
	slices.Sort(warnings)
	return strings.Join(warnings, "、")
}

// Publish an immutable view only after committing the corresponding catalog
// rows. A failed refresh invalidates even a previously healthy view.
func (s *Shelf) refresh(author model.WriterID, repo *repository) error {
	next := new(snapshot)
	entries, err := s.read(author, repo)
	if err == nil {
		items := make([]model.Item, 0, len(entries))
		var warnings []string
		for _, e := range entries {
			if e.hidden {
				warnings = append(warnings, string(e.item.ID)+": 公開版を読み込めません")
				continue
			}
			items = append(items, e.item)
		}
		slices.Sort(warnings)
		next.warning = strings.Join(warnings, "、")
		err = s.index.ReplaceWorks(author, items)
	}
	if err != nil {
		log.Printf("scan works %s: %v", author, err)
		reason := "リポジトリまたは公開版のデータが不正です"
		if errors.Is(err, fs.ErrPermission) {
			reason = "読み取り権限がありません"
		} else if errors.Is(err, fs.ErrNotExist) {
			reason = "リポジトリまたは公開版が見つかりません"
		}
		next.warning = string(author) + ": " + reason
		next.unavailable = true
	} else {
		next.works = entries
		next.unavailable = entries == nil // No repository yet: do not discard pending notices.
	}
	repo.current.Store(next)
	return err
}

func (s *Shelf) read(author model.WriterID, repo *repository) (map[string]entry, error) {
	all, err := s.Git.AllVersions(string(author))
	if err != nil {
		// Before the first git request a configured author has no bare directory.
		prev := repo.current.Load()
		if errors.Is(err, fs.ErrNotExist) && (prev == nil || len(prev.works) == 0 && prev.warning == "") {
			if _, e := os.Stat(s.root); e == nil {
				if _, e = os.Lstat(filepath.Join(s.root, string(author)+".git")); errors.Is(e, fs.ErrNotExist) {
					return nil, nil
				}
			}
		}
		return nil, err
	}
	out := make(map[string]entry, len(all))
	for folder, history := range all {
		v := history[len(history)-1]
		book, err := s.render(context.Background(), author, folder, v, "", scanMetadata)
		if err != nil {
			log.Printf("scan %s: %v", ID(author, folder), err)
			out[folder] = entry{item: model.Item{ID: ID(author, folder)}, versions: history, hidden: true}
			continue
		}
		item := model.Item{
			ID: ID(author, folder), Collection: model.CollectionWorks,
			Title: book.Title, Authors: []string{s.name(author)}, Date: &v.PublishedAt,
			Synopsis: book.Synopsis, Cover: book.CoverName,
			WorkInfo: model.WorkInfo{Audience: v.Audience, Version: v.Number, Theme: book.Theme, Contest: book.Contest, Series: book.Series},
		}
		for _, tag := range []string{book.Theme, book.Contest, book.Series} {
			if tag != "" {
				item.Tags = append(item.Tags, tag)
			}
		}
		out[folder] = entry{item: item, versions: history}
	}
	return out, nil
}

// Edition omits the git history, which belongs to the author alone.
type Edition struct {
	Number      int       `json:"version"`
	PublishedAt time.Time `json:"published_at"`
}

func (s *Shelf) Editions(ctx context.Context, id model.ItemID) ([]Edition, error) {
	_, _, e, err := s.find(id)
	if err != nil || !s.index.Works.CanSee(ctx, id, audience.Content) {
		return nil, fs.ErrNotExist
	}
	list := make([]Edition, 0, len(e.versions))
	for _, v := range slices.Backward(e.versions) {
		if s.index.Works.CanReadVersion(ctx, id, v.Number) {
			list = append(list, Edition{v.Number, v.PublishedAt})
		}
	}
	return list, nil
}

// Read resolves only recorded versions. Zero selects the current handoff.
func (s *Shelf) Read(ctx context.Context, id model.ItemID, version int, prefix string) (manuscript.Result, error) {
	return s.readVersion(ctx, id, version, prefix, fullBook)
}

// Cover returns only the metadata and cover, normally populated by the scan.
func (s *Shelf) Cover(ctx context.Context, id model.ItemID, version int) (manuscript.Result, error) {
	return s.readVersion(ctx, id, version, "", coverOnly)
}

func (s *Shelf) readVersion(ctx context.Context, id model.ItemID, version int, prefix string, mode renderMode) (manuscript.Result, error) {
	author, folder, e, err := s.find(id)
	if err != nil || version < 0 || version > len(e.versions) {
		return manuscript.Result{}, fs.ErrNotExist
	}
	v := e.latest()
	if version != 0 {
		v = e.versions[version-1]
	}
	if !s.index.Works.CanReadVersion(ctx, id, v.Number) {
		return manuscript.Result{}, fs.ErrNotExist
	}
	images := ""
	if prefix != "" {
		images = prefix + "/items/" + url.PathEscape(string(id)) + "/images"
	}
	book, err := s.render(ctx, author, folder, v, images, mode)
	if err != nil && ctx.Err() != nil {
		return manuscript.Result{}, ctx.Err()
	}
	if err != nil {
		// Recheck the repository before the next periodic scan. A missing
		// historical edition alone must not hide reviews of that edition.
		s.rescan(author)
		return manuscript.Result{}, fs.ErrNotExist
	}
	return book, nil
}

func (s *Shelf) checkVersion(ctx context.Context, id model.ItemID, v int, quote string) bool {
	if quote == "" {
		_, _, e, err := s.find(id)
		return err == nil && v > 0 && v <= len(e.versions) && s.index.Works.CanReadVersion(ctx, id, v)
	}
	book, err := s.Read(ctx, id, v, "")
	return err == nil && book.ContainsQuote(quote)
}

func (s *Shelf) Preview(ctx context.Context, folder, commit string) (manuscript.Result, error) {
	author := audience.Viewer(ctx)
	if !s.index.Works.CanPreview(ctx, author) {
		return manuscript.Result{}, fs.ErrNotExist
	}
	if err := s.acquire(ctx); err != nil {
		return manuscript.Result{}, err
	}
	defer s.release()
	files, err := s.Git.Files(string(author), folder, commit)
	if err != nil {
		return manuscript.Result{}, fs.ErrNotExist
	}
	return manuscript.Render(files, manuscript.Info{Author: s.name(author), Published: time.Now()})
}

func Issues(result manuscript.Result) []string {
	var issues []string
	for _, i := range result.Issues {
		kind := "注意"
		if i.Blocking {
			kind = "要修正"
		}
		issues = append(issues, fmt.Sprintf("%s:%d %s: %s", i.File, i.Line, kind, i.Message))
	}
	return issues
}

type Work struct {
	Audience          model.Audience    `json:"audience"`
	FirstHouseVersion int               `json:"first_house_version,omitempty"`
	ID                model.ItemID      `json:"item_id"`
	Folder            string            `json:"work"`
	Title             string            `json:"title"`
	Withdrawn         bool              `json:"withdrawn"`
	Hidden            bool              `json:"hidden,omitempty"`
	Versions          []workgit.Version `json:"versions"`
}

func (s *Shelf) List(ctx context.Context) ([]Work, error) {
	author := audience.Viewer(ctx)
	repo := s.authors[author]
	if repo == nil {
		return nil, fs.ErrNotExist
	}
	snap := repo.current.Load()
	if snap.unavailable && snap.warning != "" {
		return nil, ErrRefresh
	}
	out := []Work{}
	for _, name := range slices.Sorted(maps.Keys(snap.works)) {
		e := snap.works[name]
		v := e.latest()
		out = append(out, Work{
			ID: e.item.ID, Folder: name, Title: e.item.Title,
			Audience: v.Audience, FirstHouseVersion: v.FirstHouseVersion,
			Withdrawn: v.Withdrawn, Hidden: e.hidden, Versions: slices.Clone(e.versions),
		})
	}
	return out, nil
}

var ErrRefresh = errors.New("公開状態を確認できません。管理者に確認を依頼し、list_works で状態を確かめてください")
var ErrSource = errors.New("作品フォルダと push 済みの40桁の commit、通常ファイルだけを使っているかを確認してください")
var ErrInvalid = errors.New("要修正の箇所を直して push し、新しい commit で渡してください")

func (s *Shelf) change(ctx context.Context, update func(string) error) error {
	author := audience.Viewer(ctx)
	repo := s.authors[author]
	if repo == nil {
		return fs.ErrNotExist
	}
	repo.update.Lock()
	defer repo.update.Unlock()
	err := update(string(author))
	// A request cancellation after the git write must not leave the old view.
	if s.refresh(author, repo) != nil {
		return ErrRefresh
	}
	return err
}

func (s *Shelf) Publish(ctx context.Context, folder, commit string, scope model.Audience) (workgit.Version, []string, error) {
	var version workgit.Version
	var issues []string
	err := s.change(ctx, func(author string) error {
		var err error
		// Acquire before entering git, never inside its locked callback.
		if err := s.acquire(ctx); err != nil {
			return err
		}
		defer s.release()
		version, err = s.Git.Publish(author, folder, commit, scope, func(files fs.FS) error {
			result, err := manuscript.Render(files, manuscript.Info{Author: s.name(model.WriterID(author)), Published: time.Now()})
			if err != nil {
				return err
			}
			issues = Issues(result)
			if !result.Publishable() {
				return ErrInvalid
			}
			return nil
		})
		if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, workgit.ErrNarrow) {
			return ErrSource
		}
		return err
	})
	return version, issues, err
}

func (s *Shelf) OpenWork(ctx context.Context, folder string) (workgit.Version, error) {
	var v workgit.Version
	err := s.change(ctx, func(author string) error {
		if _, _, _, err := s.find(ID(model.WriterID(author), folder)); err != nil {
			return err
		}
		var err error
		v, err = s.Git.OpenWork(author, folder)
		return err
	})
	return v, err
}

func (s *Shelf) SetWithdrawn(ctx context.Context, folder string, withdraw bool) error {
	return s.change(ctx, func(author string) error {
		if withdraw {
			return s.Git.Withdraw(author, folder)
		}
		return s.Git.Republish(author, folder)
	})
}
