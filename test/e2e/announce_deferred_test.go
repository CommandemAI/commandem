package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestAnnounceDeferredLifecycleRealBinary exercises the real `commandem`
// binary across the whole `--when <agent>-available` lifecycle: stage,
// dry-run, release-deferred (held, since this hermetic environment has no
// real codex/claude usage evidence), and --history visibility -- proving
// the CLI wiring end to end without ever needing real provider credentials.
func TestAnnounceDeferredLifecycleRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named/deferred storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "deferred-fixture"
	const address = "codex@33333333-3333-4333-8333-333333333333"
	const message = "SYNTHETIC_DEFERRED_PRIVATE_BODY"
	support := filepath.Join(c.home, "deferred-support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1"}
	run := func(args ...string) string {
		t.Helper()
		out, errb, code := c.runEnv(env, args...)
		if code != 0 || strings.TrimSpace(errb) != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, errb)
		}
		return out
	}
	repo := c.gitRepo(project)
	run("add", repo)
	ledger := func() {
		t.Helper()
		raw := `[{"pid":9101,"lstart":"Sun Oct 25 00:00:00 2026","project":"` + project + `","agent":"codex","preferenceKey":"` + project + "\\u0001tab:defer" + `","address":"` + address + `","state":"idle"}]`
		announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), raw)
	}
	ledger()
	run("announce", "name", "set", "waiter", address, "--json")

	// Dry-run must never write anything.
	dryOut := run("announce", "--to", "@waiter", "--when", "codex-available", "--threshold", "50", "--dry-run", "--json", project, message)
	var dry struct {
		DryRun    bool    `json:"dry_run"`
		When      string  `json:"when"`
		Threshold float64 `json:"threshold"`
	}
	if err := json.Unmarshal([]byte(dryOut), &dry); err != nil {
		t.Fatal(err)
	}
	if !dry.DryRun || dry.When != "codex-available" || dry.Threshold != 50 {
		t.Fatalf("unexpected dry-run output: %+v (%s)", dry, dryOut)
	}
	if _, err := os.Stat(filepath.Join(support, "announce_deferred")); !os.IsNotExist(err) {
		t.Fatal("dry-run created the deferred store")
	}

	// Stage for real.
	var staged struct {
		Deferred  bool    `json:"deferred"`
		ID        string  `json:"id"`
		When      string  `json:"when"`
		Threshold float64 `json:"threshold"`
		Outcome   string  `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(run("announce", "--to", "@waiter", "--when", "codex-available", "--threshold", "50", "--yes", "--json", project, message)), &staged); err != nil {
		t.Fatal(err)
	}
	if !staged.Deferred || staged.When != "codex-available" || staged.Threshold != 50 || staged.Outcome != "pending" || filepath.Base(staged.ID) != staged.ID {
		t.Fatalf("unexpected staged deferred note: %+v", staged)
	}
	deferredPath := filepath.Join(support, "announce_deferred", staged.ID+".json")
	if _, err := os.Stat(deferredPath); err != nil {
		t.Fatalf("deferred note not stored under its own file: %v", err)
	}
	// It must NEVER land in the live named mailbox before release.
	if entries, err := os.ReadDir(filepath.Join(support, "announce_named")); err == nil {
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), ".") {
				t.Fatalf("deferred note leaked into the live named mailbox: %s", e.Name())
			}
		}
	}

	// release-deferred: no real codex/claude usage evidence exists in this
	// hermetic env (empty PATH, no claude_usage.json), so EVERY note must
	// stay held -- never released on unknown usage.
	var report struct {
		Checked      int `json:"checked"`
		Released     int `json:"released"`
		StillPending int `json:"still_pending"`
	}
	if err := json.Unmarshal([]byte(run("announce", "release-deferred", "--json")), &report); err != nil {
		t.Fatal(err)
	}
	if report.Checked != 1 || report.Released != 0 || report.StillPending != 1 {
		t.Fatalf("unexpected release report: %+v", report)
	}

	// --history must show the deferred note's gate/reason WITHOUT leaking
	// its message body.
	historyOut := run("announce", "--history", "--json")
	if strings.Contains(historyOut, message) {
		t.Fatal("history exposed the deferred note's message body")
	}
}

func TestAnnounceDeferredRejectsBadWhenAndThreshold(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "deferred-bad-fixture"
	const address = "codex@44444444-4444-4444-8444-444444444444"
	support := filepath.Join(c.home, "deferred-bad-support")
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "NO_COLOR=1"}
	repo := c.gitRepo(project)
	if _, errb, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %s", errb)
	}
	raw := `[{"pid":9102,"lstart":"Sun Oct 25 00:00:00 2026","project":"` + project + `","agent":"codex","preferenceKey":"` + project + "\\u0001tab:bad" + `","address":"` + address + `","state":"idle"}]`
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), raw)
	if _, errb, code := c.runEnv(env, "announce", "name", "set", "badwaiter", address, "--json"); code != 0 {
		t.Fatalf("name set: %s", errb)
	}
	cases := [][]string{
		{"announce", "--to", "@badwaiter", "--when", "gemini-available", "--yes", "--json", project, "msg"},
		{"announce", "--to", "@badwaiter", "--when", "codex-available", "--threshold", "0", "--yes", "--json", project, "msg"},
		{"announce", "--to", "@badwaiter", "--when", "codex-available", "--threshold", "150", "--yes", "--json", project, "msg"},
		{"announce", "--to", "@badwaiter", "--threshold", "50", "--yes", "--json", project, "msg"}, // --threshold without --when
	}
	for _, args := range cases {
		_, errb, code := c.runEnv(env, args...)
		if code == 0 {
			t.Errorf("%v: admitted invalid input", args)
		}
		if errb == "" {
			t.Errorf("%v: no diagnostic on refusal", args)
		}
	}
	entries, err := os.ReadDir(filepath.Join(support, "announce_deferred"))
	if err == nil && len(entries) != 0 {
		t.Fatalf("invalid stage attempts persisted a deferred note: %v", entries)
	}
}
