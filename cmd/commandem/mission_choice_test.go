package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func choiceGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// A base project "Alpha" with a Mission, and a registered workbench lane
// "Alpha-lane" whose own manifest copy does NOT list that Mission.
func choiceFixture(t *testing.T) (base, lane registry.ProjectConfig) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_REQUIRE_MISSION", "")
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	toml := "name = \"Alpha\"\n\n[[mission]]\n  id = \"m-1234abcd\"\n  title = \"A thing\"\n  status = \"now\"\n  issue = 0\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	choiceGit(t, dir, "init", "-q")
	choiceGit(t, dir, "add", "-A")
	choiceGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-qm", "base")
	laneDir := filepath.Join(t.TempDir(), "lane")
	choiceGit(t, dir, "worktree", "add", "-q", "-b", "agent/x", laneDir)
	laneDir, _ = filepath.EvalSymlinks(laneDir)
	if err := os.WriteFile(filepath.Join(laneDir, registry.ManifestName), []byte("name = \"Alpha-lane\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base = registry.ProjectConfig{Name: "Alpha", WorkingDir: dir}
	lane = registry.ProjectConfig{Name: "Alpha-lane", WorkingDir: laneDir, Tags: []string{"agent-worktree"}}
	for _, p := range []registry.ProjectConfig{base, lane} {
		if _, err := registry.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	return base, lane
}

func TestResolveMissionChoiceTable(t *testing.T) {
	base, lane := choiceFixture(t)
	cases := []struct {
		name      string
		cfg       registry.ProjectConfig
		raw       string
		none      bool
		require   bool
		wantRef   string
		wantID    string
		wantBasis string
		wantWarn  bool
		wantErr   string
	}{
		{name: "bare id on the base", cfg: base, raw: "m-1234abcd", wantRef: "Alpha@m-1234abcd", wantID: "m-1234abcd", wantBasis: "flag"},
		{name: "target ref on the base", cfg: base, raw: "Alpha@m-1234abcd", wantRef: "Alpha@m-1234abcd", wantID: "m-1234abcd", wantBasis: "flag"},
		{name: "base ref on a lane", cfg: lane, raw: "Alpha@m-1234abcd", wantRef: "Alpha@m-1234abcd", wantID: "m-1234abcd", wantBasis: "flag"},
		{name: "bare id on a lane resolves through its base", cfg: lane, raw: "m-1234abcd", wantRef: "Alpha@m-1234abcd", wantID: "m-1234abcd", wantBasis: "flag"},
		{name: "explicit none", cfg: base, none: true, wantBasis: "none"},
		{name: "both flags", cfg: base, raw: "m-1234abcd", none: true, wantErr: "not both"},
		{name: "neither warns and proceeds", cfg: base, wantWarn: true},
		{name: "neither with require refuses", cfg: base, require: true, wantErr: "require_mission"},
		{name: "unknown mission", cfg: base, raw: "m-deadbeef", wantErr: "does not resolve"},
		{name: "a stranger's project ref", cfg: lane, raw: "Other@m-1234abcd", wantErr: "names project"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var warn bytes.Buffer
			got, err := resolveMissionChoiceFrom(c.raw, c.none, c.cfg, "enqueue", c.require, &warn)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("want error containing %q, got %v", c.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Ref != c.wantRef || got.ID != c.wantID || got.Basis != c.wantBasis {
				t.Fatalf("got %+v", got)
			}
			if c.wantWarn != strings.Contains(warn.String(), "no Mission given") {
				t.Fatalf("warning = %q, want warn=%v", warn.String(), c.wantWarn)
			}
		})
	}
}
