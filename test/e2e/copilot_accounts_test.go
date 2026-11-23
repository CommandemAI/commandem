package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopilotSessionViewUsesSelectedAccount(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	project, account := "CopilotFixture", "work"
	root := le.c.gitRepo(project)
	if _, stderr, code := le.run(t, nil, "add", root); code != 0 {
		t.Fatalf("register fixture project: exit %d, %s", code, stderr)
	}
	le.addAccount(t, "acp:copilot", account)
	const id = "0b1c2d3e-aaaa-bbbb-cccc-000000000005"
	ambient := filepath.Join(le.c.home, "ambient-copilot")
	named := filepath.Join(le.sup, "agent-accounts", "copilot", account)
	seed := func(home, marker string) string {
		dir := filepath.Join(home, "session-state", id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "events.jsonl")
		writeF(t, path, "{\"timestamp\":\"2026-11-17T12:00:00.000Z\",\"type\":\"session.start\",\"data\":{\"version\":1}}\n"+
			fmt.Sprintf("{\"timestamp\":\"2026-11-17T12:05:00.000Z\",\"type\":\"user.message\",\"data\":{\"content\":%q}}\n", marker))
		return path
	}
	seed(ambient, "ambient fixture marker")
	namedTranscript := seed(named, "named fixture marker")
	args := []string{"sessions", project, "--view", "--session", id, "--agent", "acp:copilot", "--account", account, "--json"}
	out, errout, code := le.run(t, []string{"COPILOT_HOME=" + ambient}, args...)
	if code != 0 || !strings.Contains(out, "named fixture marker") || strings.Contains(out, "ambient fixture marker") {
		t.Fatalf("named history did not stay in its selected root: exit %d, out=%q, err=%q", code, out, errout)
	}
	if err := os.Remove(namedTranscript); err != nil {
		t.Fatal(err)
	}
	out, _, code = le.run(t, []string{"COPILOT_HOME=" + ambient}, args...)
	if code == 0 || strings.Contains(out, "ambient fixture marker") {
		t.Fatal("missing named history must never use ambient history")
	}
}

func TestDoctorLiveCopilotDryRunPlansOnlySupportedModes(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	fake := filepath.Join(le.fakes, "copilot")
	if err := os.MkdirAll(le.sup, 0700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(le.sup, "acp_agents.toml"), fmt.Sprintf("[[agents]]\nname = \"copilot\"\ncommand = %q\nargs = [\"--acp\"]\nsandbox = \"none\"\n", fake))
	_, errout, code := le.run(t, nil, "doctor", "--live", "copilot", "--modes", "--dry-run", "--json")
	if code != 2 || !strings.Contains(errout, "COMMANDEM_COPILOT_BIN override") {
		t.Fatalf("Copilot must use the real-executable tripwire: exit %d, %s", code, errout)
	}
	out, errout, code := le.run(t, []string{"COMMANDEM_COPILOT_BIN=" + fake}, "doctor", "--live", "copilot", "--modes", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry run failed: exit %d, %s", code, errout)
	}
	rep := decodeLive(t, out)
	plan := rep.mode(t, "copilot", "default", "plan")
	if rep.Summary.Planned != 3 || plan.Result != "not_run" || !strings.Contains(plan.Reason, "Copilot Plan is unavailable") || len(plan.Argv) != 0 {
		t.Fatalf("dry run must list three supported modes and disclose Plan's refusal: %+v", rep)
	}
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions"} {
		row := rep.mode(t, "copilot", "default", mode)
		if row.Result != "planned" || len(row.Argv) == 0 {
			t.Fatalf("missing Copilot %s launch evidence: %+v", mode, row)
		}
	}
	if len(le.fakeLog(t)) != 0 {
		t.Fatal("Copilot dry run started a provider")
	}
}
