package setupstate

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func testSetupProfile(agent, name string) AgentProfile {
	return AgentProfile{Agent: agent, Profile: agentaccount.Profile{Name: name, Home: "/fixture/" + name}}
}
func TestSetupInventoryScopedEvidenceAndSecretFree(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	yes := true
	report, err := Inventory(context.Background(), InventoryRequest{Only: "agent.codex.work", Now: now}, InventoryDependencies{
		Profiles: []AgentProfile{testSetupProfile("codex", "work"), testSetupProfile("codex", "personal")},
		Probe: func(_ context.Context, p AgentProfile) ProbeResult {
			if p.Profile.Name != "work" {
				t.Error("unselected probe executed")
			}
			return ProbeResult{LoggedIn: &yes, BillingKind: "api_credits", Reason: "sk-ant-PRIVATE private@example.invalid"}
		},
		Receipts: []UseEvidence{{Agent: "codex", Account: "personal", AccountSource: "flag", At: now, AuthFailed: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 1 || report.Items[0].State != "ok" || report.Items[0].Evidence.LastRealUseState != "unknown" {
		t.Fatalf("projection=%+v", report.Items)
	}
	data, _ := json.Marshal(report)
	for _, canary := range []string{"sk-ant-PRIVATE", "private@example.invalid", "/fixture"} {
		if strings.Contains(string(data), canary) {
			t.Fatal("private canary escaped")
		}
	}
	if report.SchemaVersion != 1 || report.InventoryScope != "agents" || len(report.OmittedKinds) != 6 || report.NeedsAttention() {
		t.Fatal("scope/check mismatch")
	}
}
func TestSetupInventoryLastRealUseOverridesStatus(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	yes := true
	report, err := Inventory(context.Background(), InventoryRequest{Now: now}, InventoryDependencies{
		Profiles: []AgentProfile{testSetupProfile("claude", "work")}, Probe: func(context.Context, AgentProfile) ProbeResult { return ProbeResult{LoggedIn: &yes} },
		Receipts: []UseEvidence{{Agent: "claude", Account: "work", AccountSource: "flag", At: now, AuthFailed: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Items[0].State != "needs_attention" || report.Items[0].Reason != "last_real_use_auth_failed" || !report.NeedsAttention() {
		t.Fatal("last real auth failure ignored")
	}
}
func TestSetupInventoryFanoutAndSelectors(t *testing.T) {
	var active, max atomic.Int32
	profiles := []AgentProfile{testSetupProfile("claude", "default"), testSetupProfile("codex", "default"), testSetupProfile("gemini", "default")}
	probe := func(context.Context, AgentProfile) ProbeResult {
		n := active.Add(1)
		for old := max.Load(); n > old; old = max.Load() {
			if max.CompareAndSwap(old, n) {
				break
			}
		}
		defer active.Add(-1)
		return ProbeResult{Reason: "probe_timeout"}
	}
	report, err := Inventory(context.Background(), InventoryRequest{Now: time.Now(), Only: "agents"}, InventoryDependencies{Profiles: profiles, Probe: probe})
	if err != nil {
		t.Fatal(err)
	}
	if max.Load() > 2 || len(report.Items) != 3 || !report.NeedsAttention() {
		t.Fatal("fanout/unknown check violated")
	}
	for _, selector := range []string{"permission", "infra.aws", "agent.unknown.work", "codex,", "all"} {
		if _, err := AgentSelector(selector); err == nil {
			t.Errorf("unsupported selector %q admitted", selector)
		}
	}
	for _, selector := range []string{"", "agents", "agent", "claude,codex", "agent.codex.work"} {
		if _, err := AgentSelector(selector); err != nil {
			t.Errorf("selector %q: %v", selector, err)
		}
	}
}

func TestSetupInheritedDefaultNeverJoinsUnboundHome(t *testing.T) {
	now := time.Now().UTC()
	yes := true
	p := testSetupProfile("codex", "default")
	p.InheritedDefault = true
	report, err := Inventory(context.Background(), InventoryRequest{Now: now}, InventoryDependencies{Profiles: []AgentProfile{p}, Probe: func(context.Context, AgentProfile) ProbeResult { return ProbeResult{LoggedIn: &yes} }, Receipts: []UseEvidence{{Agent: "codex", Account: "default", AccountSource: "flag", At: now, AuthFailed: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Items[0].State != "ok" || report.Items[0].Evidence.LastRealUseState != "unknown" {
		t.Fatal("historical default receipt rebound to inherited home")
	}
}
