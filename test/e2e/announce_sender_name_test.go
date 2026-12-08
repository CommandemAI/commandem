package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A delivered note names its sender by permanent @name when the sender tab has
// one. The CLI resolves the name at stage time (the app only renders it), from
// COMMANDEM_CHAT_PREFERENCE_KEY, which the app exports beside the chat address.
func TestAnnounceStampsSenderPermanentName(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "sendername-fixture"
	const senderKey = project + "\x01tab:one"
	const targetKey = project + "\x01tab:two"
	const sender = "codex@11111111-1111-4111-8111-111111111111"
	const target = "codex@22222222-2222-4222-8222-222222222222"
	support := filepath.Join(c.home, "support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1"}
	run := func(extra []string, args ...string) string {
		t.Helper()
		out, errb, code := c.runEnv(append(append([]string{}, env...), extra...), args...)
		if code != 0 || strings.TrimSpace(errb) != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, errb)
		}
		return out
	}
	run(nil, "add", c.gitRepo(project))
	ledger := func(rows ...map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(rows)
		announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), string(raw))
	}
	lane := func(pid int, address, key string) map[string]any {
		return map[string]any{"pid": pid, "lstart": "Sun Oct 25 00:00:00 2026", "project": project, "agent": "codex", "preferenceKey": key, "address": address, "state": "idle"}
	}
	ledger(lane(8101, sender, senderKey), liveNamedFixtureRow(t, project, targetKey, target))
	run(nil, "announce", "name", "set", "sender-tab", sender, "--json")
	run(nil, "announce", "name", "set", "target-tab", target, "--json")

	senderEnv := func(withKey bool) []string {
		e := []string{"COMMANDEM_CHAT_AGENT=codex", "COMMANDEM_CHAT_ADDRESS=" + sender, "COMMANDEM_CHAT_PROJECT=" + project}
		if withKey {
			e = append(e, "COMMANDEM_CHAT_PREFERENCE_KEY="+senderKey)
		}
		return e
	}
	readOnly := func(dir string) map[string]any {
		t.Helper()
		entries, err := os.ReadDir(filepath.Join(support, dir))
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				found = append(found, e.Name())
			}
		}
		if len(found) != 1 {
			t.Fatalf("%s: want exactly one staged record, got %v", dir, found)
		}
		raw, err := os.ReadFile(filepath.Join(support, dir, found[0]))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(support, dir, found[0]))
		var rec map[string]any
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}

	// Exact-address route (legacy store).
	run(senderEnv(true), "announce", "--to", target, "--yes", project, "named sender")
	if rec := readOnly("announce"); rec["from_name"] != "sender-tab" || rec["from"] != sender {
		t.Fatalf("legacy record must carry the permanent name and keep the exact address: %v", rec)
	}
	// Unnamed fallback: an app that does not export the key (or a tab with no
	// binding) stamps nothing, so the note still names the exact address.
	run(senderEnv(false), "announce", "--to", target, "--yes", project, "unnamed sender")
	if rec := readOnly("announce"); rec["from_name"] != nil || rec["from"] != sender {
		t.Fatalf("no preference key must leave from_name unset: %v", rec)
	}
	// Named-mailbox route.
	run(senderEnv(true), "announce", "--to", "@target-tab", "--yes", project, "named route")
	if rec := readOnly("announce_named"); rec["from_name"] != "sender-tab" || rec["from"] != sender {
		t.Fatalf("named record must carry the permanent name: %v", rec)
	}
}
