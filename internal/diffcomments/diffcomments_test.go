package diffcomments

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func rewrite(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnchorCapturesLineAndNeighbors(t *testing.T) {
	dir := fixture(t, "one\ntwo\nthree\n")
	c, err := Anchor(dir, "a.go", 2)
	if err != nil {
		t.Fatal(err)
	}
	if c.Quote != "two" || c.Before != "one" || c.After != "three" {
		t.Fatalf("anchor = %+v", c)
	}
	if _, err := Anchor(dir, "a.go", 9); err == nil {
		t.Fatal("a line past the end must be refused")
	}
	if _, err := Anchor(dir, "../x", 1); err == nil {
		t.Fatal("a path outside the project must be refused")
	}
}

func TestOutdatedRule(t *testing.T) {
	dir := fixture(t, "one\ntwo\nthree\n")
	if _, err := Add("p", dir, "a.go", 2, "why two?", time.Now()); err != nil {
		t.Fatal(err)
	}
	status := func() string {
		got, err := Pending("p", dir)
		if err != nil || len(got) != 1 {
			t.Fatalf("pending: %v %v", got, err)
		}
		return got[0].Status
	}
	if s := status(); s != StatusCurrent {
		t.Fatalf("untouched file: %s", s)
	}
	// The quoted line is edited: outdated.
	rewrite(t, dir, "one\nTWO\nthree\n")
	if s := status(); s != StatusOutdated {
		t.Fatalf("edited line: %s", s)
	}
	// Lines inserted above: the same text now sits on line 3. The comment is
	// NOT moved to follow it; it stays on line 2 and is outdated.
	rewrite(t, dir, "zero\none\ntwo\nthree\n")
	got, _ := Pending("p", dir)
	if got[0].Status != StatusOutdated || got[0].Line != 2 {
		t.Fatalf("shifted line must stay at 2 and be outdated: %+v", got[0])
	}
	// A changed neighbor (the hunk content) is outdated too.
	rewrite(t, dir, "one\ntwo\nTHREE\n")
	if s := status(); s != StatusOutdated {
		t.Fatalf("changed neighbor: %s", s)
	}
	// Restored: current again, because nothing was ever rewritten.
	rewrite(t, dir, "one\ntwo\nthree\n")
	if s := status(); s != StatusCurrent {
		t.Fatalf("restored: %s", s)
	}
	// File deleted: outdated, not dropped.
	if err := os.Remove(filepath.Join(dir, "a.go")); err != nil {
		t.Fatal(err)
	}
	if s := status(); s != StatusOutdated {
		t.Fatalf("deleted file: %s", s)
	}
}

func TestSendPostsExactlyOneMessageWithEveryComment(t *testing.T) {
	dir := fixture(t, "one\ntwo\nthree\n")
	for _, l := range []int{1, 2, 3} {
		if _, err := Add("p", dir, "a.go", l, "note on "+strings.Repeat("x", l), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	rewrite(t, dir, "one\nTWO\nthree\n") // line 1 still anchored? neighbor changed
	var posted []string
	msg, sent, err := Send("p", dir, time.Now(), func(m string) error {
		posted = append(posted, m)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(posted) != 1 || posted[0] != msg || len(sent) != 3 {
		t.Fatalf("want one post carrying 3 comments, got %d posts, %d comments", len(posted), len(sent))
	}
	for _, want := range []string{"a.go:1", "a.go:2", "a.go:3", "> one", "> two", "> three", "note on x", "note on xx", "note on xxx", "outdated"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	// Sent comments are no longer pending; a second send has nothing to post.
	if left, _ := Pending("p", dir); len(left) != 0 {
		t.Fatalf("sent comments still pending: %v", left)
	}
	if _, _, err := Send("p", dir, time.Now(), func(string) error { t.Fatal("posted twice"); return nil }); err == nil {
		t.Fatal("second send with nothing pending must fail")
	}
}

func TestFailedPostKeepsCommentsPending(t *testing.T) {
	dir := fixture(t, "one\ntwo\n")
	if _, err := Add("p", dir, "a.go", 1, "x", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Send("p", dir, time.Now(), func(string) error { return errors.New("boom") }); err == nil {
		t.Fatal("want the post error")
	}
	if left, _ := Pending("p", dir); len(left) != 1 {
		t.Fatalf("a failed post must not consume the comments: %v", left)
	}
}

func TestPersistsAcrossReloadAndQuarantinesCorrupt(t *testing.T) {
	dir := fixture(t, "one\ntwo\n")
	if _, err := Add("p", dir, "a.go", 1, "x", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := Pending("p", dir); len(got) != 1 {
		t.Fatalf("reload lost the comment: %v", got)
	}
	path := statePath("p")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Pending("p", dir); err != nil || len(got) != 0 {
		t.Fatalf("corrupt file reads as empty: %v %v", got, err)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes must be quarantined: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"comments":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("p", dir, "a.go", 1, "y", time.Now()); err == nil {
		t.Fatal("a writer must refuse a newer schema")
	}
}

func TestParseRef(t *testing.T) {
	f, l, err := ParseRef("internal/x/y.go:42")
	if err != nil || f != "internal/x/y.go" || l != 42 {
		t.Fatalf("%q %d %v", f, l, err)
	}
	for _, bad := range []string{"nofile", "a.go:", ":3", "a.go:0", "a.go:x"} {
		if _, _, err := ParseRef(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestTurnBaseUsesNewestCommitBeforeTurnStart(t *testing.T) {
	dir := t.TempDir()
	run := func(env []string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name, when string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		run(nil, "add", name)
		env := []string{"GIT_AUTHOR_DATE=" + when, "GIT_COMMITTER_DATE=" + when,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"}
		run(env, "commit", "-q", "-m", name)
		return run(nil, "rev-parse", "HEAD")
	}
	run(nil, "init", "-q")
	before := commit("a", "2026-01-01T10:00:00Z")
	commit("b", "2026-01-01T12:00:00Z") // during the turn
	since := time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)
	got, how, err := TurnBase(dir, since)
	if err != nil || got != before || how == "" {
		t.Fatalf("base = %q (%s) err=%v, want %q", got, how, err, before)
	}
	// A turn that began before every commit uses the empty tree.
	got, _, err = TurnBase(dir, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || got != emptyTree {
		t.Fatalf("base = %q err=%v, want the empty tree", got, err)
	}
}
