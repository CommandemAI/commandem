package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `commandem ack <pattern> --check <name>`: a PER-CHECK acknowledge keyed by
// project + check name + sha256(the check's current failure message),
// distinct from the whole-project ack. Trigger (CLAUDE.md roadmap Mission
// "Per-check acknowledge for known failing health checks"): Project3's hourly
// patch-status check deliberately reports ok:false until a human reviews
// upstream data, and project-level ack can't dismiss just that one check
// without hiding a genuinely NEW failure on the same check (rules.Hash folds
// only check name:ok, never the message). Blackbox on the real binary,
// seeding check_state.json directly (the same fixture technique the e2e
// harness already uses for ~/.claude transcripts) because neither
// `commandem check` nor `commandem daemon` is a good fit for a hermetic,
// one-shot test -- the former doesn't persist to the store and the latter is
// a long-running scheduler loop.
type checkAckStatusJSON struct {
	Sources struct {
		Polaris []struct {
			Name               string   `json:"name"`
			CheckOK            *bool    `json:"check_ok"`
			AcknowledgedCount  int      `json:"acknowledged_count"`
			AcknowledgedChecks []string `json:"acknowledged_checks"`
			CheckResults       []struct {
				Name         string `json:"name"`
				OK           bool   `json:"ok"`
				Msg          string `json:"msg"`
				Acknowledged bool   `json:"acknowledged"`
			} `json:"check_results"`
		} `json:"polaris"`
	} `json:"sources"`
	Summary struct {
		Attention         int      `json:"attention"`
		AttentionProjects []string `json:"attention_projects"`
	} `json:"summary"`
}

// checkAckStoreJSON mirrors internal/checks' on-disk check_state.json shape
// (checkStoreFile/Report/Result), reproduced here because that package is
// internal to the binary under test, not importable from the e2e package.
type checkAckStoreJSON struct {
	SchemaVersion int                       `json:"schema_version"`
	Reports       map[string]checkAckReport `json:"reports"`
}

type checkAckReport struct {
	ProjectName  string           `json:"project"`
	CheckCommand string           `json:"check_command"`
	WorkingDir   string           `json:"working_dir"`
	Results      []checkAckResult `json:"results"`
	ExitCode     int              `json:"exit_code"`
	StartedAt    time.Time        `json:"started_at"`
}

type checkAckResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Msg  string `json:"msg,omitempty"`
}

