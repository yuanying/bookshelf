package workgit_test

import (
	"bytes"
	"errors"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/workgit"
)

type client struct {
	t                 *testing.T
	dir, remote, bare string
	store             *workgit.Store
}

// Only the interoperability tests need the git executable (absent in minimal images).
func setup(t *testing.T, limits workgit.Limits) *client {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git client")
	}
	root := t.TempDir()
	s := workgit.New(root, limits)
	server := httptest.NewServer(s.Handler(func(r *http.Request) string { return r.Header.Get("X-Test-Author") }))
	t.Cleanup(server.Close)
	c := &client{t, t.TempDir(), server.URL + "/git/alice", filepath.Join(root, "alice.git"), s}
	c.git("init", "-b", "main")
	c.commit([]byte("first"))
	c.git("push", c.remote, "main")
	return c
}

func (c *client) run(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = c.dir
	cmd.Env = append(os.Environ(),
		"HOME="+c.dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=test", "GIT_COMMITTER_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.org", "GIT_COMMITTER_EMAIL=test@example.org",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=X-Test-Author: alice",
	)
	b, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

func (c *client) git(args ...string) string {
	c.t.Helper()
	out, err := c.run(args...)
	if err != nil {
		c.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return out
}

func (c *client) commit(data []byte) string {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Join(c.dir, "story"), 0755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "story", "本文.md"), data, 0644); err != nil {
		c.t.Fatal(err)
	}
	c.git("add", "story")
	c.git("commit", "-m", "draft")
	return c.git("rev-parse", "HEAD")
}

func TestChunkedPushAndClone(t *testing.T) {
	c := setup(t, workgit.Limits{})
	data := make([]byte, 1200000)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range data {
		data[i] = byte(rng.Uint64())
	}
	c.commit(data)
	c.git("push", c.remote, "main")
	dst := t.TempDir()
	c.git("clone", c.remote+".git", dst)
	got, err := os.ReadFile(filepath.Join(dst, "story", "本文.md"))
	if err != nil || !bytes.Equal(data, got) {
		t.Fatalf("cloned %d bytes: %v", len(got), err)
	}
}

func TestPushReconstructsSimilarBlobsInOnePack(t *testing.T) {
	c := setup(t, workgit.Limits{})
	data := bytes.Repeat([]byte("a draft line\n"), 1000)
	c.commit(data)
	data[0] = 'A'
	id := c.commit(data)
	c.git("push", c.remote, "main")
	f, err := c.store.Files("alice", "story", id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(f, "本文.md")
	if err != nil || !bytes.Equal(data, got) {
		t.Fatalf("delta result: %d bytes, %v", len(got), err)
	}
}

func TestOtherAuthorCannotReadOrPush(t *testing.T) {
	c := setup(t, workgit.Limits{})
	for _, args := range [][]string{{"ls-remote", c.remote}, {"push", c.remote, "HEAD:refs/heads/other"}} {
		if out, err := c.run(append([]string{"-c", "http.extraHeader=", "-c", "http.extraHeader=X-Test-Author: bob"}, args...)...); err == nil || !strings.Contains(out, "404") {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
}

func TestRefusedPushLeavesNoObjectsOrBranchChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limits workgit.Limits
		extra  string
	}{
		{"wire", workgit.Limits{Push: 1024}, ""},
		{"inflated", workgit.Limits{Inflated: 1024}, ""},
		{"repository", workgit.Limits{Repository: 8192}, ""},
		{"protected", workgit.Limits{}, "HEAD:refs/bookshelf/forged"},
		{"conflicting branch", workgit.Limits{}, "HEAD:refs/heads/main/other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := setup(t, tc.limits)
			before := c.git("--git-dir", c.bare, "show-ref")
			data := make([]byte, 32768)
			if tc.name != "inflated" {
				for i := range data {
					data[i] = byte(rand.Uint32())
				}
			}
			id := c.commit(data)
			args := []string{"push", c.remote, "main"}
			if tc.extra != "" {
				args = append(args, tc.extra)
			}
			if out, err := c.run(args...); err == nil {
				t.Fatalf("accepted: %s", out)
			}
			if after := c.git("--git-dir", c.bare, "show-ref"); before != after {
				t.Fatal(after)
			}
			if _, err := c.run("--git-dir", c.bare, "cat-file", "-e", id); err == nil {
				t.Fatal("rejected commit remains")
			}
		})
	}
}

