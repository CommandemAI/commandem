package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Every Codex card branch must write its own branch label (plus command hash
// and length) to the presented audit row. On main the row carried only
// cause "unknown" for all of them (2026-12-11 Pathem incident).
func TestCodexCardBranchesWriteDistinctAuditBranch(t *testing.T) {
	support := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	if err := os.WriteFile(filepath.Join(support, "policy.toml"), []byte("ask = [\"make release\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	eff := policy.EffectiveFor(work)
	full := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	guarded := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyGuarded, WorkingDir: work}
	sshKeys := filepath.Join(os.Getenv("HOME"), ".ssh", "authorized_keys")
	cases := []struct {
		name, want, cmd string
		opts            ChatOpts
		native, stale   bool
		child           string
		paths           []string
	}{
		{"child ask", codexBranchChildAsk, "ls", full, false, false, "a rule", nil},
		{"stale grant", codexBranchSavedGrantStale, "ls", full, false, true, "", nil},
		{"native expansion", codexBranchNativeExpansion, "ls", full, true, false, "", nil},
		{"policy ask", codexBranchPolicyAsk, "make release now", full, false, false, "", nil},
		{"narrower tier", codexBranchNotFull, "ls", guarded, false, false, "", nil},
		{"named stop", codexBranchNamedStop, "printf x > " + sshKeys, full, false, false, "", nil},
		{"fallback", codexBranchFallback, "ls", full, false, false, "", nil},
	}
	seen := map[string]bool{}
	for i, c := range cases {
		id := "codex-trace-" + strings.ReplaceAll(c.name, " ", "-")
		branch, note := codexCardBranch(eff, c.opts, "Bash", c.cmd, c.native, c.stale, c.child, c.paths)
		_ = note
		noteEngineCardTrace(id, codexCardTrace(branch, c.cmd, i%2 == 0, true, true))
		card := ChatEvent{Event: "confirm", Tool: "Bash", ConfirmID: id, approvalAuditInput: c.cmd}
		observeEngineApprovalCard(card, c.opts, "codex")
		seen[c.want] = true
	}
	raw, err := os.ReadFile(filepath.Join(support, "policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) == nil {
			if id, _ := row["id"].(string); id != "" {
				got[id] = row
			}
		}
	}
	for _, c := range cases {
		row := got["codex-trace-"+strings.ReplaceAll(c.name, " ", "-")]
		if row == nil {
			t.Fatalf("%s: no audit row", c.name)
		}
		if row["branch"] != c.want {
			t.Errorf("%s: audit branch = %v, want %q (cause=%v)", c.name, row["branch"], c.want, row["cause"])
		}
		if n, _ := row["cmd_len"].(float64); int(n) != len(c.cmd) {
			t.Errorf("%s: cmd_len = %v, want %d", c.name, row["cmd_len"], len(c.cmd))
		}
		if s, _ := row["cmd_sha"].(string); len(s) != 16 {
			t.Errorf("%s: cmd_sha = %q", c.name, s)
		}
		if d, _ := row["detail"].(string); !strings.Contains(d, "thread_match=") {
			t.Errorf("%s: detail = %q", c.name, d)
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("branch labels are not distinct")
	}
}
