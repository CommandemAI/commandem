package e2e

import (
	"encoding/json"
	"os"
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
	// The fixture registers no Commandem project, so main's history is
	// unreadable and must be listed, never reported as a zero time.
	if !strings.Contains(strings.Join(wire.Ops.Unavailable, ","), "main branch history") {
		t.Fatalf("unreadable main history must be listed: %s", o)
	}
	if _, ok := wire.Ops.Fields["last_landing"]; ok {
		t.Fatalf("last_landing must be absent when main is unreadable: %s", o)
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
