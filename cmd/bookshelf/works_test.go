package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

const testFolder = "試作 1.0"
const firstDraft = "---\ntitle: 空の瓶\ncontest: 海辺\ntheme: 波の音\nseries: 浜辺通信\nsynopsis: 砂の上\n---\n　｜白波《しらなみ》が\n立つ。\n![海](海.png)"

// Exercise the wire protocol and the same signed identity boundary as production.
type workSite struct {
	t         *testing.T
	index     *catalog.Index
	root      string
	handler   http.Handler
	server    *httptest.Server
	assertion func(string) string
}

func startWorkSite(t *testing.T) *workSite {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git client")
	}
	root, books, dir := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(books, "kindle"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(books, "kindle", "book.epub"), fixtureEPUB(t, fixtureBook{title: "海"}), 0600); err != nil {
		t.Fatal(err)
	}
	idx, store, err := openStores(books, filepath.Join(dir, "index"), filepath.Join(dir, "reviews"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close(); _ = store.Close() })
	key, transport := testGated(t)
	const sa = "system:serviceaccount:test:"
	p, err := gatedProtection("github:owner=yuanying", sa+"relay", sa+"a=a,"+sa+"b=b", transport)
	if err != nil {
		t.Fatal(err)
	}
	shelf, err := openWorks(books, root, idx, store, p.authors, "a=筆名甲")
	if err != nil {
		t.Fatal(err)
	}
	h := shelfHandler(idx, store, p, "https://books.example/files", nil, shelf)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	return &workSite{t, idx, root, h, server, func(name string) string {
		sub := sa + name
		if name == "owner" {
			sub = "github:owner"
		}
		now := time.Now().Unix()
		return sign(key, assertionHeader, fmt.Sprintf(`{"iss":"https://auth.fraction.jp","sub":%q,"aud":"books.fraction.jp","iat":%d,"exp":%d}`, sub, now, now+60))
	}}
}

func pushDraft(t *testing.T, dir, remote, header, source string) string {
	t.Helper()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=test", "GIT_COMMITTER_NAME=test", "GIT_AUTHOR_EMAIL=test@example.org", "GIT_COMMITTER_EMAIL=test@example.org", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0="+header)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	folder := filepath.Join(dir, testFolder)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"本文.md": source, "覚え書き.md": "裏の筋書き", "海.png": picture.String()} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "draft")
	git("push", remote, "main")
	return git("rev-parse", "HEAD")
}

func (s *workSite) push(author, dir, source string) string {
	return pushDraft(s.t, dir, s.server.URL+"/git/"+author, "Gated-Assertion: "+s.assertion(author), source)
}

func (s *workSite) request(who, method, path, body string, status int) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	sub := who
	if path == "/mcp" {
		sub = "relay"
		r.Header.Set("Kutara-Room", "study")
		r.Header.Set("Kutara-Resident", who)
		r.Header.Set("Accept", "application/json, text/event-stream")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Gated-Assertion", s.assertion(sub))
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code != status {
		s.t.Fatalf("%s %s: %d %s", who, path, w.Code, w.Body)
	}
	return w
}

func (s *workSite) tool(author, name, args string) string {
	s.t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
	return s.request(author, "POST", "/mcp", body, 200).Body.String()
}

func (s *workSite) publish(author, commit string) {
	s.t.Helper()
	out := s.tool(author, "publish_work", fmt.Sprintf(`{"work":%q,"commit":%q}`, testFolder, commit))
	if !strings.Contains(out, `"version":`) {
		s.t.Fatal(out)
	}
}

func TestGitRejectsUnmappedSubjectsBeforeLookingUpTheRepository(t *testing.T) {
	s := startWorkSite(t)
	for _, path := range []string{"/git/a/info/refs", "/git/unknown/info/refs"} {
		s.request("other", "GET", path, "", 401)
	}
}

