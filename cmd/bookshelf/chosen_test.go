package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/model"
)

func TestRejectReaderDirectoryWithAmbiguousIdentityOrName(t *testing.T) {
	const sa = "system:serviceaccount:test:"
	for _, mapping := range []string{sa + "other=a=甲", sa + "one=a=甲," + sa + "two=b=甲", sa + "one=a=甲," + sa + "two=b=", sa + "one=a=甲," + sa + "relay=b=乙", sa + "one=a=甲," + sa + "two=a=乙", sa + "one=a=甲," + sa + "two=yuanying=乙"} {
		if _, err := gatedProtection("", sa+"relay", sa+"one=a", nil, mapping); err == nil {
			t.Errorf("accepted %s", mapping)
		}
	}
}

func TestChoosingReadersWithoutDirectoryExplainsMissingSetting(t *testing.T) {
	s := startWorkSite(t)
	if out := s.tool("a", "open_work", `{"work":"example","audience":"chosen","readers":["b"]}`); !strings.Contains(out, "未設定") {
		t.Fatal(out)
	}
}

func (s *workSite) confirm(author, tool, args, name string) string {
	s.t.Helper()
	out := s.tool(author, tool, args)
	var resp struct {
		Result struct {
			Data struct {
				Confirm string `json:"confirm"`
			} `json:"structuredContent"`
		}
	}
	if json.Unmarshal([]byte(out), &resp) != nil || resp.Result.Data.Confirm == "" || !strings.Contains(out, name) || !strings.Contains(out, "外せません") || !strings.Contains(out, "今後の版も読めます") {
		s.t.Fatal(out)
	}
	return strings.TrimSuffix(args, "}") + fmt.Sprintf(`,"confirm":%q}`, resp.Result.Data.Confirm)
}

