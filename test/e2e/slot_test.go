package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// loadAvgString reports the 1-minute load average for failure messages.
func loadAvgString() string {
	b, err := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}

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
			t.Fatalf("holder never started within 10s deadline (elapsed %s, load %s; a held `slot run` waits on the load hold)", time.Since(deadline.Add(-10*time.Second)).Round(time.Millisecond), loadAvgString())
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
			t.Fatalf("child did not start within 10s deadline (elapsed %s, load %s)", time.Since(deadline.Add(-10*time.Second)).Round(time.Millisecond), loadAvgString())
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

func TestSlotStatsRecordsRunsAndFlags(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.run("slot", "run", "--label", "alpha", "--", "true")
	c.run("slot", "run", "--label", "alpha", "--priority", "normal", "--", "true")
	c.run("slot", "run", "--label", "beta", "--priority", "background", "--", "sh", "-c", "exit 3")
	out, stderr, code := c.run("slot", "stats", "--json", "--since", "1h")
	if code != 0 {
		t.Fatalf("stats: %d %s", code, stderr)
	}
	var res struct {
		Stats struct {
			Count   int `json:"count"`
			ByLabel []struct {
				Name  string  `json:"name"`
				Count int     `json:"count"`
				P95   float64 `json:"wait_p95"`
			} `json:"by_label"`
			ByPriority []struct {
				Name string `json:"name"`
			} `json:"by_priority"`
		} `json:"stats"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Stats.Count != 3 || len(res.Stats.ByLabel) != 2 ||
		res.Stats.ByLabel[0].Name != "alpha" || res.Stats.ByLabel[0].Count != 2 || len(res.Stats.ByPriority) != 2 {
		t.Fatalf("stats json: %v %s", err, out)
	}
	// The raw log carries the exit code and the priority class.
	raw, err := os.ReadFile(supportPath(c.home, "slots", "runs.jsonl"))
	if err != nil || !strings.Contains(string(raw), `"exit_code":3`) || !strings.Contains(string(raw), `"priority":"background"`) ||
		!strings.Contains(string(raw), `"load_start"`) {
		t.Fatalf("wait log: %v %s", err, raw)
	}
	if o, _, code := c.run("slot", "stats"); code != 0 || !strings.Contains(o, "by label") {
		t.Fatalf("text stats: %d %s", code, o)
	}
	if _, _, code := c.run("slot", "stats", "--since", "soon"); code != 2 {
		t.Fatalf("bad --since must be a usage error, got %d", code)
	}
	if _, _, code := c.run("slot", "run", "--priority", "urgent", "--", "true"); code != 2 {
		t.Fatalf("bad --priority must be a usage error, got %d", code)
	}
	st, _, _ := c.run("slot", "status", "--json")
	if !strings.Contains(st, `"fast"`) || !strings.Contains(st, `"wait"`) || !strings.Contains(st, `"state"`) {
		t.Fatalf("status json lost or missed keys: %s", st)
	}
}

func TestSlotFastPriorityBypassesBusyGeneralSlots(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.run("prefs", "--set", "build_slots", "1")
	marker := filepath.Join(t.TempDir(), "started")
	holder := exec.Command(binPath, "slot", "run", "--label", "menubar-build", "--", "sh", "-c", "touch "+marker+"; sleep 4")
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
			t.Fatalf("holder never started within 10s deadline (elapsed %s, load %s; a held `slot run` waits on the load hold)", time.Since(deadline.Add(-10*time.Second)).Round(time.Millisecond), loadAvgString())
		}
		time.Sleep(50 * time.Millisecond)
	}
	start := time.Now()
	out, stderr, code := c.run("slot", "run", "--label", "push-main", "--", "echo", "pushed")
	if code != 0 || !strings.Contains(out, "pushed") || !strings.Contains(stderr, "fast-lane") || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("push waited behind the release build: code=%d after %s: %s", code, time.Since(start), stderr)
	}
}

// Background is nice-only: the child has a raised nice value, is not demoted
// to background QoS (macOS ps pri would pin at 4), and the run log names the
// mechanism.
func TestSlotBackgroundIsNiceOnly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	nice := func(p string) (int, string) {
		out, stderr, code := c.run("slot", "run", "--label", "probe", "--priority", p, "--", "sh", "-c",
			"i=0; while [ $i -lt 30000 ]; do i=$((i+1)); done; ps -o nice=,pri= -p $$")
		if code != 0 {
			t.Fatalf("%s: %d %s", p, code, stderr)
		}
		f := strings.Fields(out)
		if len(f) != 2 {
			t.Fatalf("ps %q", out)
		}
		n, err := strconv.Atoi(f[0])
		if err != nil {
			t.Fatalf("nice %q: %v", out, err)
		}
		return n, f[1]
	}
	nn, _ := nice("normal")
	bn, bpri := nice("background")
	if bn < nn+10 {
		t.Fatalf("background nice %d is not raised over normal %d", bn, nn)
	}
	if runtime.GOOS == "darwin" && bpri == "4" {
		t.Fatalf("background child pinned at pri 4 (background QoS still applied)")
	}
	data, err := os.ReadFile(supportPath(c.home, "slots", "runs.jsonl"))
	if err != nil {
		t.Fatalf("run log: %v", err)
	}
	if !strings.Contains(string(data), `"mechanism":"nice10"`) {
		t.Fatalf("run log lacks mechanism nice10: %s", data)
	}
}

// A slot-run child sees which slot it holds (0-based), so a harness can key
// per-slot private state on it (Mission m-a7a462a7: fixed test HOME per slot).
func TestSlotRunChildSeesSlotIndex(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("slot", "run", "--", "sh", "-c", "printf '%s|%s' \"$COMMANDEM_SLOT_HELD\" \"$COMMANDEM_SLOT_INDEX\"")
	if code != 0 {
		t.Fatalf("slot run exit %d", code)
	}
	parts := strings.Split(strings.TrimSpace(out), "|")
	if len(parts) != 2 || parts[0] != "1" {
		t.Fatalf("child must see the held marker: %q", out)
	}
	if n, err := strconv.Atoi(parts[1]); err != nil || n < 0 {
		t.Fatalf("child must see COMMANDEM_SLOT_INDEX as a non-negative integer, got %q", parts[1])
	}
}

// The fast lane and general slot 0 are both "slot 0", so exporting the index
// for both made two concurrent runs share (and wipe) one fixed test HOME
// (Fable review of e5652068c). A fast-lane child must export NO index, and a
// general slot must still export its own, so the two never key the same home.
func TestFastLaneChildExportsNoSlotIndexWhileSlotZeroRuns(t *testing.T) {
	c := newCLI(t)
	started := filepath.Join(c.home, "general-started")
	hold := filepath.Join(c.home, "release")
	gen := exec.Command(binPath, "slot", "run", "--", "sh", "-c",
		"printf '%s' \"$COMMANDEM_SLOT_INDEX\" > "+started+"; while [ ! -e "+hold+" ]; do sleep 0.1; done")
	gen.Env = baseEnv(c.home)
	if err := gen.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(hold, nil, 0o600)
		_ = gen.Wait()
	})
	deadline := time.Now().Add(60 * time.Second)
	var genIdx []byte
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(started); err == nil && len(b) > 0 {
			genIdx = b
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if string(genIdx) != "0" {
		t.Fatalf("the general slot-0 child must export index 0, got %q", genIdx)
	}
	out, _, code := c.run("slot", "run", "--priority", "fast", "--", "sh", "-c", "printf '%s|%s' \"$COMMANDEM_SLOT_HELD\" \"$COMMANDEM_SLOT_INDEX\"")
	if code != 0 {
		t.Fatalf("fast slot run exit %d", code)
	}
	if out != "1|" {
		t.Fatalf("the fast-lane child must be held but export no slot index (it would share slot-0's home), got %q", out)
	}
}
