//go:build darwin || linux

package main

// Acceptance-only boundary controls. UPDATED for Mission m-0dbd288f
// (2026-10-29): agentcli/LookupTurnAgent/roles.Parse are now ACTIVE for
// "grok" (chat/open dispatch; see internal/agents/grokacp.go). The real
// guardrail these tests pin is that unattended/queued dispatch
// (enqueue/retry/resolveAutopilotAgent) still refuses it unconditionally,
// not that the name is unknown to config. No vendor executable, native
// status or Terminal is invoked by these tests.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestGrokPreparationExplicitEnqueueRefusesBeforeQueue(t *testing.T) {
	supportDir := cmdGrokPrepR1New(t)
	selected := filepath.Join(supportDir, "selected-grok")
	if err := os.MkdirAll(selected, 0700); err != nil {
		t.Fatal(err)
	}
	registryPath := filepath.Join(supportDir, "agent-accounts", "grok", "accounts.json")
	if err := os.MkdirAll(filepath.Dir(registryPath), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"profiles": []agentaccount.Profile{{Name: "Destination", Home: selected, Managed: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registryPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	before := len(store.ListRuns())
	// Positive observer: an actual known-provider store mutation changes the
	// same reloaded count checked below. This is not a CLI staging claim.
	if err := store.PutRun(&agents.AgentRun{RunID: "owned-known-provider-observer", Agent: "claude", Project: "Synthetic", Task: "Owned observer", Phase: agents.Queued, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := agents.LoadStore()
	if err != nil || len(reloaded.ListRuns()) != before+1 {
		t.Fatalf("INVALID queue observer cannot detect a known-provider write: %v", err)
	}
	before++
	for _, args := range [][]string{
		{"enqueue", "synthetic-project", "Owned fixture task", "--agent", "grok", "--account", "Destination"},
		{"enqueue", "Owned fixture task", "--tag", "synthetic-tag", "--agent", "grok", "--account", "Destination"},
		{"enqueue", "Owned fixture task", "--group", "synthetic-group", "--agent", "grok", "--account", "Destination"},
	} {
		code, out := execVerb(t, args...)
		// Mission m-0dbd288f activated agentcli/LookupTurnAgent for "grok"
		// (chat/open dispatch only), so resolveAutopilotAgent's refusal
		// message changed from the generic "no unattended adapter" (an
		// unknown-agent message, no longer true now that grok IS known) to
		// Grok's own explicit, named exclusion -- still a refusal, still
		// exit 2, still zero new runs.
		if code != 2 || !strings.Contains(out, "grok") || !strings.Contains(out, "unattended/autopilot binding") {
			t.Fatalf("GROK_EXPLICIT_ENQUEUE_REFUSES_AT_ADAPTER_GATE: code=%d out=%q", code, out)
		}
		reloaded, err := agents.LoadStore()
		if err != nil || len(reloaded.ListRuns()) != before {
			t.Fatalf("GROK_EXPLICIT_ENQUEUE_ZERO_NEW_RUNS: %v", err)
		}
		if got := reloaded.GetRun("owned-known-provider-observer"); got == nil || got.Agent != "claude" || got.Phase != agents.Queued {
			t.Fatal("GROK_EXPLICIT_ENQUEUE_PRESERVES_KNOWN_PROVIDER_OBSERVER")
		}
	}
}

// TestGrokPreparationRoleDeclarationActiveDispatchStillRefuses. Renamed and
// flipped (Mission m-0dbd288f, 2026-10-29): roles.Parse validates an agent
// name against agentcli.Lookup (internal/roles/roles.go), which now knows
// "grok" (the activation this Mission makes), so a role CAN declare it --
// the same declarative-acceptance-now/dispatch-gated-later split
// `commandem acp add`/`roles set` already use for codex/gemini/goose
// (config accepts a known agent name; whether a run actually executes
// unattended is decided downstream). The safety property that actually
// matters is NOT "roles.Parse rejects grok" (that was never where the
// guardrail belonged) but "resolveAutopilotAgent still refuses it at
// dispatch" -- proven directly here, the same seam role_runtime.go's
// resolveRunRole hands off to.
func TestGrokPreparationRoleDeclarationActiveDispatchStillRefuses(t *testing.T) {
	binding, err := roles.Parse("grok;account=Destination")
	if err != nil || binding.Agent != "grok" || binding.Account != "Destination" {
		t.Fatalf("GROK_ROLE_DECLARATION_NOW_ACCEPTED: binding=%+v err=%v", binding, err)
	}
	known, err := roles.Parse("codex;account=Destination")
	if err != nil || known.Agent != "codex" || known.Account != "Destination" {
		t.Fatalf("KNOWN_PROVIDER_ROLE_HEALTHY_OPPOSITE: %v", err)
	}
	cfg := registry.ProjectConfig{Roles: map[string]string{"worker": "grok;account=Destination"}}
	resolved, source := roles.Resolve(cfg, support.Preferences{}, roles.Worker)
	if resolved.Agent != "grok" || resolved.Account != "Destination" || source != "manifest" {
		t.Fatalf("GROK_ROLE_RESOLUTION_NOW_HONORS_MANIFEST: agent=%q account=%q source=%q", resolved.Agent, resolved.Account, source)
	}
	// The actual safety net: resolveAutopilotAgent (what role_runtime.go's
	// resolveRunRole hands this resolved binding to before any dispatch)
	// still refuses "grok" unconditionally.
	if _, err := resolveAutopilotAgent(resolved.Agent); err == nil {
		t.Fatal("GROK_ROLE_RESOLVED_AGENT_MUST_STILL_REFUSE_AT_DISPATCH")
	}
	prefs := support.Preferences{Roles: map[string]string{"worker": "codex;account=Known"}}
	binding, source = roles.Resolve(cfg, prefs, roles.Worker)
	if binding.Agent != "grok" || binding.Account != "Destination" || source != "manifest" {
		t.Fatalf("MANIFEST_ROLE_OUTRANKS_GLOBAL_OPPOSITE: agent=%q account=%q source=%q", binding.Agent, binding.Account, source)
	}
	cfgNoOverride := registry.ProjectConfig{}
	binding, source = roles.Resolve(cfgNoOverride, prefs, roles.Worker)
	if binding.Agent != "codex" || binding.Account != "Known" || source != "global" {
		t.Fatalf("INVALID_KNOWN_PROVIDER_GLOBAL_FALLBACK: agent=%q account=%q source=%q", binding.Agent, binding.Account, source)
	}
}