func TestChosenReadersStartAtTheirOwnEditionAndNeverInheritEarlierFeedback(t *testing.T) {
	s := workSiteWithReaders(t, true)
	dir := t.TempDir()
	id := "works:a:" + testFolder
	path := "/api/works/" + url.PathEscape(id) + "/reviews"
	file := "/files/items/" + url.PathEscape(id)
	work := fmt.Sprintf(`{"work":%q}`, testFolder)
	item := fmt.Sprintf(`{"item_id":%q}`, id)
	first := s.push("a", dir, firstDraft)
	publish := func(commit, readers string) string {
		return fmt.Sprintf(`{"work":%q,"commit":%q,"audience":"chosen","readers":%s}`, testFolder, commit, readers)
	}
	confirm := func(tool, args, name string) string { return s.confirm("a", tool, args, name) }
	for _, bad := range []string{`[]`, `["unknown"]`, `["a"]`, `["b","b"]`} {
		if out := s.tool("a", "publish_work", publish(first, bad)); !strings.Contains(out, `"isError":true`) {
			t.Fatal(out)
		}
	}
	args := confirm("publish_work", publish(first, `["b"]`), "乙")
	s.request("owner", "GET", file+".txt", "", 404)
	if out := s.tool("a", "publish_work", args); !strings.Contains(out, `"version":1`) {
		t.Fatal(out)
	}
	add := fmt.Sprintf(`{"work":%q,"audience":"chosen","readers":["c"]}`, testFolder)
	stale := confirm("open_work", add, "丙")
	second := s.push("a", dir, firstDraft+"\n改稿")
	if out := s.tool("a", "publish_work", publish(second, `["b"]`)); !strings.Contains(out, `"version":2`) {
		t.Fatal(out)
	}
	if out := s.tool("a", "open_work", stale); !strings.Contains(out, `"isError":true`) {
		t.Fatal(out)
	}
	s.request("third", "GET", file+".txt", "", 404)
	before := `{"version":2,"audience":"chosen","readers":["b"],"body":"先の感想"}`
	var r model.WorkReview
	if err := json.Unmarshal(s.request("owner", "POST", path, before, 201).Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if out := s.tool("a", "open_work", confirm("open_work", add, "丙")); !strings.Contains(out, `"version":2`) {
		t.Fatal(out)
	}
	s.request("owner", "POST", path, before, 409)
	s.request("owner", "PUT", path+"/"+r.ID, `{"body":"先の修正"}`, 204)
	s.tool("a", "reply_review", fmt.Sprintf(`{"item_id":%q,"review_id":%q,"body":"後の返事"}`, id, r.ID))
	s.request("owner", "POST", path, `{"version":2,"audience":"chosen","readers":["b","c"],"body":"後の感想"}`, 201)
	s.request("owner", "POST", path, `{"version":2,"audience":"chosen","readers":["b","c"],"author_only":true,"body":"内緒"}`, 201)
	third := s.push("a", dir, firstDraft+"\n最終")
	if out := s.tool("a", "publish_work", publish(third, `["c"]`)); !strings.Contains(out, `"isError":true`) {
		t.Fatal(out)
	}
	if out := s.tool("a", "publish_work", publish(third, `["c","b"]`)); !strings.Contains(out, `"version":3`) {
		t.Fatal(out)
	}
	s.shelf.Scan()
	if out := s.tool("a", "list_works", "{}"); !strings.Contains(out, "丙") || !strings.Contains(out, `"first_version":2`) {
		t.Fatal(out)
	}
	for who, start := range map[string]int{"owner": 1, "a": 1, "b": 1, "third": 2, "other": 4, "unknown": 4, "relay": 4} {
		for v := 1; v <= 3; v++ {
			status := 404
			if v >= start {
				status = 200
			}
			for _, suffix := range []string{".epub", ".txt", "/cover", "/images/1"} {
				s.request(who, "GET", fmt.Sprintf("%s%s?version=%d", file, suffix, v), "", status)
			}
		}
	}
	for _, who := range []string{"b", "c", "other"} {
		visible := who != "other"
		for tool, want := range map[string]string{"get_item": "空の瓶", "get_text": "最終", "search": "空の瓶", "list_reviews": "後の感想", "list_work_reviews": "後の感想"} {
			args := fmt.Sprintf(`{"id":%q}`, id)
			if tool == "search" {
				args = `{"collection":"works","limit":1}`
			} else if strings.HasPrefix(tool, "list") {
				args = item
			}
			out := s.tool(who, tool, args)
			if strings.Contains(out, want) != visible || strings.Contains(out, "内緒") || strings.Contains(out, "乙") || strings.Contains(out, "丙") || strings.Contains(out, `"readers"`) {
				t.Errorf("%s %s: %s", who, tool, out)
			}
			if tool == "list_work_reviews" && (strings.Contains(out, "先の修正") != (who == "b") || strings.Contains(out, "後の返事") != (who == "b")) {
				t.Error(out)
			}
		}
		authors, err := s.index.Authors(workReader(t, model.WriterID(who)), model.CollectionWorks)
		if err != nil || (len(authors) > 0) != visible {
			t.Error(authors, err)
		}
	}
	s.tool("a", "withdraw_work", work)
	for _, who := range []string{"owner", "b", "third"} {
		s.request(who, "GET", file+".txt", "", 404)
	}
	if out := s.tool("a", "list_work_reviews", item); !strings.Contains(out, "内緒") {
		t.Fatal(out)
	}
	s.tool("a", "republish_work", work)
	s.request("third", "GET", file+".txt?version=1", "", 404)
	s.request("third", "GET", file+".txt?version=2", "", 200)
	s.tool("a", "open_work", confirm("open_work", fmt.Sprintf(`{"work":%q,"audience":"house"}`, testFolder), "家の全員"))
	s.request("unknown", "GET", file+".txt", "", 200)
	s.request("unknown", "GET", file+".txt?version=2", "", 404)
	if out := s.tool("c", "list_work_reviews", item); !strings.Contains(out, "後の感想") || strings.Contains(out, "先の修正") {
		t.Fatal(out)
	}
}