func TestPublishedTitleAndReviewCountReachTheAuthorForAcknowledgement(t *testing.T) {
	s := startWorkSite(t)
	s.publish("a", s.push("a", t.TempDir(), firstDraft))
	s.request("owner", "POST", "/api/works/works:a:"+url.PathEscape(testFolder)+"/reviews", `{"version":1,"body":"ひとこと"}`, 201)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "/notices/stream", nil)
	r.Header.Set("Gated-Assertion", s.assertion("a"))
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(cancelOnFlush{w, cancel}, r)
	_, payload, _ := strings.Cut(w.Body.String(), "data: ")
	var notice struct {
		ID    string
		Works []struct {
			Title   string
			Reviews int
		}
	}
	if w.Code != 200 || json.Unmarshal([]byte(payload), &notice) != nil || len(notice.Works) != 1 || notice.Works[0].Title != "空の瓶" || notice.Works[0].Reviews != 1 {
		t.Fatal(w.Code, w.Body)
	}
	s.request("a", "POST", "/notices/ack", fmt.Sprintf(`{"id":%q}`, notice.ID), 204)
}

func TestOnlyDeliveredVersionsReachTheShelf(t *testing.T) {
	s := startWorkSite(t)
	dir := t.TempDir()
	commit := s.push("a", dir, firstDraft)
	id := "works:a:" + testFolder
	path := "/files/items/" + url.PathEscape(id)
	preview := "/files/previews/" + commit + "/" + url.PathEscape(testFolder) + ".html"
	s.request("owner", "GET", path+".txt", "", 404)
	s.request("owner", "GET", preview, "", 404)
	html := s.request("a", "GET", preview, "", 200)
	if !strings.Contains(html.Header().Get("Content-Security-Policy"), "script-src 'none'") || !strings.Contains(html.Body.String(), "白波") {
		t.Fatal("unsafe or empty preview")
	}
	s.publish("a", commit)
	for _, route := range []string{"/api/search?query=" + url.QueryEscape("浜辺通信"), "/api/items/" + url.PathEscape(id)} {
		out := s.request("owner", "GET", route, "", 200).Body.String()
		if !strings.Contains(out, path+".epub") || strings.Contains(out, "筋書き") {
			t.Fatal(out)
		}
	}
	epub := s.request("owner", "GET", path+".epub", "", 200).Body.Bytes()
	z, err := zip.NewReader(bytes.NewReader(epub), int64(len(epub)))
	if err != nil {
		t.Fatal(err)
	}
	notes, err := z.Open("notes.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(notes)
	_ = notes.Close()
	if err != nil || !bytes.Contains(data, []byte("裏の筋書き")) {
		t.Fatal("missing notes")
	}
	for _, route := range []string{path + "/images/1", "/api/items/" + url.PathEscape(id) + "/cover?w=160"} {
		w := s.request("owner", "GET", route, "", 200)
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") != "sandbox" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(w.Header())
		}
	}
	second := s.push("a", dir, "---\ntitle: 書き直し\n---\n凪")
	txt := s.request("owner", "GET", path+".txt", "", 200).Body.String()
	if !strings.Contains(txt, "白波") || !strings.Contains(txt, path+"/images/1") || strings.Contains(txt, "筋書き") {
		t.Fatal(txt)
	}
	s.publish("a", second)
	versions := "/api/works/" + url.PathEscape(id) + "/versions"
	out := s.request("owner", "GET", versions, "", 200).Body.String()
	if strings.Count(out, `"published_at":`) != 2 || strings.Contains(out, commit) || strings.Contains(out, second) {
		t.Fatal(out)
	}
	if got := s.request("owner", "GET", path+".txt", "", 200).Body.String(); !strings.Contains(got, "凪") {
		t.Fatal(got)
	}
	if got := s.request("owner", "GET", path+".txt?version=1", "", 200).Body.String(); !strings.Contains(got, "白波") || !strings.Contains(got, path+"/images/1?version=1") {
		t.Fatal(got)
	}
	s.request("owner", "GET", path+".epub?version=3", "", 404)
	if out := s.tool("a", "list_works", `{}`); !strings.Contains(out, commit) || !strings.Contains(out, second) || !strings.Contains(out, "https://books.example/git/a") {
		t.Fatal(out)
	}
	args := fmt.Sprintf(`{"work":%q}`, testFolder)
	s.tool("a", "withdraw_work", args)
	s.request("owner", "GET", versions, "", 404)
	s.request("owner", "GET", path+".epub?version=1", "", 404)
	s.request("a", "GET", path+".epub?version=1", "", 200)
	s.tool("a", "republish_work", args)
	s.request("owner", "GET", path+".epub", "", 200)
}

