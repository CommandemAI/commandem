package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `commandem slot run --priority release` (Mission m-a7a462a7): an RC job goes
// ahead of queued normal jobs, never interrupts a running one, is refused in
// unattended runs and plugins, and shows its priority in the receipt.

func slotEnv(c *cli, extra ...string) []string {
	return append(append(baseEnv(c.home), "COMMANDEM_BUILD_SLOTS=1", "COMMANDEM_SLOT_MAX_LOAD=off"), extra...)
}

func waitForFile(t *testing.T, path string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func startSlot(t *testing.T, c *cli, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(binPath, append([]string{"slot", "run"}, args...)...)
	cmd.Env = slotEnv(c)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func TestSlotReleaseStartsBeforeEarlierNormalJobsAndNeverInterruptsRunning(t *testing.T) {
	c := newCLI(t)
	hold := filepath.Join(c.home, "release-hold")
	holderDone := filepath.Join(c.home, "holder-done")
	order := filepath.Join(c.home, "order.log")
	started := filepath.Join(c.home, "holder-started")

	holder := startSlot(t, c, "--label", "holder", "--", "sh", "-c",
		"touch "+started+"; while [ ! -e "+hold+" ]; do sleep 0.1; done; touch "+holderDone)
	waitForFile(t, started, 60*time.Second)

	normal := startSlot(t, c, "--label", "normal-early", "--", "sh", "-c", "echo normal >> "+order)
	time.Sleep(1500 * time.Millisecond) // the normal job is queued first
	rc := startSlot(t, c, "--label", "rc", "--priority", "release", "--", "sh", "-c", "echo release >> "+order)
	time.Sleep(1500 * time.Millisecond)

	if _, err := os.Stat(holderDone); err == nil {
		t.Fatal("setup: the holder finished before the release job was queued")
	}
	if b, _ := os.ReadFile(order); len(b) != 0 {
		t.Fatalf("a queued job started while the holder ran (a running job was displaced): %q", b)
	}
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*exec.Cmd{holder, rc, normal} {
		if err := p.Wait(); err != nil {
			t.Fatalf("slot run exited with %v", err)
		}
	}
	if _, err := os.Stat(holderDone); err != nil {
		t.Fatal("the running job was interrupted: it never reached its end")
	}
	got, _ := os.ReadFile(order)
	if strings.Fields(string(got))[0] != "release" {
		t.Fatalf("the release job must start before the earlier normal job, got %q", got)
	}
}

func TestSlotReleaseRefusedInUnattendedRunsAndPlugins(t *testing.T) {
	c := newCLI(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		out, errb, code := c.runEnv([]string{env, "COMMANDEM_BUILD_SLOTS=1"}, "slot", "run", "--priority", "release", "--", "echo", "ran")
		if code == 0 || strings.Contains(out, "ran") {
			t.Fatalf("%s: release must be refused (exit %d): %s", env, code, out)
		}
		if !strings.HasPrefix(errb, "commandem: ") || !strings.Contains(errb, "release") {
			t.Fatalf("%s: refusal must be a clear `commandem: ...` line naming release: %q", env, errb)
		}
	}
	// Control: without those markers the same command runs.
	if out, errb, code := c.runEnv([]string{"COMMANDEM_BUILD_SLOTS=1"}, "slot", "run", "--priority", "release", "--", "echo", "ran"); code != 0 || !strings.Contains(out, "ran") {
		t.Fatalf("control: release must run for an owner session (exit %d): %s %s", code, out, errb)
	}
}

func TestSlotReleaseReceiptShowsThePriority(t *testing.T) {
	c := newCLI(t)
	if _, errb, code := c.runEnv([]string{"COMMANDEM_BUILD_SLOTS=1"}, "slot", "run", "--label", "rc-receipt", "--priority", "release", "--", "true"); code != 0 {
		t.Fatalf("slot run: %d %s", code, errb)
	}
	var runs string
	_ = filepath.Walk(c.home, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Name() == "runs.jsonl" {
			runs = p
		}
		return nil
	})
	if runs == "" {
		t.Fatal("no runs.jsonl receipt was written")
	}
	b, _ := os.ReadFile(runs)
	if !strings.Contains(string(b), `"label":"rc-receipt"`) || !strings.Contains(string(b), `"priority":"release"`) {
		t.Fatalf("the receipt must carry priority release:\n%s", b)
	}
}
