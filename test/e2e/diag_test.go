package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type diagMemoryOut struct {
	Memory struct {
		Samples int    `json:"samples"`
		Rising  bool   `json:"rising"`
		Reason  string `json:"reason"`
	} `json:"memory"`
}

var diagHelpLine = regexp.MustCompile(`(?m)^\s*diag\s`)

var devEnv = []string{"COMMANDEM_DEV=1"}

func writeMemoryLog(t *testing.T, c *cli, footprint func(i int) int64, n int) {
	t.Helper()
	path := supportPath(c.home, "diagnostics", "memory.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	t0 := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "{\"ts\":%q,\"uptime_sec\":%d,\"resident_bytes\":1,\"footprint_bytes\":%d}\n",
			t0.Add(time.Duration(i)*5*time.Minute).Format(time.RFC3339), i*300, footprint(i))
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiagMemoryFlagsRiseAndPassesFlat(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// No log yet: not an error, reports no samples.
	out, stderr, code := c.runEnv(devEnv, "diag", "memory", "--json")
	if code != 0 {
		t.Fatalf("empty: exit=%d stderr=%q", code, stderr)
	}
	var m diagMemoryOut
	if err := json.Unmarshal([]byte(out), &m); err != nil || m.Memory.Samples != 0 || m.Memory.Rising {
		t.Fatalf("empty json = %s (%v)", out, err)
	}

	writeMemoryLog(t, c, func(i int) int64 { return int64(500+i*20) << 20 }, 24)
	out, _, code = c.runEnv(devEnv, "diag", "memory", "--json", "--check")
	if code != 1 {
		t.Fatalf("rising must exit 1, got %d: %s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil || !m.Memory.Rising {
		t.Fatalf("rising json = %s (%v)", out, err)
	}

	writeMemoryLog(t, c, func(i int) int64 { return int64(600+(i%3)*10) << 20 }, 24)
	out, _, code = c.runEnv(devEnv, "diag", "memory", "--json", "--check")
	if code != 0 {
		t.Fatalf("flat must exit 0, got %d: %s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil || m.Memory.Rising {
		t.Fatalf("flat json = %s (%v)", out, err)
	}
}

func TestDiagLagErrorsCleanlyWhenAppNotRunning(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// A pid that cannot exist: dry-run names the plan; a real run fails on stderr.
	out, stderr, code := c.runEnv(devEnv, "diag", "lag", "--dry-run", "--pid", "2147483000", "--json")
	if code != 0 || !strings.Contains(out, `"dry_run": true`) {
		t.Fatalf("dry-run: exit=%d out=%q stderr=%q", code, out, stderr)
	}
	if _, _, code := c.runEnv(devEnv, "diag", "bogus"); code != 2 {
		t.Fatalf("unknown subcommand must exit 2, got %d", code)
	}
	if _, _, code := c.runEnv(devEnv, "diag", "lag", "--seconds", "999"); code != 2 {
		t.Fatalf("bad --seconds must exit 2, got %d", code)
	}
}

func TestDiagIsDevModeOnly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// Off by default: refused, nothing on stdout, error on stderr.
	for _, args := range [][]string{{"diag", "memory"}, {"diag", "lag", "--dry-run"}} {
		out, stderr, code := c.run(args...)
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "dev mode only") {
			t.Fatalf("%v outside dev mode: exit=%d out=%q stderr=%q", args, code, out, stderr)
		}
	}
	// Hidden from the help listing.
	if out, _, _ := c.run("--help"); diagHelpLine.MatchString(out) {
		t.Fatalf("diag must be hidden from help: %s", out)
	}
	// The pref turns it on without the env var.
	if _, stderr, code := c.run("prefs", "dev_mode", "true"); code != 0 {
		t.Fatalf("prefs dev_mode true: %q", stderr)
	}
	if _, stderr, code := c.run("diag", "memory"); code != 0 {
		t.Fatalf("diag memory with dev_mode pref: exit=%d stderr=%q", code, stderr)
	}
	if _, _, code := c.run("prefs", "dev_mode", "false"); code != 0 {
		t.Fatal("prefs dev_mode false")
	}
	if _, _, code := c.run("diag", "memory"); code == 0 {
		t.Fatal("diag must be refused again after dev_mode false")
	}
	// COMMANDEM_DEV=1 alone also works.
	if _, stderr, code := c.runEnv(devEnv, "diag", "memory"); code != 0 {
		t.Fatalf("env dev mode: %q", stderr)
	}
}