func TestPublicationReportsSourceLinesBeforeChangingVisibility(t *testing.T) {
	s := startWorkSite(t)
	dir := t.TempDir()
	bad := s.push("a", dir, "---\ntitle: 試作\n---\n![海](missing.png)")
	out := s.tool("a", "publish_work", fmt.Sprintf(`{"work":%q,"commit":%q}`, testFolder, bad))
	if !strings.Contains(out, "本文.md:4") {
		t.Fatal(out)
	}
	preview := s.request("a", "GET", "/files/previews/"+bad+"/"+url.PathEscape(testFolder)+".html", "", 200)
	if !strings.Contains(preview.Body.String(), "本文.md:4") {
		t.Fatal(preview.Body)
	}
	s.request("owner", "GET", "/files/items/works:a:"+url.PathEscape(testFolder)+".epub", "", 404)
	good := s.push("a", dir, firstDraft+"\n**字**")
	out = s.tool("a", "publish_work", fmt.Sprintf(`{"work":%q,"commit":%q}`, testFolder, good))
	if !strings.Contains(out, "本文.md:11") || !strings.Contains(out, `"version":1`) {
		t.Fatal(out)
	}
}

func TestOnlyTheConfirmedContestOpensContentAndRepliesNotScores(t *testing.T) {
	s := startWorkSite(t)
	s.publish("a", s.push("a", t.TempDir(), firstDraft))
	s.publish("b", s.push("b", t.TempDir(), firstDraft))
	id := "works:a:" + testFolder
	path := "/api/works/" + url.PathEscape(id)
	file := "/files/items/" + url.PathEscape(id)
	var review model.WorkReview
	w := s.request("owner", "POST", path+"/reviews", `{"version":1,"quote":"白波が 立つ。","position":"p","body":"よかった"}`, 201)
	if err := json.Unmarshal(w.Body.Bytes(), &review); err != nil {
		t.Fatal(err)
	}
	s.request("owner", "POST", path+"/reviews", `{"version":1,"quote":"裏の筋書き","position":"p","body":"感想"}`, 404)
	s.request("owner", "PUT", path+"/scores/1", `{"score":73}`, 204)
	s.tool("a", "reply_review", fmt.Sprintf(`{"item_id":%q,"review_id":%q,"body":"ありがとう"}`, id, review.ID))
	args := fmt.Sprintf(`{"item_id":%q}`, id)
	for _, who := range []string{"b", "other"} {
		for _, suffix := range []string{".epub", ".txt", "/images/1", ".epub?version=1"} {
			s.request(who, "GET", file+suffix, "", 404)
		}
		for name, input := range map[string]string{"get_item": fmt.Sprintf(`{"id":%q}`, id), "get_text": fmt.Sprintf(`{"id":%q}`, id), "list_work_reviews": args} {
			out := s.tool(who, name, input)
			if !strings.Contains(out, "見つかりません") {
				t.Fatal(out)
			}
		}
		if out := s.tool(who, "search", `{"author":"筆名甲"}`); strings.Contains(out, "空の瓶") {
			t.Fatal(out)
		}
	}
	if out := s.request("owner", "GET", "/api/reviews", "", 200).Body.String(); !strings.Contains(out, "よかった") {
		t.Fatal(out)
	}
	const contests = "/api/contests"
	s.request("a", "GET", contests, "", 401)
	if out := s.request("owner", "GET", contests, "", 200).Body.String(); !strings.Contains(out, `"shared":false`) {
		t.Fatal(out)
	}
	input := fmt.Sprintf(`{"contest":"海辺","ids":[%q,%q]}`, id, "works:b:"+testFolder)
	work := fmt.Sprintf(`{"work":%q}`, testFolder)
	s.tool("a", "withdraw_work", work)
	s.request("owner", "POST", contests, input, 409)
	if out := s.request("owner", "GET", "/api/reviews", "", 200).Body.String(); strings.Contains(out, "よかった") {
		t.Fatal(out)
	}
	s.tool("a", "republish_work", work)
	s.request("owner", "POST", contests, input, 204)
	if out := s.request("owner", "GET", contests, "", 200).Body.String(); !strings.Contains(out, `"shared":true`) {
		t.Fatal(out)
	}
	if out := s.tool("b", "list_work_reviews", args); !strings.Contains(out, "ありがとう") || strings.Contains(out, "scores") {
		t.Fatal(out)
	}
	if out := s.tool("b", "get_text", fmt.Sprintf(`{"id":%q}`, id)); !strings.Contains(out, "白波") {
		t.Fatal(out)
	}
	s.request("other", "GET", file+".txt", "", 404)
}