func TestPerCheckAck(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "project3"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"),
		fmt.Sprintf("name = %q\ncheck_command = \"true\"\n", name))
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	supportDir := filepath.Join(c.home, "Library", "Application Support", "commandem")
	storePath := filepath.Join(supportDir, "check_state.json")
	// internal/cache is a file-backed, 5s-TTL snapshot cache shared by every
	// commandem invocation in this HOME (status/ack/stream all read it
	// cache-first). Successive subprocess runs in this test land well within
	// that window, so each re-seed also drops the cache file -- otherwise a
	// later step would observe the FIRST snapshot it ever fetched instead of
	// the freshly-seeded check_state.json.
	seedCheckStore := func(msg string, buildOK bool) {
		t.Helper()
		if err := os.MkdirAll(supportDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(supportDir, "snapshot-cache.json"))
		store := checkAckStoreJSON{
			SchemaVersion: 1,
			Reports: map[string]checkAckReport{
				name: {
					ProjectName:  name,
					CheckCommand: "true",
					WorkingDir:   dir,
					Results: []checkAckResult{
						{Name: "patch-status", OK: false, Msg: msg},
						{Name: "build", OK: buildOK},
					},
					ExitCode:  1,
					StartedAt: time.Now().UTC(),
				},
			},
		}
		data, err := json.MarshalIndent(store, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(storePath, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	statusJSON := func() checkAckStatusJSON {
		t.Helper()
		out, stderr, code := c.run("status", "--json")
		if code != 0 {
			t.Fatalf("status --json exit %d: %s", code, stderr)
		}
		var v checkAckStatusJSON
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("status --json decode: %v\n%s", err, out)
		}
		return v
	}
	inAttention := func(v checkAckStatusJSON) bool {
		for _, n := range v.Summary.AttentionProjects {
			if n == name {
				return true
			}
		}
		return false
	}
	projectRow := func(v checkAckStatusJSON) (p struct {
		Name               string   `json:"name"`
		CheckOK            *bool    `json:"check_ok"`
		AcknowledgedCount  int      `json:"acknowledged_count"`
		AcknowledgedChecks []string `json:"acknowledged_checks"`
		CheckResults       []struct {
			Name         string `json:"name"`
			OK           bool   `json:"ok"`
			Msg          string `json:"msg"`
			Acknowledged bool   `json:"acknowledged"`
		} `json:"check_results"`
	}, ok bool,
	) {
		for _, row := range v.Sources.Polaris {
			if row.Name == name {
				return row, true
			}
		}
		return p, false
	}

	const msg1 = "Standard/BG patches pending upstream review"
	const msg2 = "Standard/BG patches: a DIFFERENT upstream failure"

	// 1. Before any ack: a failing check raises attention.
	seedCheckStore(msg1, true)
	v := statusJSON()
	if !inAttention(v) {
		t.Fatalf("expected %s in attention before any ack; summary=%+v", name, v.Summary)
	}

	// 2. Ack the specific check.
	out, stderr, code := c.run("ack", name, "--check", "patch-status")
	if code != 0 || !strings.Contains(out, "acked") || !strings.Contains(out, "patch-status") {
		t.Fatalf("ack --check exit %d, out=%q stderr=%q", code, out, stderr)
	}

	// 3. Acked + unchanged message: stays acked ACROSS RERUNS (run status
	// twice), attention is cleared, and the project carries the additive
	// acknowledged fields.
	for i := 0; i < 2; i++ {
		v = statusJSON()
		if inAttention(v) {
			t.Fatalf("rerun %d: %s still in attention after acking its only failing check; summary=%+v", i, name, v.Summary)
		}
		row, ok := projectRow(v)
		if !ok {
			t.Fatalf("rerun %d: %s missing from sources.polaris", i, name)
		}
		if row.AcknowledgedCount != 1 || len(row.AcknowledgedChecks) != 1 || row.AcknowledgedChecks[0] != "patch-status" {
			t.Fatalf("rerun %d: acknowledged fields = count=%d checks=%v, want 1/[patch-status]",
				i, row.AcknowledgedCount, row.AcknowledgedChecks)
		}
		var sawAcked bool
		for _, cr := range row.CheckResults {
			if cr.Name == "patch-status" {
				if !cr.Acknowledged {
					t.Fatalf("rerun %d: patch-status CheckResult.Acknowledged = false, want true", i)
				}
				sawAcked = true
			}
		}
		if !sawAcked {
			t.Fatalf("rerun %d: patch-status missing from check_results", i)
		}
	}

	// 4. A CHANGED failure message on the SAME check resurfaces (the gap
	// whole-project ack cannot close: name:ok is unchanged, only msg moved).
	seedCheckStore(msg2, true)
	v = statusJSON()
	if !inAttention(v) {
		t.Fatalf("changed message should resurface %s into attention; summary=%+v", name, v.Summary)
	}

	// 5. Re-ack the NEW message, then a DIFFERENT failing check (build) still
	// raises attention even though patch-status stays acked.
	if _, stderr, code := c.run("ack", name, "--check", "patch-status"); code != 0 {
		t.Fatalf("re-ack exited %d: %s", code, stderr)
	}
	v = statusJSON()
	if inAttention(v) {
		t.Fatalf("expected attention clear right after re-ack; summary=%+v", v.Summary)
	}
	seedCheckStore(msg2, false) // build now fails too, unacked
	v = statusJSON()
	if !inAttention(v) {
		t.Fatalf("a DIFFERENT unacknowledged failing check (build) should still raise attention; summary=%+v", v.Summary)
	}
	row, ok := projectRow(v)
	if !ok {
		t.Fatalf("%s missing from sources.polaris", name)
	}
	if row.AcknowledgedCount != 1 || row.AcknowledgedChecks[0] != "patch-status" {
		t.Fatalf("acknowledged fields should still name only patch-status: count=%d checks=%v",
			row.AcknowledgedCount, row.AcknowledgedChecks)
	}

	// 6. --clear removes the ack and the check resurfaces immediately
	// (independent of its message).
	seedCheckStore(msg2, true) // build passing again, isolate to patch-status
	if _, stderr, code := c.run("ack", name, "--check", "patch-status", "--clear"); code != 0 {
		t.Fatalf("ack --check --clear exited %d: %s", code, stderr)
	}
	v = statusJSON()
	if !inAttention(v) {
		t.Fatalf("expected %s in attention after --clear; summary=%+v", name, v.Summary)
	}

	// 7. --for sets an expiry; an ALREADY-PASSED expiry (negative duration)
	// resurfaces the check immediately, deterministically (no sleep needed).
	if _, stderr, code := c.run("ack", name, "--check", "patch-status", "--for", "-1h"); code != 0 {
		t.Fatalf("ack --check --for -1h exited %d: %s", code, stderr)
	}
	v = statusJSON()
	if !inAttention(v) {
		t.Fatalf("an already-expired per-check ack should not suppress attention; summary=%+v", v.Summary)
	}
}
