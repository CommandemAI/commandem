package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestStatusJSONExcludesResearchFixtureFromAttention drives the REAL built
// binary end to end: two registered projects share an identical FAILING
// periodic check, one tagged research-fixture and one not. `status --json`
// must list the plain project in attention_projects and must NOT list the
// tagged one -- the owner's 2026-10-20 directive ("exclude research-fixture
// projects from attention too"), fixing the gap where a Swift-only sidebar
// hide (SidebarTree.fixtureTag) never reached the Go attention policy.
func TestStatusJSONExcludesResearchFixtureFromAttention(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	plain, fixture := "attn-e2e-plain", "attn-e2e-fixture"

	for _, tc := range []struct {
		name string
		tags string
	}{
		{plain, ""},
		{fixture, `tags = ["research-fixture"]` + "\n"},
	} {
		dir := filepath.Join(c.home, "Code", tc.name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(dir, "commandem.toml"),
			fmt.Sprintf("name = %q\ncheck_command = \"true\"\n%s", tc.name, tc.tags))
		if _, stderr, code := c.run("add", dir); code != 0 {
			t.Fatalf("add %s exited %d: %s", tc.name, code, stderr)
		}
	}

	// Seed an identical FAILING check result for both projects directly in
	// check_state.json -- the same fixture technique TestPerCheckAck uses,
	// since `commandem check`/`daemon` aren't a good fit for a hermetic
	// one-shot test. Shape mirrors internal/checks' on-disk store
	// (checkAckStoreJSON in checkack_test.go), reproduced here because that
	// package is internal to the binary under test.
	type result struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Msg  string `json:"msg,omitempty"`
	}
	type report struct {
		ProjectName  string    `json:"project"`
		CheckCommand string    `json:"check_command"`
		WorkingDir   string    `json:"working_dir"`
		Results      []result  `json:"results"`
		ExitCode     int       `json:"exit_code"`
		StartedAt    time.Time `json:"started_at"`
	}
	store := struct {
		SchemaVersion int               `json:"schema_version"`
		Reports       map[string]report `json:"reports"`
	}{
		SchemaVersion: 1,
		Reports: map[string]report{
			plain: {
				ProjectName: plain, CheckCommand: "true", WorkingDir: filepath.Join(c.home, "Code", plain),
				Results:  []result{{Name: "test", OK: false, Msg: "Traceback (most recent call last): boom"}},
				ExitCode: 1, StartedAt: time.Now().UTC(),
			},
			fixture: {
				ProjectName: fixture, CheckCommand: "true", WorkingDir: filepath.Join(c.home, "Code", fixture),
				Results:  []result{{Name: "test", OK: false, Msg: "Traceback (most recent call last): boom"}},
				ExitCode: 1, StartedAt: time.Now().UTC(),
			},
		},
	}
	supportDir := filepath.Join(c.home, "Library", "Application Support", "commandem")
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(supportDir, "check_state.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Drop the snapshot cache so the freshly seeded check state is read
	// (internal/cache is a 5s-TTL file-backed cache shared by every
	// invocation in this HOME).
	_ = os.Remove(filepath.Join(supportDir, "snapshot-cache.json"))

	out, stderr, code := c.run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json exited %d: %s", code, stderr)
	}
	var decoded struct {
		Summary struct {
			AttentionProjects []string `json:"attention_projects"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode status --json: %v\nbody=%s", err, out)
	}
	has := func(xs []string, s string) bool {
		for _, x := range xs {
			if x == s {
				return true
			}
		}
		return false
	}
	if !has(decoded.Summary.AttentionProjects, plain) {
		t.Errorf("plain project with a failing check missing from attention_projects: %v", decoded.Summary.AttentionProjects)
	}
	if has(decoded.Summary.AttentionProjects, fixture) {
		t.Errorf("research-fixture project leaked into attention_projects despite the same failing check: %v",
			decoded.Summary.AttentionProjects)
	}
}

// TestActivityJSONSignificanceFeatureRealCLI drives the real binary's
// `activity --json --significance feature` to prove the shared
// internal/activity.FilterBySignificance helper is wired end to end on the
// cross-project feed: a Conventional-Commits "feat:" subject classifies
// feature and survives the filter; a "chore:" subject classifies
// maintenance and is dropped.
func TestActivityJSONSignificanceFeatureRealCLI(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, "Code", "activity-sig-e2e")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"activity-sig-e2e\"\n")
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "user.email", "t@e.com")
	git("config", "user.name", "t")
	writeF(t, filepath.Join(dir, "a.txt"), "a\n")
	git("add", "-A")
	git("commit", "-q", "-m", "chore: housekeeping only")
	writeF(t, filepath.Join(dir, "b.txt"), "b\n")
	git("add", "-A")
	git("commit", "-q", "-m", "feat: add the real feature")

	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	out, stderr, code := c.run("activity", "--json", "--limit", "20", "--significance", "feature")
	if code != 0 {
		t.Fatalf("activity --json --significance feature exited %d: %s", code, stderr)
	}
	var decoded struct {
		Events []struct {
			Title        string `json:"title"`
			Significance string `json:"significance"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode activity --json: %v\nbody=%s", err, out)
	}
	if len(decoded.Events) == 0 {
		t.Fatalf("expected at least the feat: commit to survive the filter, got none: %s", out)
	}
	for _, e := range decoded.Events {
		if e.Significance != "feature" {
			t.Errorf("--significance feature leaked a non-feature event: %+v", e)
		}
		if e.Title == "chore: housekeeping only" {
			t.Errorf("the chore: (maintenance) commit should have been filtered out: %+v", e)
		}
	}
}
