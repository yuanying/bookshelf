package study

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
	"github.com/yuanying/bookshelf/internal/text"
)

func NewHandler(idx *catalog.Index, store *reviews.Store, audience, subject string) (http.Handler, error) {
	reviewer, err := inCluster(audience, subject)
	if err != nil {
		return nil, err
	}
	return reviewer.handler(idx, store), nil
}

func (v *tokenReviewer) handler(idx *catalog.Index, store *reviews.Store) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "bookshelf", Version: "1"}, nil)
	addTool(s, "search", "題・著者・あらすじ・タグを query で検索する。collection は kindle、tech、comics、narou、yukkuri。author は完全一致、date_from と date_to は日本時間の YYYY-MM-DD、min_rating は good 数の下限。sort は relevance、date、rating。limit は既定 20 件、最大 100 件。続きは同じ条件の cursor に next_cursor を渡す。files の path は /books からの相対パス。", idx.Search)
	addTool(s, "get_item", "search の id から本の詳細、あらすじ、目次、原本の情報を取得する。", func(ctx context.Context, in itemInput) (model.Item, error) {
		return idx.GetItem(ctx, in.ID)
	})
	addTool(s, "get_text", "本の id を指定して EPUB・narou・yukkuri の本文を平文で読む。複数の yukkuri SS をまとめるときだけ id の代わりに search と同じ検索条件を指定する（最大 500 件）。同じ条件の cursor に next_cursor を渡し、next_cursor が無くなるまで呼ぶ。各ページの text を順につなぎ、UTF-8 ファイルに保存して grep する。", func(ctx context.Context, in textInput) (text.Page, error) {
		hasFilters := in.SearchParams != (catalog.SearchParams{Cursor: in.Cursor})
		switch {
		case in.ID != "" && !hasFilters:
			return text.Item(ctx, idx, in.ID, in.Cursor)
		case in.ID == "" && hasFilters:
			return text.Search(ctx, idx, in.SearchParams)
		default:
			return text.Page{}, errTextSelector
		}
	})
	addTool(s, "list_reviews", "item_id で本ごとに、または writer_id で書き手ごとに感想を新しい順に読む。どちらか一つを指定する。", func(ctx context.Context, in listInput) (reviewList, error) {
		switch {
		case in.ItemID != "" && in.WriterID == "":
			entries, err := store.ByItem(ctx, in.ItemID)
			return reviewList{entries}, err
		case in.WriterID != "" && in.ItemID == "":
			entries, err := store.ByWriter(ctx, in.WriterID)
			return reviewList{entries}, err
		default:
			return reviewList{}, errReviewFilter
		}
	})
	addTool(s, "write_review", "item_id の本に自分の感想を body で保存する（空白以外を含む 64 KiB 以内）。以前の自分の感想は上書きされる。本棚の全員が読める。", func(ctx context.Context, in writeInput) (model.Review, error) {
		return store.Put(ctx, in.ItemID, in.Body)
	})
	addTool(s, "delete_review", "item_id の本から自分の感想だけを削除する。", func(ctx context.Context, in deleteInput) (deleteInput, error) {
		return in, store.Delete(ctx, in.ItemID)
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.Handle("/mcp", http.MaxBytesHandler(h, 1<<20))
	return v.protect(mux)
}

type itemInput struct {
	ID model.ItemID `json:"id"`
}
type textInput struct {
	ID model.ItemID `json:"id,omitempty"`
	catalog.SearchParams
}
type listInput struct {
	ItemID   model.ItemID   `json:"item_id,omitempty"`
	WriterID model.WriterID `json:"writer_id,omitempty"`
}
type reviewList struct {
	Reviews []reviews.Entry `json:"reviews"`
}
type writeInput struct {
	ItemID model.ItemID `json:"item_id"`
	Body   string       `json:"body"`
}
type deleteInput struct {
	ItemID model.ItemID `json:"item_id"`
}

var residentID = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]{0,63}$`)
var errReviewFilter = errors.New("item_id と writer_id のどちらか一つを指定してください")
var errTextSelector = errors.New("本の id か yukkuri の検索条件のどちらか一つを指定してください")

func addTool[In, Out any](s *mcp.Server, name, description string, run func(context.Context, In) (Out, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		residents := req.Extra.Header.Values("Kutara-Resident")
		rooms := req.Extra.Header.Values("Kutara-Room")
		if len(rooms) != 1 || rooms[0] != "study" || len(residents) != 1 || !residentID.MatchString(residents[0]) || residents[0] == "yuanying" {
			return nil, zero, errors.New("書斎の住人だけが本棚を使えます")
		}
		out, err := run(reviews.WithWriter(ctx, model.WriterID(residents[0])), in)
		return nil, out, toolError(err)
	})
}

func toolError(err error) error {
	switch err {
	case nil, catalog.ErrInvalidSearch, catalog.ErrTooManyStories, text.ErrInvalidCursor, text.ErrUnsupported, reviews.ErrInvalidBody, errReviewFilter, errTextSelector:
		return err
	}
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("本または原本が見つかりません")
	}
	return errors.New("本棚の処理に失敗しました")
}
