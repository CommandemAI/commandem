package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// The presented audit row names the branch, every matching reason, the request
// facts, and a salted hash and length of the full command (none for an edit).
func TestCodexCardAuditRowCarriesBranchReasonsAndFacts(t *testing.T) {
	support := traceSupport(t, "ask = [\"make release\"]\n")
	work := t.TempDir()
	eff := policy.EffectiveFor(work)
	full := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	cases := []struct {
		id, cmd, want, detail string
		native                bool
		f                     codexCardFacts
	}{
		{"t-ask-widen", "make release now", codexBranchPolicyAsk, "reasons=policy_ask,native_expansion autonomy=full full_auto=true full_lifted=true actions=1 widening=grant_root,network ", true,
			codexCardFacts{Autonomy: AutonomyFull, FullAuto: true, FullLifted: true, Actions: 1, GrantRoot: true, Net: true}},
		{"t-plain", "ls", codexBranchFallback, "reasons=guard_declined_other autonomy=full full_auto=true full_lifted=false actions=0 widening= ", false,
			codexCardFacts{Autonomy: AutonomyFull, FullAuto: true}},
		{"t-edit", "", codexBranchFallback, "", false, codexCardFacts{Autonomy: AutonomyFull, FullAuto: true}},
	}
	for _, c := range cases {
		reasons, _ := codexCardReasons(eff, full, "Bash", c.cmd, c.native, false, "", nil)
		noteEngineCardTrace(c.id, codexCardTrace(reasons, c.cmd, c.f))
		card := ChatEvent{Event: "confirm", Tool: "Bash", ConfirmID: c.id, approvalAuditInput: c.cmd}
		applyCodexCardCause(&card, reasons, "make release")
		observeEngineApprovalCard(card, full, "codex")
	}
	raw, err := os.ReadFile(filepath.Join(support, "policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) == nil {
			if id, _ := row["id"].(string); id != "" {
				rows[id] = row
			}
		}
	}
	for _, c := range cases {
		row := rows[c.id]
		if row == nil {
			t.Fatalf("%s: no audit row", c.id)
		}
		if row["branch"] != c.want {
			t.Errorf("%s: branch = %v, want %s", c.id, row["branch"], c.want)
		}
		d, _ := row["detail"].(string)
		if c.detail != "" && !strings.Contains(d, c.detail) {
			t.Errorf("%s: detail = %q, want it to contain %q", c.id, d, c.detail)
		}
		sha, hasSha := row["cmd_sha"].(string)
		if c.cmd == "" && hasSha {
			t.Errorf("%s: an edit card carries cmd_sha %q", c.id, sha)
		}
		if c.cmd != "" && len(sha) != 16 {
			t.Errorf("%s: cmd_sha = %q", c.id, sha)
		}
	}
	if rows["t-ask-widen"]["cause"] != CauseAskRule {
		t.Errorf("ask rule plus widening: cause = %v, want %s", rows["t-ask-widen"]["cause"], CauseAskRule)
	}
	if rows["t-plain"]["cause"] != CauseUnknown {
		t.Errorf("no ask rule: cause = %v, want %s", rows["t-plain"]["cause"], CauseUnknown)
	}
}
