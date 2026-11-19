package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// TestProjectToWebJSONCarriesAttentionRanking pins the mobile attention-first
// home's Go-side contract: /api/status's per-project payload reuses the SAME
// rules.Urgency/rules.AttentionReason the CLI stream's projectWithBucket
// already carries (status.go), so the phone can rank "Needs you" rows
// most-urgent-first and show WHY without re-deriving the attention heuristic
// ("shell owns no business logic"). Populated only for the attention bucket,
// matching projectWithBucket's existing Urgency/Suggest convention.
func TestProjectToWebJSONCarriesAttentionRanking(t *testing.T) {
	p := project.Project{Name: "commandem", PendingApprovals: 2}

	attn := projectToWebJSON(p, "attention")
	if attn.Urgency <= 0 {
		t.Errorf("attention bucket: Urgency = %d, want > 0", attn.Urgency)
	}
	if attn.AttentionReason != "approvals" {
		t.Errorf("attention bucket: AttentionReason = %q, want %q", attn.AttentionReason, "approvals")
	}
	if attn.PendingApprovals != 2 {
		t.Errorf("attention bucket: PendingApprovals = %d, want 2", attn.PendingApprovals)
	}

	// Gated off outside the attention bucket -- a project merely PASSED as
	// "idle"/"active" never carries a stale urgency/reason/approval count,
	// matching the pre-existing Urgency/Suggest gating in projectWithBucket.
	idle := projectToWebJSON(p, "idle")
	if idle.Urgency != 0 || idle.AttentionReason != "" || idle.PendingApprovals != 0 {
		t.Errorf("idle bucket: got urgency=%d reason=%q approvals=%d, want all zero/empty",
			idle.Urgency, idle.AttentionReason, idle.PendingApprovals)
	}

	// Additive/omitempty: the attention-bucket JSON carries the new keys,
	// the idle-bucket JSON omits them entirely (never a zero/null litter).
	attnJSON, err := json.Marshal(attn)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"urgency"`, `"attention_reason"`, `"pending_approvals"`} {
		if !strings.Contains(string(attnJSON), key) {
			t.Errorf("attention JSON missing %s: %s", key, attnJSON)
		}
	}
	idleJSON, err := json.Marshal(idle)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"urgency"`, `"attention_reason"`, `"pending_approvals"`} {
		if strings.Contains(string(idleJSON), key) {
			t.Errorf("idle JSON should omit %s: %s", key, idleJSON)
		}
	}
}

// TestProjectToWebJSONCarriesWorkbenchOf pins the mobile workbench-clutter
// fix's wire contract: project.Project.WorkbenchOf (stamped by snapshot.
// mergeWorkbenchState) must reach the phone via webProjectJSON's
// workbench_of key -- additive/omitempty, so an ordinary project's JSON
// carries no new key at all.
func TestProjectToWebJSONCarriesWorkbenchOf(t *testing.T) {
	lane := project.Project{Name: "repo-codex", WorkbenchOf: "repo"}
	wj := projectToWebJSON(lane, "idle")
	if wj.WorkbenchOf != "repo" {
		t.Fatalf("WorkbenchOf = %q, want %q", wj.WorkbenchOf, "repo")
	}
	raw, err := json.Marshal(wj)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"workbench_of":"repo"`) {
		t.Fatalf("JSON missing workbench_of: %s", raw)
	}

	ordinary := project.Project{Name: "repo"}
	wj2 := projectToWebJSON(ordinary, "idle")
	raw2, err := json.Marshal(wj2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw2), "workbench_of") {
		t.Fatalf("ordinary project JSON should omit workbench_of entirely: %s", raw2)
	}
}

// TestWebStatusResponseOmitsFleetAttentionWhenEmpty pins the additive,
// back-compat-safe shape of the new top-level fleet_attention key (mirroring
// `status --json`'s existing one): absent, not null or [], when there is
// nothing fleet-wide that needs you -- the common case with no Outpost nodes
// registered, so an older mobile client ignoring unknown keys sees no change.
func TestWebStatusResponseOmitsFleetAttentionWhenEmpty(t *testing.T) {
	resp := webStatusResponse{
		Attention: []webProjectJSON{}, Active: []webProjectJSON{}, Idle: []webProjectJSON{},
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fleet_attention") {
		t.Errorf("empty FleetAttention should be omitted from the wire: %s", raw)
	}

	resp.FleetAttention = []fleetAttnItem{{Run: "node:1", Node: "node", Project: "commandem", Phase: "failed", Reason: "failed"}}
	raw, err = json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"fleet_attention"`) {
		t.Errorf("non-empty FleetAttention should be present on the wire: %s", raw)
	}
}