func TestConflictingNewBranchesAreRejectedTogether(t *testing.T) {
	c := setup(t, workgit.Limits{})
	before := c.git("--git-dir", c.bare, "show-ref")
	if _, err := c.run("push", c.remote, "HEAD:refs/heads/topic", "HEAD:refs/heads/topic/sub"); err == nil {
		t.Fatal("conflicting refs accepted")
	}
	if after := c.git("--git-dir", c.bare, "show-ref"); after != before {
		t.Fatal(after)
	}
}

func TestPublishedCommitSurvivesForceDeleteAndPrune(t *testing.T) {
	c := setup(t, workgit.Limits{})
	first := c.git("rev-parse", "HEAD")
	second := c.commit([]byte("second"))
	c.git("push", c.remote, "main")
	check := func(f fs.FS) error {
		b, err := fs.ReadFile(f, "本文.md")
		if err != nil || string(b) != "second" {
			return errors.New("wrong draft")
		}
		return nil
	}
	if _, err := c.store.Deliver("alice", "story", second, "owner", workgit.Choice{}, check); err != nil {
		t.Fatal(err)
	}
	c.git("push", "--force", c.remote, first+":main")
	orphan := c.commit([]byte("third"))
	c.git("push", c.remote, "main")
	c.git("push", c.remote, "--delete", "main")
	if err := c.store.Prune("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.run("--git-dir", c.bare, "cat-file", "-e", orphan); err == nil {
		t.Fatal("orphan remains")
	}
	f, err := c.store.Files("alice", "story", second)
	if err != nil {
		t.Fatal(err)
	}
	if err := check(f); err != nil {
		t.Fatal(err)
	}
	c.git("--git-dir", c.bare, "fsck", "--full")
}

func TestFullRepositoryRefusesNewEditionsButAllowsWithdrawal(t *testing.T) {
	c := setup(t, workgit.Limits{})
	id := c.git("rev-parse", "HEAD")
	ok := func(fs.FS) error { return nil }
	if _, err := c.store.Deliver("alice", "story", id, "owner", workgit.Choice{}, ok); err != nil {
		t.Fatal(err)
	}
	next := c.commit([]byte("next edition"))
	c.git("push", c.remote, "main")
	full := workgit.New(filepath.Dir(c.bare), workgit.Limits{Repository: 1})
	if _, err := full.Deliver("alice", "story", next, "owner", workgit.Choice{}, ok); err == nil {
		t.Fatal("published over quota")
	}
	if err := full.Withdraw("alice", "story"); err != nil {
		t.Fatal(err)
	}
}

