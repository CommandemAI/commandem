package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --as-owner stamps from_owner; an unmarked note (no tty, no flag) leaves the
// staged record byte-identical to the pre-owner shape; agent context refuses.
func TestAnnounceOwnerMarker(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := func(extra []string, args ...string) (string, string, int) {
		env := append([]string{"COMMANDEM_HOME=" + filepath.Join(c.home, "support"), "COMMANDEM_NO_DOTENV=1", "NO_COLOR=1"}, extra...)
		return c.runEnv(env, args...)
	}
	repo := c.gitRepo("owner-fixture")
	if _, errb, code := run(nil, "add", repo); code != 0 {
		t.Fatalf("add: %q", errb)
	}
	staged := func() string {
		dir := filepath.Join(c.home, "support", "announce")
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 {
			t.Fatalf("want one staged record, got %d", len(entries))
		}
		raw, _ := os.ReadFile(filepath.Join(dir, entries[0].Name()))
		_ = os.Remove(filepath.Join(dir, entries[0].Name()))
		return string(raw)
	}
	if _, errb, code := run(nil, "announce", "owner-fixture", "hello", "--yes"); code != 0 {
		t.Fatalf("plain: %q", errb)
	}
	if rec := staged(); strings.Contains(rec, "from_owner") {
		t.Fatalf("unmarked note must not carry the owner marker: %s", rec)
	}
	if _, errb, code := run(nil, "announce", "owner-fixture", "hello", "--yes", "--as-owner"); code != 0 {
		t.Fatalf("as-owner: %q", errb)
	}
	if rec := staged(); !strings.Contains(rec, `"from_owner": true`) {
		t.Fatalf("--as-owner must stamp the marker: %s", rec)
	}
	if _, errb, code := run([]string{"COMMANDEM_CHAT_AGENT=codex"}, "announce", "owner-fixture", "hello", "--yes", "--as-owner"); code != 2 || !strings.Contains(errb, "cannot be confirmed") {
		t.Fatalf("as-owner from a chat-tab agent must be refused: code=%d %q", code, errb)
	}
	if _, errb, code := run(nil, "announce", "owner-fixture", "hello", "--yes", "--as-owner", "--not-owner"); code != 2 {
		t.Fatalf("both flags must be refused: code=%d %q", code, errb)
	}
}

// A note staged from inside an agent run, a plugin or a chat tab can never be
// stamped as owner-origin, so the app frames it as a peer note (Mission
// m-373e24f4): --as-owner is refused there, and a lane's ordinary note carries
// its sender and no from_owner marker.
func TestAnnounceAgentContextCannotStageOwnerOrigin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := func(extra []string, args ...string) (string, string, int) {
		env := append([]string{"COMMANDEM_HOME=" + filepath.Join(c.home, "support"), "COMMANDEM_NO_DOTENV=1", "NO_COLOR=1"}, extra...)
		return c.runEnv(env, args...)
	}
	repo := c.gitRepo("lane-origin")
	if _, errb, code := run(nil, "add", repo); code != 0 {
		t.Fatalf("add: %q", errb)
	}
	dir := filepath.Join(c.home, "support", "announce")
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1", "COMMANDEM_CHAT_AGENT=claude"} {
		// An unattended run or plugin is refused outright; a chat tab is refused
		// the owner stamp specifically. Either way nothing is staged.
		if _, errb, code := run([]string{marker}, "announce", "lane-origin", "hello", "--yes", "--as-owner"); code == 0 {
			t.Fatalf("%s: --as-owner must be refused: code=%d %q", marker, code, errb)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("%s: a refused note must stage nothing, got %d records", marker, len(entries))
		}
	}
	if _, errb, code := run([]string{"COMMANDEM_CHAT_AGENT=claude"}, "announce", "lane-origin", "from a lane", "--yes"); code != 0 {
		t.Fatalf("lane note: %q", errb)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want one staged record, got %d", len(entries))
	}
	raw, _ := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if strings.Contains(string(raw), "from_owner") || !strings.Contains(string(raw), `"from": "claude"`) {
		t.Fatalf("a lane note must carry its sender and no owner marker: %s", raw)
	}
}