func TestOneUnreadableWorkDoesNotHideAnotherHandoff(t *testing.T) {
	s := startWorkSite(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "other"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other", "本文.md"), []byte("---\ntitle: 二作目\n---\n夜"), 0600); err != nil {
		t.Fatal(err)
	}
	commit := s.push("a", dir, firstDraft)
	s.publish("a", commit)
	out := s.tool("a", "publish_work", fmt.Sprintf(`{"work":"other","commit":%q}`, commit))
	if !strings.Contains(out, `"version":1`) {
		t.Fatal(out)
	}
	// The refs and the other folder are intact, but one manuscript has lost a blob.
	blob, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD:other/本文.md").Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(blob))
	if err := os.Remove(filepath.Join(s.root, "a.git", "objects", id[:2], id[2:])); err != nil {
		t.Fatal(err)
	}
	s.request("owner", "POST", "/api/scan", "", 200)
	s.request("owner", "GET", "/files/items/works:a:"+url.PathEscape(testFolder)+".epub", "", 200)
	s.request("a", "GET", "/files/items/works:a:other.epub", "", 404)
	if _, err := s.index.Works.Lookup(t.Context(), "works:a:other"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("broken work: %v", err)
	}
	if _, err := s.index.Works.Lookup(t.Context(), "works:a:absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing work: %v", err)
	}
	if out := s.request("owner", "GET", "/api/search", "", 200).Body.String(); !strings.Contains(out, "works_error") || !strings.Contains(out, "other") {
		t.Fatal(out)
	}
	if out := s.tool("a", "list_works", `{}`); !strings.Contains(out, `"hidden":true`) || !strings.Contains(out, "other") || !strings.Contains(out, commit) {
		t.Fatal(out)
	}
}

func TestDisplayNameIsNotTheAuthorIdentity(t *testing.T) {
	s := startWorkSite(t)
	commit := s.push("a", t.TempDir(), firstDraft)
	s.publish("a", commit)
	s.publish("b", s.push("b", t.TempDir(), firstDraft))
	id := "works:a:" + url.PathEscape(testFolder)
	for _, path := range []string{"/api/items/" + id, "/api/items/" + id + "/cover", "/api/contests"} {
		if out := s.request("owner", "GET", path, "", 200).Body.String(); !strings.Contains(out, "筆名甲") {
			t.Fatal(out)
		}
	}
	if out := s.request("a", "GET", "/files/previews/"+commit+"/"+url.PathEscape(testFolder)+".html", "", 200).Body.String(); !strings.Contains(out, "筆名甲") {
		t.Fatal(out)
	}
	s.request("owner", "POST", "/api/scan", "", 200)
	s.request("owner", "GET", "/api/items/"+id, "", 200)
}

func TestWorksCannotWriteThroughASymlinkIntoBooks(t *testing.T) {
	books := t.TempDir()
	root := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(books, root); err != nil {
		t.Fatal(err)
	}
	if _, err := openWorks(books, root, nil, nil, nil, ""); err == nil {
		t.Fatal("allowed works inside books")
	}
}

func TestRescanIsolatesAnUnreadableRepository(t *testing.T) {
	s := startWorkSite(t)
	for _, author := range []string{"a", "b"} {
		s.publish(author, s.push(author, t.TempDir(), firstDraft))
	}
	if err := os.Remove(filepath.Join(s.root, "a.git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	s.request("owner", "POST", "/api/scan", "", 200)
	if _, err := s.index.Works.Lookup(t.Context(), "works:a:"+testFolder); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unavailable repository: %v", err)
	}
	for _, who := range []string{"a", "owner"} {
		s.request(who, "GET", "/files/items/works:a:"+url.PathEscape(testFolder)+".epub", "", 404)
	}
	out := s.request("owner", "GET", "/api/search", "", 200).Body.String()
	if !strings.Contains(out, "works_error") || !strings.Contains(out, "works:b:") || !strings.Contains(out, "kindle:") {
		t.Fatal(out)
	}
	out = s.request("owner", "GET", "/api/authors?collection=works", "", 200).Body.String()
	if !strings.Contains(out, `"name":"b"`) || strings.Contains(out, `"name":"筆名甲"`) {
		t.Fatal(out)
	}
}
