package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlotRunPassesExitCodeAndStatusShowsDefault(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if _, _, code := c.run("slot", "run", "--", "sh", "-c", "exit 7"); code != 7 {
		t.Fatalf("exit code passthrough = %d, want 7", code)
	}
	if out, _, code := c.run("slot", "run", "--", "echo", "hi"); code != 0 || !strings.Contains(out, "hi") {
		t.Fatalf("echo: %d %q", code, out)
	}
	if _, _, code := c.run("slot", "run", "echo"); code != 2 {
		t.Fatalf("missing -- must be a usage error, got %d", code)
	}
	out, _, code := c.run("slot", "status", "--json")
	if code != 0 {
		t.Fatalf("status: %d", code)
	}
	var res struct {
		Slots int `json:"slots"`
		State []struct {
			Busy bool `json:"busy"`
		} `json:"state"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Slots < 1 || len(res.State) < 1 {
		t.Fatalf("status json: %v %s", err, out)
	}
	for _, s := range res.State {
		if s.Busy {
			t.Fatalf("no slot should be held after runs exit: %s", out)
		}
	}
}

func TestSlotRunSerializesWithOneSlotAndStatusNamesHolder(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if _, _, code := c.run("prefs", "--set", "build_slots", "1"); code != 0 {
		t.Fatalf("prefs set build_slots failed")
	}
	marker := filepath.Join(t.TempDir(), "started")
	holder := exec.Command(binPath, "slot", "run", "--label", "holder-A", "--", "sh", "-c", "touch "+marker+"; sleep 3")
	holder.Env = baseEnv(c.home)
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("holder never started")
		}
		time.Sleep(50 * time.Millisecond)
	}

	out, _, _ := c.run("slot", "status")
	if !strings.Contains(out, "holder-A") || !strings.Contains(out, "busy") {
		t.Fatalf("status does not name the holder:\n%s", out)
	}
	start := time.Now()
	_, stderr, code := c.run("slot", "run", "--label", "B", "--", "true")
	if code != 0 {
		t.Fatalf("second run: %d %s", code, stderr)
	}
	if !strings.Contains(stderr, "queue position 1") {
		t.Fatalf("waiter printed no visible wait line:\n%s", stderr)
	}
	if time.Since(start) < 1*time.Second {
		t.Fatalf("second run did not wait for the single slot (%s)", time.Since(start))
	}
}

func TestSlotRunNestedRunsDirectly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.run("prefs", "--set", "build_slots", "1")
	// Inside a held slot, a nested `slot run` must not deadlock on itself.
	inner := binPath + " slot run -- echo nested-ok"
	out, _, code := c.run("slot", "run", "--", "sh", "-c", inner)
	if code != 0 || !strings.Contains(out, "nested-ok") {
		t.Fatalf("nested: %d %q", code, out)
	}
}

func TestWorkbenchTakeE2E(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("poolrepo")
	out, stderr, code := c.run("workbench", "take", "claude", "poolrepo")
	if code != 0 {
		t.Fatalf("take: %d %s", code, stderr)
	}
	path := strings.TrimSpace(out)
	if !strings.HasSuffix(path, "poolrepo-claude-1") {
		t.Fatalf("take must print the slot path alone on stdout, got %q", out)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Fatalf("slot is not a worktree: %v", err)
	}
	_ = repo
	// The first slot stays reserved for its taker until released.
	if _, e, rc := c.run("workbench", "take", "--release", "claude-1", "poolrepo"); rc != 0 {
		t.Fatalf("release: %d %s", rc, e)
	}
	jout, _, code := c.run("workbench", "take", "claude", "poolrepo", "--json")
	if code != 0 || !strings.Contains(jout, `"agent": "claude-1"`) || !strings.Contains(jout, `"created": false`) {
		t.Fatalf("second take should reuse: %d %s", code, jout)
	}
}

// A dead wrapper must not make capacity available while its command is alive.
func TestSlotRunKilledWrapperRetainsChildLock(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.run("prefs", "--set", "build_slots", "1")
	marker := filepath.Join(t.TempDir(), "child-started")
	wrapper := exec.Command(binPath, "slot", "run", "--", "sh", "-c", `printf ready > "$1"; sleep 2`, "fixture", marker)
	wrapper.Env = baseEnv(c.home)
	if e := wrapper.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = wrapper.Process.Kill(); _ = wrapper.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, e := os.Stat(marker); e == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = wrapper.Process.Kill()
	_ = wrapper.Wait()
	started := time.Now()
	_, stderr, code := c.run("slot", "run", "--", "true")
	if code != 0 || time.Since(started) < 500*time.Millisecond {
		t.Fatalf("slot freed before child exit: code=%d elapsed=%s %s", code, time.Since(started), stderr)
	}
}
