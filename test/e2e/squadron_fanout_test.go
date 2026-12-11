package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/squadfanout"
)

func TestSquadronFanoutPreview(t *testing.T) {
	c, repo, base := fanoutFixture(t)
	file := fanoutFile(t, fanoutSlice("first", "internal/first"), fanoutSlice("second", "internal/second"))
	out, stderr, code := c.runEnv(fanoutTrap(t, c), "squadron", "fanout", "alpha", "--slices", file, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("fanout preview exit %d, stderr %q, stdout %q", code, stderr, out)
	}
	var reply struct {
		Fanout struct {
			DryRun     bool   `json:"dry_run"`
			BaseCommit string `json:"base_commit"`
			SquadronID string `json:"squadron_id"`
			Members    []struct {
				ID        string `json:"id"`
				Freshness string `json:"freshness"`
			} `json:"members"`
		} `json:"squadron_fanout"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		t.Fatalf("decode named fanout output: %v\n%s", err, out)
	}
	p := reply.Fanout
	if !p.DryRun || p.BaseCommit != base || p.SquadronID != "" || len(p.Members) != 2 || p.Members[0].ID != "first" || p.Members[1].ID != "second" || p.Members[0].Freshness != "fresh" || p.Members[1].Freshness != "fresh" {
		t.Errorf("unexpected default dry-run: %+v", p)
	}
	fanoutNoWork(t, c, repo)
}

func TestSquadronFanoutRefusesConflictsCapacityAndLanded(t *testing.T) {
	c, repo, base := fanoutFixture(t)
	tooMany := make([]map[string]any, 9) // one past the eight-slot Claude pool cap
	for i := range tooMany {
		id := fmt.Sprintf("worker-%d", i)
		tooMany[i] = fanoutSlice(id, "internal/"+id)
	}
	landed := fanoutSlice("landed", "internal/landed")
	landed["freshness"] = map[string]string{"commit": base}
	for _, tc := range []struct {
		name, reason string
		slices       []map[string]any
	}{
		{"nested overlap", "overlap", []map[string]any{fanoutSlice("first", "internal/first"), fanoutSlice("second", "internal/first/detail.go")}},
		{"provider cap", "capacity", tooMany},
		{"already landed", "already_landed", []map[string]any{landed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := fanoutFile(t, tc.slices...)
			out, stderr, code := c.runEnv(fanoutTrap(t, c), "squadron", "fanout", "alpha", "--slices", file, "--execute", "--json")
			if code == 0 || out != "" || !strings.Contains(stderr, tc.reason) {
				t.Errorf("fanout exit %d, stdout %q, stderr %q, want %s refusal", code, out, stderr, tc.reason)
			}
			fanoutNoWork(t, c, repo)
		})
	}
}

func fanoutFixture(t *testing.T) (*cli, string, string) {
	t.Helper()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	fanoutGit(t, repo, "branch", "-M", "main")
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Fanout fixture\"\nstatus = \"now\"\n")
	fanoutGit(t, repo, "add", "commandem.toml")
	fanoutGit(t, repo, "commit", "-qm", "add Mission")
	return c, repo, fanoutGit(t, repo, "rev-parse", "main")
}

func fanoutSlice(id, scope string) map[string]any {
	return map[string]any{
		"id": id, "provider": "claude", "objective": "Implement " + id,
		"paths": []string{scope}, "verify": "test -f main.go",
		"freshness": map[string][]string{"paths": {scope + "/landed.txt"}},
	}
}

func fanoutFile(t *testing.T, slices ...map[string]any) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"schema_version": 1, "title": "Fanout fixture", "mission": "m-1234abcd", "slices": slices,
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "slices.json")
	writeF(t, file, string(body))
	return file
}

func fanoutNoWork(t *testing.T, c *cli, repo string) {
	t.Helper()
	if w := fanoutGit(t, repo, "worktree", "list", "--porcelain"); strings.Count(w, "worktree ") != 1 {
		t.Errorf("preview or refusal created a workbench: %s", w)
	}
	for _, dir := range []string{"squadrons", "workbench-reservations", "workbenches", "team_briefs"} {
		if files, err := os.ReadDir(supportPath(c.home, dir)); err == nil && len(files) > 0 {
			t.Errorf("preview or refusal created %s files: %v", dir, files)
		}
	}
	if _, err := os.Stat(filepath.Join(c.home, "fanout-provider-called")); !os.IsNotExist(err) {
		t.Errorf("preview or refusal entered the fake provider: %v", err)
	}
}

func fanoutTrap(t *testing.T, c *cli) []string {
	t.Helper()
	fake := filepath.Join(c.home, "trap-claude")
	body := "#!/bin/sh\n: > \"$HOME/fanout-provider-called\"\nexit 97\n"
	if err := os.WriteFile(fake, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	return []string{"COMMANDEM_CLAUDE_BIN=" + fake}
}

func fanoutGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestSquadronFanoutExecutesOnlyFakePooledWorkers(t *testing.T) {
	c, repo, base := fanoutFixture(t)
	file := fanoutFile(t, fanoutSlice("first", "internal/first"), fanoutSlice("second", "internal/second"))
	fake := filepath.Join(c.home, "fake-fanout-claude")
	body := `#!/bin/sh
if [ "${1-}" = --version ]; then printf '%s\n' '2.1.0 (Claude Code)'; exit 0; fi
bench=${PWD##*/}
for input do
    case "$input" in
        *'<commandem_orders version='*) printf '%s\n' "$input" > "$HOME/$bench-first-turn.txt" ;;
    esac
done
[ -s "$HOME/$bench-first-turn.txt" ] || exit 98
printf '%s\n' '{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"fake-fanout-session","total_cost_usd":0}'
`
	if err := os.WriteFile(fake, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	out, stderr, code := runFanoutWithLoad(t, c, "quiet", env, file)
	if code != 0 {
		t.Fatalf("fake fanout exit %d: %s\n%s", code, stderr, out)
	}
	var reply struct {
		Fanout struct {
			SquadronID string `json:"squadron_id"`
			BaseCommit string `json:"base_commit"`
			Members    []struct {
				ID, Slot, Status, Branch, Dir string
				BriefID                       string `json:"brief_id"`
			} `json:"members"`
		} `json:"squadron_fanout"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		t.Fatalf("decode fake fanout response: %v\n%s", err, out)
	}
	p := reply.Fanout
	if !strings.HasPrefix(p.SquadronID, "sq-") || p.BaseCommit != base || len(p.Members) != 2 {
		t.Fatalf("unexpected execute result: %+v", p)
	}
	if p.Members[0].Slot == p.Members[1].Slot || fanoutGit(t, repo, "rev-parse", "main") != base {
		t.Fatalf("members did not receive distinct slots or main changed: %+v", p.Members)
	}
	if worktrees := fanoutGit(t, repo, "worktree", "list", "--porcelain"); strings.Count(worktrees, "worktree ") != 3 {
		t.Errorf("dispatch used a disposable or extra worktree:\n%s", worktrees)
	}
	for _, m := range p.Members {
		if m.Status != "done" || !strings.HasPrefix(m.Slot, "claude-") || m.Branch != "agent/"+m.Slot || !strings.HasPrefix(m.BriefID, "tb-") {
			t.Fatalf("member not completed with a pooled slot and Orders: %+v", m)
		}
		payload, err := os.ReadFile(filepath.Join(c.home, filepath.Base(m.Dir)+"-first-turn.txt"))
		if err != nil || !strings.Contains(string(payload), m.BriefID) || !strings.Contains(string(payload), "internal/"+m.ID) {
			t.Errorf("fake provider did not receive %s scoped Orders: %s, %v", m.ID, payload, err)
		}
		lease, err := os.ReadFile(supportPath(c.home, "workbenches", "alpha", m.Slot+".json"))
		if err != nil || !strings.Contains(string(lease), p.SquadronID) || !strings.Contains(string(lease), `"member_id": "`+m.ID+`"`) {
			t.Errorf("slice %s has no matching lease: %s, %v", m.ID, lease, err)
		}
		if _, err := os.Stat(supportPath(c.home, "team_briefs", m.BriefID+".json")); err != nil {
			t.Errorf("Orders %s were not stored: %v", m.BriefID, err)
		}
	}
	if members, _ := squadronShowJSON(t, c, p.SquadronID)["members"].([]any); len(members) != 3 {
		t.Errorf("expected one launcher and two slices, got %v", members)
	}
}

