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
func TestAnnounceCarriesSenderRole(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "senderrole-fixture"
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

	roleEnv := func(role string) []string { return append(senderEnv(true), "COMMANDEM_CHAT_ROLE="+role) }

	// Tab role exported by the app rides the legacy record.
	run(roleEnv("developer"), "announce", "--to", target, "--yes", project, "with role")
	if rec := readOnly("announce"); rec["role"] != "developer" {
		t.Fatalf("legacy record must carry the exported tab role: %v", rec)
	}
	// ...and the named-mailbox record.
	run(roleEnv("developer"), "announce", "--to", "@target-tab", "--yes", project, "named with role")
	if rec := readOnly("announce_named"); rec["role"] != "developer" {
		t.Fatalf("named record must carry the exported tab role: %v", rec)
	}
	// An explicit --role beats the exported one.
	run(roleEnv("developer"), "announce", "--to", target, "--role", "reviewer", "--yes", project, "explicit")
	if rec := readOnly("announce"); rec["role"] != "reviewer" {
		t.Fatalf("explicit --role must win: %v", rec)
	}
	// Absent role: no key at all (byte-identical record), and an unrecognised
	// exported value is never guessed into one.
	run(senderEnv(true), "announce", "--to", target, "--yes", project, "no role")
	if rec := readOnly("announce"); rec["role"] != nil {
		t.Fatalf("no role exported must leave role absent: %v", rec)
	}
	run(roleEnv("wizard"), "announce", "--to", target, "--yes", project, "bad env role")
	if rec := readOnly("announce"); rec["role"] != nil {
		t.Fatalf("an unrecognised exported role must not be stamped: %v", rec)
	}
	// An invalid explicit --role is an error and stages nothing.
	_, errb, code := c.runEnv(append(append([]string{}, env...), senderEnv(true)...), "announce", "--to", target, "--role", "wizard", "--yes", project, "x")
	if code != 2 || !strings.Contains(errb, "--role must be one of") {
		t.Fatalf("invalid --role: exit=%d stderr=%q", code, errb)
	}
	if entries, _ := os.ReadDir(filepath.Join(support, "announce")); len(entries) != 0 {
		t.Fatalf("invalid --role must stage nothing, found %d entries", len(entries))
	}
	// Machine output carries role only when set.
	out := run(roleEnv("planner"), "announce", "--to", target, "--yes", "--json", project, "json role")
	if !strings.Contains(out, `"role": "planner"`) && !strings.Contains(out, `"role":"planner"`) {
		t.Fatalf("--json must report the role: %s", out)
	}
	readOnly("announce")
	out = run(senderEnv(true), "announce", "--to", target, "--yes", "--json", project, "json no role")
	if strings.Contains(out, `"role"`) {
		t.Fatalf("absent role must leave --json byte-identical: %s", out)
	}
}
