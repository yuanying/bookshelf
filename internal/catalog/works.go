package catalog

import (
	"context"

	"github.com/yuanying/bookshelf/internal/model"
)

// ReplaceWorks reconciles just one repository. Serialize the short write with
// the NFS scan, but never hold a database transaction while reading git.
func (idx *Index) ReplaceWorks(author model.WriterID, items []model.Item) error {
	idx.scanning.Lock()
	defer idx.scanning.Unlock()
	ctx := context.Background()
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	prefix := "works:" + string(author) + ":"
	if _, err = tx.ExecContext(ctx, `DELETE FROM items WHERE collection='works' AND substr(id,1,?)=?`, len(prefix), prefix); err != nil {
		return err
	}
	s := scan{ctx: ctx, tx: tx, stats: Stats{Counts: make(map[model.Collection]int)}}
	for _, item := range items {
		if err := s.add(item, "", nil); err != nil {
			return err
		}
	}
	return tx.Commit()
}