func TestSquadronFanoutRetainsFailedWorkerWork(t *testing.T) {
	c, repo, _ := fanoutFixture(t)
	file := fanoutFile(t, fanoutSlice("failed", "internal/failed"))
	fake := filepath.Join(c.home, "fake-failing-claude")
	body := `#!/bin/sh
if [ "${1-}" = --version ]; then printf '%s\n' '2.1.0 (Claude Code)'; exit 0; fi
printf '%s\n' 'partial work' > fixture-owned.txt
exit 23
`
	if err := os.WriteFile(fake, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	out, stderr, code := runFanoutWithLoad(t, c, "quiet", env, file)
	if code == 0 || out != "" || !strings.Contains(stderr, "slice failed ended unsuccessfully") {
		t.Fatalf("failed fake must refuse without a successful JSON result: %d, %s, %s", code, out, stderr)
	}
	slot := filepath.Join(filepath.Dir(repo), "worktrees", "alpha-claude-1")
	if _, err := os.Stat(filepath.Join(slot, "fixture-owned.txt")); err != nil {
		t.Errorf("failed worker's work was lost: %v", err)
	}
	orders, err := os.ReadDir(supportPath(c.home, "team_briefs"))
	if err != nil || len(orders) != 1 {
		t.Errorf("failed worker's dispatched Orders were not preserved: %v, %v", orders, err)
	}
	lease, err := os.ReadFile(supportPath(c.home, "workbenches", "alpha", "claude-1.json"))
	if err != nil || !strings.Contains(string(lease), `"member_id": "failed"`) {
		t.Errorf("failed worker's lease was not preserved: %s, %v", lease, err)
	}
}

func TestSquadronFanoutRollsBackAnIncompleteTake(t *testing.T) {
	c, repo, _ := fanoutFixture(t)
	if _, stderr, code := c.run("prefs", "--set", "workbench_pool_size", "2"); code != 0 {
		t.Fatalf("restrict fixture pool: %d %s", code, stderr)
	}
	if _, stderr, code := c.run("workbench", "new", "claude-2", "alpha"); code != 0 {
		t.Fatalf("seed busy fixture workbench: %d %s", code, stderr)
	}
	busy := filepath.Join(filepath.Dir(repo), "worktrees", "alpha-claude-2")
	writeF(t, filepath.Join(busy, "private-fixture.txt"), "own work")
	file := fanoutFile(t, fanoutSlice("first", "internal/first"), fanoutSlice("second", "internal/second"))
	out, stderr, code := runFanoutWithLoad(t, c, "quiet", fanoutTrap(t, c), file)
	if code == 0 || out != "" || !strings.Contains(stderr, "could not take a workbench for slice second") {
		t.Fatalf("partial allocation exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if _, err := os.Stat(supportPath(c.home, "workbenches", "alpha", "claude-1.json")); !os.IsNotExist(err) {
		t.Errorf("unused lease was not rolled back: %v", err)
	}
	if data, err := os.ReadFile(supportPath(c.home, "workbench-reservations", "alpha.json")); err != nil || strings.Contains(string(data), "claude-1") {
		t.Errorf("unused reservation was not rolled back: %s, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(c.home, "fanout-provider-called")); !os.IsNotExist(err) {
		t.Errorf("partial allocation entered the fake provider: %v", err)
	}
	if _, err := os.Stat(filepath.Join(busy, "private-fixture.txt")); err != nil {
		t.Errorf("preexisting work was removed: %v", err)
	}
}

func TestSquadronFanoutRejectsMainChangedAfterPreflight(t *testing.T) {
	c, repo, _ := fanoutFixture(t)
	manifest := filepath.Join(repo, "commandem.toml")
	body, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	// The registered setup hook runs after the freshness check and allocation.
	setup := "git -C " + strconv.Quote(repo) + " commit --allow-empty -m moved-main"
	writeF(t, manifest, string(body)+"\n[workbench]\nsetup = "+strconv.Quote(setup)+"\n")
	fanoutGit(t, repo, "add", "commandem.toml")
	fanoutGit(t, repo, "commit", "-qm", "add setup race fixture")
	before := fanoutGit(t, repo, "rev-parse", "main")
	file := fanoutFile(t, fanoutSlice("first", "internal/first"))
	out, stderr, code := runFanoutWithLoad(t, c, "quiet", fanoutTrap(t, c), file)
	if code == 0 || out != "" || !strings.Contains(stderr, "main moved after the fanout freshness check") {
		t.Fatalf("moving main did not block dispatch: %d, %s, %s", code, out, stderr)
	}
	if after := fanoutGit(t, repo, "rev-parse", "main"); after == before {
		t.Error("setup hook did not deliver the moving-main control")
	}
	if _, err := os.Stat(filepath.Join(c.home, "fanout-provider-called")); !os.IsNotExist(err) {
		t.Errorf("provider was entered after main moved: %v", err)
	}
	if _, err := os.Stat(supportPath(c.home, "workbenches", "alpha", "claude-1.json")); !os.IsNotExist(err) {
		t.Errorf("moving main retained an unused lease: %v", err)
	}
}

func TestSquadronFanoutRefusesHighLoadWithoutAllocating(t *testing.T) {
	c, repo, _ := fanoutFixture(t)
	file := fanoutFile(t, fanoutSlice("first", "internal/first"))
	out, stderr, code := runFanoutWithLoad(t, c, "heavy", fanoutTrap(t, c), file)
	want := fmt.Sprintf("machine load %.1f exceeds fanout capacity of %d", float64(squadfanout.MaxLoad+1), squadfanout.MaxLoad)
	if code != 1 || out != "" || !strings.Contains(stderr, want) {
		t.Fatalf("high-load fanout exit %d, stdout %q, stderr %q, want %q", code, out, stderr, want)
	}
	fanoutNoWork(t, c, repo)
}