func TestRetryingPublishedCommitKeepsEditionUnlessWithdrawn(t *testing.T) {
	c := setup(t, workgit.Limits{})
	id := c.git("rev-parse", "HEAD")
	publish := func() workgit.Version {
		t.Helper()
		v, err := c.store.Deliver("alice", "story", id, "owner", workgit.Choice{}, func(fs.FS) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := publish()
	if retry := publish(); !reflect.DeepEqual(retry, first) {
		t.Fatalf("retry changed edition: %+v -> %+v", first, retry)
	}
	if err := c.store.Withdraw("alice", "story"); err != nil {
		t.Fatal(err)
	}
	if next := publish(); next.Withdrawn || next.Number != 2 {
		t.Fatalf("expected a new visible edition: %+v", next)
	}
}

func confirmOwnerEdition(commit string) workgit.Choice {
	return workgit.Choice{Check: func(last workgit.Version, _ []model.WriterID) error {
		if last.Commit != commit || last.Audience != model.OwnerOnly {
			return errors.New("unexpected edition or audience")
		}
		return nil
	}}
}

func TestPublishingANewHouseEditionKeepsEarlierHandoffsPrivate(t *testing.T) {
	c := setup(t, workgit.Limits{})
	first := c.git("rev-parse", "HEAD")
	second := c.commit([]byte("second"))
	c.git("push", c.remote, "main")
	ok := func(fs.FS) error { return nil }
	if _, err := c.store.Deliver("alice", "story", first, "owner", workgit.Choice{}, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := c.store.Deliver("alice", "story", second, "house", workgit.Choice{}, ok); err == nil {
		t.Fatal("published to the house without a confirmation check")
	}
	if _, err := c.store.Deliver("alice", "story", second, "house", confirmOwnerEdition(first), ok); err != nil {
		t.Fatal(err)
	}
	history, err := c.store.Versions("alice", "story")
	if err != nil || len(history) != 2 || history[0].Audience != "owner" || history[1].FirstHouseVersion != 2 || history[1].OpenedAt != history[1].PublishedAt {
		t.Fatal(history, err)
	}
}

func TestOnlyValidatedVersionsAreRecordedAndWithdrawalIsReversible(t *testing.T) {
	c := setup(t, workgit.Limits{})
	a := c.git("rev-parse", "HEAD")
	b := c.commit([]byte("second"))
	c.git("push", c.remote, "main")
	ok := func(fs.FS) error { return nil }
	if _, err := c.store.Deliver("alice", "story", a, "owner", workgit.Choice{}, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := c.store.Deliver("alice", "story", b, "owner", workgit.Choice{}, func(fs.FS) error { return errors.New("bad image") }); err == nil {
		t.Fatal("invalid version accepted")
	}
	if _, err := c.store.Deliver("alice", "story", b, "owner", workgit.Choice{}, ok); err != nil {
		t.Fatal(err)
	}
	if err := c.store.Withdraw("alice", "story"); err != nil {
		t.Fatal(err)
	}
	versions, err := c.store.Versions("alice", "story")
	if err != nil || len(versions) != 2 || versions[0].Commit != a || versions[1].Commit != b || versions[1].Number != 2 || versions[1].PublishedAt.IsZero() || !versions[1].Withdrawn {
		t.Fatalf("%+v: %v", versions, err)
	}
	if err := c.store.Republish("alice", "story"); err != nil {
		t.Fatal(err)
	}
	versions, err = c.store.Versions("alice", "story")
	if err != nil || len(versions) != 2 || versions[1].Withdrawn {
		t.Fatalf("%+v: %v", versions, err)
	}
}

func TestAllVersionsIncludesEveryPublishedWorkAndItsWithdrawalState(t *testing.T) {
	c := setup(t, workgit.Limits{})
	first := c.git("rev-parse", "HEAD")
	other := strings.Repeat("草", 60)
	if err := os.Mkdir(filepath.Join(c.dir, other), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, other, "本文.md"), []byte("other"), 0644); err != nil {
		t.Fatal(err)
	}
	c.git("add", other)
	second := c.commit([]byte("second"))
	c.git("push", c.remote, "main")
	for _, item := range [][2]string{{"story", first}, {"story", second}, {other, second}} {
		if _, err := c.store.Deliver("alice", item[0], item[1], "owner", workgit.Choice{}, func(fs.FS) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.store.Withdraw("alice", other); err != nil {
		t.Fatal(err)
	}
	all, err := c.store.AllVersions("alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || len(all[other]) != 1 || !all[other][0].Withdrawn || len(all["story"]) != 2 || all["story"][0].Commit != first || all["story"][1].Commit != second || all["story"][1].Withdrawn {
		t.Fatalf("unexpected works: %+v", all)
	}
}

func TestFilesStayInsideOneWork(t *testing.T) {
	c := setup(t, workgit.Limits{})
	id := c.git("rev-parse", "HEAD")
	f, err := c.store.Files("alice", "story", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(f, "../story/本文.md"); err == nil {
		t.Fatal("escaped root")
	}
	if _, err := c.store.Files("alice", ".", id); err == nil {
		t.Fatal("repository root exposed")
	}
	if err := os.Symlink("../story/本文.md", filepath.Join(c.dir, "story", "link")); err != nil {
		t.Fatal(err)
	}
	c.git("add", "story")
	c.git("commit", "-m", "link")
	c.git("push", c.remote, "main")
	if _, err := c.store.Files("alice", "story", c.git("rev-parse", "HEAD")); err == nil {
		t.Fatal("symlink accepted")
	}
	c.git("rm", "story/link")
	c.git("update-index", "--add", "--cacheinfo", "160000,"+id+",story/module")
	c.git("commit", "-m", "module")
	c.git("push", c.remote, "main")
	if _, err := c.store.Files("alice", "story", c.git("rev-parse", "HEAD")); err == nil {
		t.Fatal("submodule accepted")
	}
}
