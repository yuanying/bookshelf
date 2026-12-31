package works

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/manuscript"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/workgit"
)

var (
	ErrNoReaders    = errors.New("住人の対応表が未設定です。管理者に設定を依頼してください")
	ErrReaders      = errors.New("chosen のときだけ readers に作者以外の登録済み住人 ID を重複なく一人以上指定してください")
	ErrStale        = errors.New("確認した内容が変わりました。confirm を外して確認し直してください")
	errPreview      = errors.New("confirmation required")
	confirmationKey = []byte(rand.Text())
)

type Delivery struct {
	Version workgit.Version
	Issues  []string
	Confirm string
	Prompt  string
}

func (s *Shelf) Deliver(ctx context.Context, folder, commit string, scope model.Audience, ids []model.WriterID, confirm string, opening bool) (Delivery, error) {
	var out Delivery
	author := audience.Viewer(ctx)
	names := s.index.Works.Readers
	if scope == model.Chosen && len(names) == 0 {
		return out, ErrNoReaders
	}
	if (scope == model.Chosen) != (len(ids) > 0) {
		return out, ErrReaders
	}
	ids = slices.Sorted(slices.Values(ids))
	for i, id := range ids {
		if names[id] == "" || id == author || i > 0 && id == ids[i-1] {
			return out, ErrReaders
		}
	}
	choice := workgit.Choice{IDs: ids, Check: func(last workgit.Version, added []model.WriterID) error {
		opensHouse := scope == model.House && last.Audience != model.House
		if len(added) == 0 && !opensHouse {
			if confirm != "" {
				return ErrStale
			}
			return nil
		}
		var labels []string
		for _, id := range added {
			labels = append(labels, names[id]+"（"+string(id)+"）")
		}
		if scope == model.House {
			labels = []string{"家の全員"}
		}
		out.Prompt = strings.Join(labels, "・") + "に広げます。後から外せません。今後の版も読めます。まだ変更していません。確認後、同じ引数に返された confirm を加えてください。"
		mac := hmac.New(sha256.New, confirmationKey)
		if err := json.NewEncoder(mac).Encode([]any{author, folder, commit, scope, opening, ids, labels, last, last.Readers}); err != nil {
			return err
		}
		token := hex.EncodeToString(mac.Sum(nil))
		if confirm == "" {
			out.Confirm = token
			return errPreview
		}
		if !hmac.Equal([]byte(confirm), []byte(token)) {
			return ErrStale
		}
		out.Prompt = ""
		return nil
	}}
	err := s.change(ctx, func(a string) error {
		var validate func(fs.FS) error
		if opening {
			if _, _, _, err := s.find(ID(author, folder)); err != nil {
				return err
			}
		} else {
			if commit == "" {
				return ErrSource
			}
			if err := s.acquire(ctx); err != nil {
				return err
			}
			defer s.release()
			validate = func(files fs.FS) error {
				result, err := manuscript.Render(files, manuscript.Info{Author: s.name(author), Published: time.Now()})
				if err != nil {
					return err
				}
				out.Issues = Issues(result)
				if !result.Publishable() {
					return ErrInvalid
				}
				return nil
			}
		}
		var err error
		out.Version, err = s.Git.Deliver(a, folder, commit, scope, choice, validate)
		switch err {
		case nil, ErrInvalid, workgit.ErrNarrow, ErrStale, errPreview:
			return err
		}
		if opening {
			return err
		}
		return ErrSource
	})
	if errors.Is(err, errPreview) {
		return out, nil
	}
	return out, err
}
