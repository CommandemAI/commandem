package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestActivityExcludesWorkbenchLaneRealCLI drives the REAL built binary
// (not a fixture of internal functions) to prove the cross-project
// `activity --json` feed excludes an agent-workbench lane by default, and
// that --include-workbenches opts it back in (Mission m-5289c6cc's audit
// finding: a lane shares its base project's git history, so an unscoped
// feed otherwise repeats the same trunk commits/runs under every lane
// name, crowding out everything else).
func TestActivityExcludesWorkbenchLaneRealCLI(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	support := filepath.Join(home, "support")
	base, lane := "lane-e2e-base", "lane-e2e-base-claude-worker"
	for _, tc := range []struct {
		name string
		lane bool
	}{{base, false}, {lane, true}} {
		wd := filepath.Join(home, "projects", tc.name)
		if err := os.MkdirAll(wd, 0o700); err != nil {
			t.Fatal(err)
		}
		toml := fmt.Sprintf("name = %q\nworking_dir = %q\n", tc.name, wd)
		if tc.lane {
			// "agent-worktree" mirrors internal/workbench.Tag -- the same
			// string `commandem workbench new` stamps on a lane's registry
			// entry.
			toml += "tags = [\"agent-worktree\"]\n"
		}
		path := filepath.Join(support, "projects", tc.name+".toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var receipts bytes.Buffer
	ts := time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)
	for _, name := range []string{base, lane} {
		if err := json.NewEncoder(&receipts).Encode(map[string]any{
			"project": name, "kind": "synthetic", "reason": "done",
			"task": name + " receipt canary", "finished_at": ts,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(support, "receipts.jsonl"), receipts.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) []string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Env = append(baseEnv(home), "COMMANDEM_HOME="+support)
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
		if code != 0 {
			t.Fatalf("activity %v exit=%d stderr=%q stdout=%q", args, code, stderr.String(), out.String())
		}
		var decoded struct {
			Events []struct {
				Project string `json:"project"`
			} `json:"events"`
		}
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("decode: %v body=%q", err, out.String())
		}
		projects := make([]string, 0, len(decoded.Events))
		for _, e := range decoded.Events {
			projects = append(projects, e.Project)
		}
		return projects
	}
	has := func(xs []string, s string) bool {
		for _, x := range xs {
			if x == s {
				return true
			}
		}
		return false
	}

	t.Run("default_excludes_lane", func(t *testing.T) {
		projects := run("activity", "--json", "--limit", "20")
		if !has(projects, base) {
			t.Errorf("base project missing from default feed: %v", projects)
		}
		if has(projects, lane) {
			t.Errorf("lane project leaked into default feed: %v", projects)
		}
	})
	t.Run("include_workbenches_shows_both", func(t *testing.T) {
		projects := run("activity", "--json", "--limit", "20", "--include-workbenches")
		if !has(projects, base) || !has(projects, lane) {
			t.Errorf("--include-workbenches must show both projects: %v", projects)
		}
	})
	t.Run("explicit_lane_name_still_resolves", func(t *testing.T) {
		projects := run("activity", lane, "--json", "--limit", "20")
		if !has(projects, lane) {
			t.Errorf("explicit lane pattern did not resolve: %v", projects)
		}
	})
}
