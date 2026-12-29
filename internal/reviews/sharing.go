package reviews

import (
	"context"
	"io/fs"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
)

// ShareWorks records the exact set confirmed by the owner. The caller checks
// the contest name and candidates against the current publication records.
func (s *Store) ShareWorks(ctx context.Context, ids []model.ItemID) error {
	authors := map[model.ItemID]model.WriterID{}
	distinct := map[model.WriterID]bool{}
	for _, id := range ids {
		if !s.owner(ctx, id, audience.Content) {
			return fs.ErrNotExist
		}
		work, err := s.index.Works.Lookup(ctx, id)
		if err != nil || work.State != audience.Published {
			return fs.ErrNotExist
		}
		authors[id] = work.Author
		distinct[work.Author] = true
	}
	if len(distinct) < 2 {
		return ErrInvalidChange
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for id, author := range authors {
		for peer, other := range authors {
			if author == other {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO shared_works(item_id,peer_author,peer_item) VALUES(?,?,?) ON CONFLICT DO NOTHING`, id, other, peer); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Shared implements audience.Policy.Shared. It never expands a group by name.
func (s *Store) Shared(ctx context.Context, id model.ItemID, viewer model.WriterID) (bool, error) {
	var shared bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM shared_works WHERE item_id=? AND peer_author=?)`, id, viewer).Scan(&shared)
	return shared, err
}
