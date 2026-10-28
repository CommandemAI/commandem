//go:build darwin || linux

package main

// Acceptance-only boundary controls. The hypothesis was refuted before any new
// production guard: roles.Parse rejects Grok while agentcli remains inactive.
// No vendor executable, native status or Terminal is invoked by these tests.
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
		if code != 2 || !strings.Contains(out, "grok") || !strings.Contains(out, "no unattended adapter") {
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

func TestGrokPreparationInvalidRoleFallsBackToKnownProvider(t *testing.T) {
	// Pure existing APIs prove the earlier gate that refuted a hypothesized
	// bindDispatchAccount -> enqueueMany exposure. No queue operation occurs.
	if _, err := roles.Parse("grok;account=Destination"); err == nil {
		t.Fatal("GROK_ROLE_REQUIRES_INACTIVE_AGENTCLI_LOOKUP")
	}
	known, err := roles.Parse("codex;account=Destination")
	if err != nil || known.Agent != "codex" || known.Account != "Destination" {
		t.Fatalf("KNOWN_PROVIDER_ROLE_HEALTHY_OPPOSITE: %v", err)
	}
	cfg := registry.ProjectConfig{Roles: map[string]string{"worker": "grok;account=Destination"}}
	binding, source := roles.Resolve(cfg, support.Preferences{}, roles.Worker)
	if binding.Agent != "claude" || binding.Account != "" || source != "default" {
		t.Fatalf("INVALID_GROK_ROLE_RETAINS_KNOWN_DEFAULT: agent=%q account=%q source=%q", binding.Agent, binding.Account, source)
	}
	prefs := support.Preferences{Roles: map[string]string{"worker": "codex;account=Known"}}
	binding, source = roles.Resolve(cfg, prefs, roles.Worker)
	if binding.Agent != "codex" || binding.Account != "Known" || source != "global" {
		t.Fatalf("INVALID_GROK_ROLE_RETAINS_KNOWN_CONFIGURED_FALLBACK: agent=%q account=%q source=%q", binding.Agent, binding.Account, source)
	}
}
