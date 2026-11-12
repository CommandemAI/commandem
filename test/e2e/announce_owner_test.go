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
