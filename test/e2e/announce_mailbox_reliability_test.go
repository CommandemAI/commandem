//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestAnnounceNamedMailboxSurvivesExternalLockContention is the end-to-end
// half of Mission m-9ed06925: it drives the REAL `commandem announce --to
// @name` subprocess against a named mailbox whose .mailbox.lck is ALREADY
// HELD by the test process (simulating the app's drain, or a concurrent
// CLI invocation, holding it across a process boundary -- not merely
// in-process goroutines, which internal/announce's own unit tests already
// cover). Before the bounded-retry fix this failed on the very first
// contended attempt; with it, a brief, bounded external hold is waited out
// and the command succeeds without the human needing to retry by hand.
func TestAnnounceNamedMailboxSurvivesExternalLockContention(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "named-mailbox-reliability"
	const key = project + "\x01tab:one"
	const address = "codex@33333333-3333-4333-8333-333333333333"
	support := filepath.Join(c.home, "named-support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	// A short, test-only budget keeps this fast without touching production
	// defaults; it is still generous relative to the held duration below,
	// matching how an operator could raise it on a saturated machine.
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1", "COMMANDEM_ANNOUNCE_LOCK_BUDGET=3s"}
	run := func(args ...string) (string, string, int) {
		t.Helper()
		return c.runEnv(env, args...)
	}
	mustRun := func(args ...string) string {
		t.Helper()
		out, errb, code := run(args...)
		if code != 0 || strings.TrimSpace(errb) != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, errb)
		}
		return out
	}
	repo := c.gitRepo(project)
	mustRun("add", repo)
	rows := []map[string]any{{"pid": 8201, "lstart": "Sun Oct 25 00:00:00 2026", "project": project, "agent": "codex", "preferenceKey": key, "address": address, "state": "idle"}}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), string(raw))
	mustRun("announce", "name", "set", "beta", address, "--json")

	lockPath := filepath.Join(support, "announce_named", ".mailbox.lck")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	held := 600 * time.Millisecond
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(held)
		_ = syscall.Flock(int(holder.Fd()), syscall.LOCK_UN)
		_ = holder.Close()
	}()
	t.Cleanup(func() { <-released })

	start := time.Now()
	out, errb, code := run("announce", "--to", "@beta", "--from", "claude", "--yes", "--json", "--idempotency-key", "e2e-retry-key", project, "SYNTHETIC_EXTERNAL_CONTENTION_NOTE")
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("announce refused across a %v external hold: exit=%d stderr=%q", held, code, errb)
	}
	if elapsed < held/2 {
		t.Fatalf("announce returned in %v without ever observing the %v external hold; the contention was not actually exercised", elapsed, held)
	}
	var first struct {
		IDs      []string `json:"ids"`
		Replayed bool     `json:"idempotent_replay"`
	}
	if err := json.Unmarshal([]byte(out), &first); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, out)
	}
	if len(first.IDs) != 1 || first.Replayed {
		t.Fatalf("unexpected first-send result: %+v", first)
	}

	// A retry with the SAME idempotency key (lock now free) must resolve
	// to the SAME note, never stage a second one -- the real-binary half
	// of the no-double-staging requirement.
	retryOut := mustRun("announce", "--to", "@beta", "--from", "claude", "--yes", "--json", "--idempotency-key", "e2e-retry-key", project, "SYNTHETIC_EXTERNAL_CONTENTION_NOTE")
	var second struct {
		IDs      []string `json:"ids"`
		Replayed bool     `json:"idempotent_replay"`
	}
	if err := json.Unmarshal([]byte(retryOut), &second); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, retryOut)
	}
	if !second.Replayed || len(second.IDs) != 1 || second.IDs[0] != first.IDs[0] {
		t.Fatalf("NAMED_MAILBOX_RETRY_DID_NOT_DEDUPLICATE: first=%+v second=%+v", first, second)
	}
	entries, err := os.ReadDir(filepath.Join(support, "announce_named"))
	if err != nil {
		t.Fatal(err)
	}
	jsonFiles := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			jsonFiles++
		}
	}
	if jsonFiles != 1 {
		t.Fatalf("NAMED_MAILBOX_DOUBLE_STAGED: expected exactly one stored note on disk, found %d", jsonFiles)
	}
}
