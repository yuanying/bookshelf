package study

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/reviews"
)

type relayHeaders http.Header

func (headers relayHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for name, values := range headers {
		r.Header[name] = values
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestStudyTools(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	const dir = "narou/小説データ/S/42 Book/"
	const id = "narou:S:42"
	body := strings.Repeat("波", 350000)
	for name, content := range map[string]string{
		"narou/小説データ/S/43 Two/toc.yaml":   "subtitles: []",
		"narou/小説データ/S/43 Two/[雲] 二.mobi": "mobi",
		"narou/.narou/database.yaml":      "1: {sitename: S, file_title: 42 Book, title: 海, author: 空}\n2: {sitename: S, file_title: 43 Two, title: 二, author: 雲}",
		dir + "toc.yaml":                  `subtitles: [{index: 1, subtitle: 朝}]`,
		dir + "本文/1 朝.yaml":               `element: {body: '<img src="https://123.mitemin.net/userpageimage/viewimage/icode/12/"/>` + body + `<img src="挿絵/end.png"/>'}`,
		dir + "挿絵/i12.jpg":                "first",
		dir + "挿絵/end.png":                "last",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := catalog.Open(root, filepath.Join(data, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()
	if _, err := idx.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	store, err := reviews.Open(root, filepath.Join(data, "reviews.db"), idx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	srv := httptest.NewServer(NewHandler(idx, store, "https://books.example/files", nil))
	defer srv.Close()
	connect := func(headers relayHeaders) *mcp.ClientSession {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: "relay", Version: "1"}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: headers}, DisableStandaloneSSE: true,
		}, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	anonymous := connect(nil)
	mana := connect(relayHeaders{"Kutara-Resident": {"mana"}, "Kutara-Room": {"study"}})
	ritsu := connect(relayHeaders{"Kutara-Resident": {"ritsuko"}, "Kutara-Room": {"study"}})
	t.Run("relay can list but not use tools without a resident", func(t *testing.T) {
		if _, err := anonymous.ListTools(ctx, nil); err != nil {
			t.Fatal(err)
		}
		result, err := anonymous.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{}})
		if err != nil || !result.IsError {
			t.Fatalf("anonymous search: %v, %v", result, err)
		}
	})
	t.Run("invalid or ambiguous identity cannot write", func(t *testing.T) {
		for _, h := range []relayHeaders{
			{"Kutara-Resident": {""}, "Kutara-Room": {"study"}},
			{"Kutara-Resident": {"yuanying"}, "Kutara-Room": {"study"}},
			{"Kutara-Resident": {"mana/other"}, "Kutara-Room": {"study"}},
			{"Kutara-Resident": {"mana", "ritsuko"}, "Kutara-Room": {"study"}},
			{"Kutara-Resident": {"mana"}, "Kutara-Room": {"workroom"}},
		} {
			result, err := connect(h).CallTool(ctx, &mcp.CallToolParams{Name: "write_review", Arguments: map[string]any{"item_id": id, "body": "感想"}})
			if err != nil || !result.IsError {
				t.Fatalf("%v: %v, %v", h, result, err)
			}
		}
	})
	t.Run("search results lead to details even without a downloadable file", func(t *testing.T) {
		page := call(t, mana, "search", map[string]any{"collection": "narou", "author": "空"})
		items := page["items"].([]any)
		if len(items) != 1 {
			t.Fatal(page)
		}
		item := call(t, mana, "get_item", map[string]any{"id": items[0].(map[string]any)["id"]})
		if item["title"] != "海" {
			t.Fatal(item)
		}
	})
	t.Run("search and detail expose the original URL without its storage path", func(t *testing.T) {
		page := call(t, mana, "search", map[string]any{"author": "雲"})
		hit := page["items"].([]any)[0].(map[string]any)
		detail := call(t, mana, "get_item", map[string]any{"id": hit["id"]})
		for _, book := range []map[string]any{hit, detail} {
			files, ok := book["files"].([]any)
			if !ok || len(files) != 2 {
				t.Fatal(book)
			}
			plain := files[1].(map[string]any)
			if plain["format"] != "txt" || plain["url"] != "https://books.example/files/items/narou:S:43.txt" {
				t.Fatal(plain)
			}
			file := files[0].(map[string]any)
			if len(file) != 2 || file["url"] != "https://books.example/files/items/narou:S:43.mobi" || file["format"] != "mobi" {
				t.Fatal(file)
			}
		}
	})
	t.Run("bundle links reject invalid selections before download", func(t *testing.T) {
		for _, args := range []map[string]any{
			{"collection": "kindle"},
			{"collection": "yukkuri", "date_from": "2026-02-30"},
			{"collection": "yukkuri", "rank_from": 3, "rank_to": 2},
			{"collection": "yukkuri", "limit": 501},
			{"collection": "yukkuri", "limit": 0},
			{"collection": "yukkuri", "cursor": ""},
			{"collection": "yukkuri", "rank_from": 1, "rank_to": 3, "limit": 1},
		} {
			result, err := mana.CallTool(ctx, &mcp.CallToolParams{Name: "bundle_url", Arguments: args})
			if err != nil || !result.IsError {
				t.Fatalf("%v: %v, %v", args, result, err)
			}
		}
	})
	t.Run("bundle URL encodes filters without requiring matching stories", func(t *testing.T) {
		out := call(t, mana, "bundle_url", map[string]any{"collection": "yukkuri", "author": "A & B", "rank_from": 3, "rank_to": 5})
		if out["url"] != "https://books.example/files/bundle.epub?author=A+%26+B&collection=yukkuri&rank_from=3&rank_to=5" {
			t.Fatal(out)
		}
	})
	t.Run("get_text pages rejoin the selected book", func(t *testing.T) {
		first := call(t, mana, "get_text", map[string]any{"id": id})
		cursor, ok := first["next_cursor"].(string)
		if !ok || cursor == "" {
			t.Fatal("missing text cursor")
		}
		last := call(t, mana, "get_text", map[string]any{"id": id, "cursor": cursor})
		if last["next_cursor"] != nil || first["text"].(string)+last["text"].(string) != "# 朝\n［挿絵 1: https://books.example/files/items/narou:S:42/images/1］\n"+body+"\n［挿絵 2: https://books.example/files/items/narou:S:42/images/2］\n" {
			t.Fatal("pages did not rejoin")
		}
	})
	t.Run("review belongs to the resident even after another resident deletes theirs", func(t *testing.T) {
		call(t, mana, "write_review", map[string]any{"item_id": id, "body": "波の話"})
		call(t, ritsu, "delete_review", map[string]any{"item_id": id})
		list := call(t, ritsu, "list_reviews", map[string]any{"item_id": id})
		entries := list["reviews"].([]any)
		if len(entries) != 1 || entries[0].(map[string]any)["writer_id"] != "mana" || entries[0].(map[string]any)["body"] != "波の話" {
			t.Fatal(list)
		}
		call(t, mana, "delete_review", map[string]any{"item_id": id})
		if got := call(t, mana, "list_reviews", map[string]any{"writer_id": "mana"}); len(got["reviews"].([]any)) != 0 {
			t.Fatal(got)
		}
	})
	t.Run("writer cannot be supplied as a tool argument", func(t *testing.T) {
		result, err := mana.CallTool(ctx, &mcp.CallToolParams{Name: "write_review", Arguments: map[string]any{"item_id": id, "body": "感想", "writer_id": "ritsuko"}})
		if err != nil || !result.IsError {
			t.Fatalf("forged writer: %v, %v", result, err)
		}
	})
}

func call(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("%s: %s", name, result.Content[0].(*mcp.TextContent).Text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
