package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// `metrics --ops --json` (Mission m-c69b1011) reads a fixture support dir
// only: a top-level "ops" key, a source on every field, the newest done
// receipt as last_landing, and no write (no samples or daily line).
func TestMetricsOpsReportsSourcedFieldsWithoutWrites(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		root = filepath.Join(c.home, ".local", "share", "commandem")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-90 * time.Minute).Format(time.RFC3339)
	receipt := `{"v":1,"at":"` + at + `","project":"P","branch":"b","head":"abc","worktree":"/w"}` + "\n"
	if err := os.WriteFile(filepath.Join(root, "done-receipts.jsonl"), []byte(receipt), 0o600); err != nil {
		t.Fatal(err)
	}
	o, e, code := c.run("metrics", "--ops", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, o, e)
	}
	var wire struct {
		Ops struct {
			Fields map[string]struct {
				Value  any    `json:"value"`
				Source string `json:"source"`
			} `json:"fields"`
			Unavailable []string `json:"unavailable"`
		} `json:"ops"`
	}
	if err := json.Unmarshal([]byte(o), &wire); err != nil {
		t.Fatalf("not JSON with an ops key: %v\n%s", err, o)
	}
	for k, f := range wire.Ops.Fields {
		if f.Source == "" {
			t.Fatalf("field %s has no source: %s", k, o)
		}
	}
	// The fixture registers no Commandem checkout (a fresh machine): main's
	// history is absent, not unreadable, so nothing is listed unavailable and
	// the Admiral's T18 stays quiet; last_landing is simply absent.
	if len(wire.Ops.Unavailable) != 0 {
		t.Fatalf("a fresh machine must list no unavailable source: %s", o)
	}
	if _, ok := wire.Ops.Fields["last_landing"]; ok {
		t.Fatalf("last_landing must be absent with no registered checkout: %s", o)
	}
	// The receipt's head is not on any trunk, so it counts as one ready head.
	if n, _ := wire.Ops.Fields["ready_heads"].Value.(float64); n != 1 {
		t.Fatalf("ready_heads = %v, want 1: %s", wire.Ops.Fields["ready_heads"].Value, o)
	}
	for _, f := range []string{"ops_samples.jsonl", "metrics_daily.jsonl"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			t.Fatalf("metrics --ops must not write %s", f)
		}
	}
	if o, e, code := c.run("metrics", "--ops", "--reliability"); code != 2 || !strings.Contains(e, "mutually exclusive") {
		t.Fatalf("--ops with --reliability must be refused (exit %d): %s %s", code, o, e)
	}
}

func TestMetricsOpsDistinguishesAbsentAndUnreadableMain(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Commandem")
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("branch", "-M", "fixture")
	check := func(wantLastLanding, wantUnavailable bool) {
		t.Helper()
		out, stderr, code := c.run("metrics", "--ops", "--json")
		if code != 0 {
			t.Fatalf("metrics exit %d: %s", code, stderr)
		}
		var wire struct {
			Ops struct {
				Fields      map[string]json.RawMessage `json:"fields"`
				Unavailable []string                   `json:"unavailable"`
			} `json:"ops"`
		}
		if err := json.Unmarshal([]byte(out), &wire); err != nil {
			t.Fatalf("metrics JSON: %v\n%s", err, out)
		}
		_, hasLastLanding := wire.Ops.Fields["last_landing"]
		if hasLastLanding != wantLastLanding {
			t.Errorf("last_landing present = %v, want %v: %s", hasLastLanding, wantLastLanding, out)
		}
		unavailable := false
		for _, source := range wire.Ops.Unavailable {
			if source == "main branch history" {
				unavailable = true
			}
		}
		if unavailable != wantUnavailable {
			t.Errorf("main branch history unavailable = %v, want %v: %s", unavailable, wantUnavailable, out)
		}
	}
	check(false, false)
	git("branch", "main")
	check(true, false)
	writeF(t, filepath.Join(repo, ".git", "refs", "heads", "main"), "malformed ref fixture\n")
	check(false, true)
}

func TestAdmiralOpsRecordsOnlyOnWatchTick(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	daily := supportPath(c.home, "metrics_daily.jsonl")
	if _, stderr, code := c.run("admiral", "status", "--json"); code != 0 {
		t.Fatalf("status exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(daily); !os.IsNotExist(err) {
		t.Fatalf("status created or could not inspect the daily metrics ledger: %v", err)
	}
	// Pin a low load: the watch tick skips itself above 6.0 per core, so on a
	// busy host the real reading would record nothing (t-ead371b3).
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_TEST_ADMIRAL_LOAD_PER_CORE=0.1"}, "admiral", "tick", "--once", "--json"); code != 0 {
		t.Fatalf("watch tick exit %d: %s", code, stderr)
	}
	raw, err := os.ReadFile(daily)
	if err != nil {
		t.Fatalf("watch tick did not record daily metrics: %v", err)
	}
	var sample struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &sample); err != nil || sample.SchemaVersion == 0 {
		t.Fatalf("watch tick wrote invalid daily metrics: %v\n%s", err, raw)
	}
}

// The production skip rule is intact: a pinned load above 6.0 per core skips
// the tick and records nothing, the same path a genuinely busy host takes.
func TestAdmiralWatchTickStillSkipsUnderHighLoad(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	daily := supportPath(c.home, "metrics_daily.jsonl")
	out, stderr, code := c.runEnv([]string{"COMMANDEM_TEST_ADMIRAL_LOAD_PER_CORE=7.0"}, "admiral", "tick", "--once", "--json")
	if code != 0 {
		t.Fatalf("tick exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"skipped": true`) || !strings.Contains(out, "over 6.0") {
		t.Fatalf("a load of 7.0 per core must skip the tick: %s", out)
	}
	if _, err := os.Stat(daily); !os.IsNotExist(err) {
		t.Fatalf("a skipped tick recorded daily metrics: %v", err)
	}
}
