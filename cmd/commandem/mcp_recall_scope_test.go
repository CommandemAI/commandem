package main

// TestMCPRecallSelfDescribesScope pins the D10 (2026-10-15) self-describing
// output requirement on the MCP `commandem_recall` tool: a result states
// which memory.Scope applied and why. The actual PRIVACY enforcement for a
// project restricted via --projects was already covered (and pinned) before
// this unit by TestMCPAllowlistRecallAndMemoryClampD10 in
// mcp_allowlist_test.go -- mcpClampRecallResults' doc comment records why a
// separate [memory] share=false filter at this layer would be dead code (a
// restricted allowlist already drops anything outside its own project set,
// and an unrestricted one has no "self" to exclude others relative to). The
// real, load-bearing share=false enforcement lives in cmd/commandem's
// excludeUnshared (internal/memory's SearchScoped), proven adversarially by
// recall_scope_test.go's TestCmdRecallHidesOptedOutProjectFromOtherCallers.

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
)

func TestMCPRecallSelfDescribesScope(t *testing.T) {
	home := mcpHermetic(t)
	registerMCPProject(t, home, "alpha", "alpha-marker")
	registerMCPProject(t, home, "beta", "beta-marker")
	if _, err := memory.Add(memory.Entry{Project: "alpha", Text: "alpha lesson about retries"}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Add(memory.Entry{Project: "beta", Text: "beta lesson about retries"}); err != nil {
		t.Fatal(err)
	}

	parseScope := func(text string) (scope, reason string) {
		var out struct {
			Scope       string `json:"scope"`
			ScopeReason string `json:"scope_reason"`
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("recall result did not parse: %v\n%s", err, text)
		}
		return out.Scope, out.ScopeReason
	}

	// Unrestricted: fleet, and says so.
	withMCPAllowlist(t, nil)
	text := mcpCallText(t, "commandem_recall", `{"query":"retries lesson","limit":10}`)
	scope, reason := parseScope(text)
	if scope != string(memory.ScopeFleet) {
		t.Errorf("unrestricted allowlist: scope = %q, want fleet", scope)
	}
	if reason == "" {
		t.Error("unrestricted allowlist: scope_reason should be non-empty (self-describing output)")
	}

	// Restricted to one project: project+general, and says so.
	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))
	text = mcpCallText(t, "commandem_recall", `{"query":"retries lesson","limit":10}`)
	scope, reason = parseScope(text)
	if scope != string(memory.ScopeProjectGeneral) {
		t.Errorf("alpha-restricted allowlist: scope = %q, want project+general", scope)
	}
	if reason == "" {
		t.Error("alpha-restricted allowlist: scope_reason should be non-empty (self-describing output)")
	}

	// The explicit fleet-wide escape hatch ("*") still reports fleet.
	withMCPAllowlist(t, mcpAllowlistFromFlags("", "*"))
	text = mcpCallText(t, "commandem_recall", `{"query":"retries lesson","limit":10}`)
	scope, _ = parseScope(text)
	if scope != string(memory.ScopeFleet) {
		t.Errorf("--projects '*' allowlist: scope = %q, want fleet", scope)
	}
}
