package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These fixtures drive the real CLI with finite synthetic local stores. They
// deliberately use non-Git directories: no commit can mask a missing receipt
// or check event, and no network/provider command belongs in this test.
type projectActivityFixture struct {
	cli     *cli
	support string
	paths   map[string][]byte
}

func newProjectActivityFixture(t *testing.T) *projectActivityFixture {
	t.Helper()
	c := newCLI(t)
	f := &projectActivityFixture{cli: c, support: filepath.Join(c.home, "support"), paths: map[string][]byte{}}
	for _, name := range []string{"scope-target", "scope-target-extra"} {
		wd := filepath.Join(c.home, "projects", name)
		if err := os.MkdirAll(wd, 0o700); err != nil {
			t.Fatal(err)
		}
		f.write(t, filepath.Join(f.support, "projects", name+".toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", name, wd)))
	}
	return f
}

func (f *projectActivityFixture) write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.paths[path] = bytes.Clone(data)
}

func (f *projectActivityFixture) seed(t *testing.T, target bool, foreign int) {
	t.Helper()
	var receipts, history bytes.Buffer
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(project string, index int) {
		ts := base.Add(time.Duration(index) * time.Minute)
		if err := json.NewEncoder(&receipts).Encode(map[string]any{
			"project": project, "kind": "synthetic", "reason": "done",
			"task": project + " receipt canary", "finished_at": ts,
		}); err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(&history).Encode(map[string]any{
			"project": project, "event": "check_recovered", "ts": ts.Add(time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if target {
		add("scope-target", 0)
	}
	for i := 1; i <= foreign; i++ {
		add("scope-target-extra", i)
	}
	f.write(t, filepath.Join(f.support, "receipts.jsonl"), receipts.Bytes())
	f.write(t, filepath.Join(f.support, "history.jsonl"), history.Bytes())
}

func (f *projectActivityFixture) run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = append(baseEnv(f.cli.home), "COMMANDEM_HOME="+f.support)
	cmd.WaitDelay = time.Second
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("INVALID fixture: real CLI exceeded its process bound: %v", ctx.Err())
	}
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("INVALID fixture: real CLI did not start: %v", err)
	}
	for path, original := range f.paths {
		current, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(current, original) {
			t.Errorf("Read-only activity changed a seeded source: %s (%v)", filepath.Base(path), readErr)
		}
	}
	return out.String(), stderr.String(), code
}

func activityFixtureEvents(t *testing.T, out, stderr string, code int) []struct {
	Project string    `json:"project"`
	Kind    string    `json:"kind"`
	TS      time.Time `json:"ts"`
} {
	t.Helper()
	if code != 0 {
		t.Fatalf("INVALID fixture: real activity failed before semantic assertions: exit=%d stderr=%q stdout=%q", code, stderr, out)
	}
	var response struct {
		Events []struct {
			Project string    `json:"project"`
			Kind    string    `json:"kind"`
			TS      time.Time `json:"ts"`
		} `json:"events"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Count != len(response.Events) {
		t.Fatalf("INVALID fixture response: error=%v body=%q", err, out)
	}
	return response.Events
}

func TestActivityExactProjectScopeRealCLI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		foreign int
		limit   string
		want    int
	}{
		{"foreign_isolation", 1, "20", 2},
		{"filter_before_output_limit", 5, "1", 1},
		{"filter_before_global_source_window", 205, "500", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newProjectActivityFixture(t)
			f.seed(t, true, tc.foreign)
			out, stderr, code := f.run(t, "activity", "scope-target", "--json", "--limit", tc.limit)
			events := activityFixtureEvents(t, out, stderr, code)
			if len(events) != tc.want {
				t.Errorf("Exact-project activity got %d rows, want %d eligible rows before limits", len(events), tc.want)
			}
			kinds := map[string]bool{}
			targets, foreign := 0, 0
			for _, event := range events {
				if event.Project != "scope-target" {
					foreign++
				} else {
					targets++
					kinds[event.Kind] = true
				}
			}
			t.Logf("Actual source delivery: exact_target=%d foreign=%d returned=%d output_limit=%s foreign_seeded_per_store=%d", targets, foreign, len(events), tc.limit, tc.foreign)
			if foreign != 0 {
				t.Errorf("Foreign events escaped exact project selection: %d", foreign)
			}
			if tc.want == 2 && (!kinds["run"] || !kinds["check"]) {
				t.Errorf("Eligible target source rows were starved: kinds=%v", kinds)
			}
		})
	}
}

// TestActivityVerifiedRunNotMislabeledRealCLI is the e2e proof for the
// committee-audit fix (Mission: m-6719091c): `activity --json`'s `ok`/
// `significance` for a finished run must follow agents.ReceiptCompleted
// (done/verified/until/goal met), not an exact `reason == "done"` match --
// a "verified" receipt (the --verify-gated completion, and the majority of
// real finished runs per the committee's receipts.jsonl sample) must read
// back as a successful, feature-significant event through the REAL CLI
// binary, both unscoped (`activity --json`) and exact-project
// (`activity <project> --json`, the project-news path).
func TestActivityVerifiedRunNotMislabeledRealCLI(t *testing.T) {
	t.Parallel()
	f := newProjectActivityFixture(t)
	var receipts bytes.Buffer
	ts := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := json.NewEncoder(&receipts).Encode(map[string]any{
		"project": "scope-target", "kind": "autopilot", "reason": "verified",
		"task": "verified run canary", "finished_at": ts,
	}); err != nil {
		t.Fatal(err)
	}
	f.write(t, filepath.Join(f.support, "receipts.jsonl"), receipts.Bytes())

	type verifiedEvent struct {
		Project      string `json:"project"`
		Kind         string `json:"kind"`
		OK           *bool  `json:"ok"`
		Significance string `json:"significance"`
	}
	parse := func(out, stderr string, code int) []verifiedEvent {
		if code != 0 {
			t.Fatalf("INVALID fixture: activity failed: exit=%d stderr=%q stdout=%q", code, stderr, out)
		}
		var response struct {
			Events []verifiedEvent `json:"events"`
		}
		if err := json.Unmarshal([]byte(out), &response); err != nil {
			t.Fatalf("INVALID fixture response: error=%v body=%q", err, out)
		}
		return response.Events
	}
	assertOKFeature := func(t *testing.T, events []verifiedEvent) {
		t.Helper()
		var found bool
		for _, e := range events {
			if e.Kind != "run" {
				continue
			}
			found = true
			if e.OK == nil || !*e.OK {
				t.Errorf("verified run event: ok=%v, want true", e.OK)
			}
			if e.Significance != "feature" {
				t.Errorf("verified run event: significance=%q, want %q", e.Significance, "feature")
			}
		}
		if !found {
			t.Fatal("no run event found in response")
		}
	}
	t.Run("unscoped", func(t *testing.T) {
		out, stderr, code := f.run(t, "activity", "--json", "--limit", "20")
		assertOKFeature(t, parse(out, stderr, code))
		// The general cross-project `activity --json` shape is FROZEN
		// (Mission: m-6719091c): GroupEvents/DropStaleRuns are Project-News-
		// only defaults, and internal/activity.Event deliberately keeps no
		// Group* fields of its own (see GroupedRow's doc comment) precisely
		// so this array never gains a new always-present key. A single
		// ungrouped run with no staleness applied must never show any of
		// Project News' own wire fields here.
		for _, leaked := range []string{"group_count", "group_oldest_ts", "stale_runs_dropped"} {
			if strings.Contains(out, leaked) {
				t.Errorf("frozen activity --json leaked a Project-News-only field %q: %s", leaked, out)
			}
		}
	})
	t.Run("exact_project", func(t *testing.T) {
		out, stderr, code := f.run(t, "activity", "scope-target", "--json", "--limit", "20")
		assertOKFeature(t, parse(out, stderr, code))
	})
}

func TestActivityProjectScopeHealthyOppositesRealCLI(t *testing.T) {
	t.Parallel()
	t.Run("unscoped_keeps_both_projects", func(t *testing.T) {
		f := newProjectActivityFixture(t)
		f.seed(t, true, 1)
		out, stderr, code := f.run(t, "activity", "--json", "--limit", "20")
		events := activityFixtureEvents(t, out, stderr, code)
		if len(events) != 4 {
			t.Fatalf("Fixture delivery/all-source compatibility: got %d, want four rows", len(events))
		}
		projects := map[string]int{}
		for i, event := range events {
			projects[event.Project]++
			if i > 0 && events[i-1].TS.Before(event.TS) {
				t.Errorf("Unscoped feed lost reverse chronology")
			}
		}
		if projects["scope-target"] != 2 || projects["scope-target-extra"] != 2 {
			t.Fatalf("Both exact fixture sources must be delivered: %v", projects)
		}
	})
	t.Run("empty_target_does_not_borrow_foreign_rows", func(t *testing.T) {
		f := newProjectActivityFixture(t)
		f.seed(t, false, 1)
		out, stderr, code := f.run(t, "activity", "scope-target", "--json", "--limit", "20")
		events := activityFixtureEvents(t, out, stderr, code)
		if len(events) != 0 {
			t.Errorf("Empty exact target borrowed %d foreign rows", len(events))
		}
	})
	t.Run("missing_project_refuses", func(t *testing.T) {
		f := newProjectActivityFixture(t)
		f.seed(t, true, 1)
		out, _, code := f.run(t, "activity", "missing-project", "--json")
		if code == 0 || bytes.Contains([]byte(out), []byte("receipt canary")) {
			t.Fatalf("Missing project must refuse, not return private rows: exit=%d stdout=%q", code, out)
		}
	})
}
