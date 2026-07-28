package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/stream"
)

// contract/vocab.json is the single source of truth for the enum-like
// wire strings that cross the Go<->Swift (and Go<->MCP) build boundary.
// This test asserts the GO consts exactly match it; a matching Swift
// test (WireVocabTests) asserts the menubar's WireVocab does too. A
// rename on either side fails its test, which is the whole point: these
// strings are compared as literals across independently-built binaries,
// so silent drift mis-buckets projects, hides Approve buttons, etc.
type wireVocab struct {
	Buckets         []string `json:"buckets"`
	AgentPhases     []string `json:"agent_phases"`
	CheckStatuses   []string `json:"check_statuses"`
	MonitorStatuses []string `json:"monitor_statuses"`
	StreamEvents    []string `json:"stream_events"`
}

func loadVocab(t *testing.T) wireVocab {
	t.Helper()
	// Tests run with CWD = package dir (cmd/commandem); the fixture is at
	// the repo root.
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatalf("read contract/vocab.json: %v", err)
	}
	var v wireVocab
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("parse contract/vocab.json: %v", err)
	}
	return v
}

func assertSetEqual(t *testing.T, name string, got, want []string) {
	t.Helper()
	g := append([]string(nil), got...)
	w := append([]string(nil), want...)
	sort.Strings(g)
	sort.Strings(w)
	if len(g) != len(w) {
		t.Errorf("%s: %d Go consts vs %d fixture values\n  go:    %v\n  fixture: %v",
			name, len(g), len(w), g, w)
		return
	}
	for i := range g {
		if g[i] != w[i] {
			t.Errorf("%s: drift between Go consts and contract/vocab.json\n  go:      %v\n  fixture: %v",
				name, g, w)
			return
		}
	}
}

func TestGoVocabMatchesContract(t *testing.T) {
	v := loadVocab(t)

	assertSetEqual(t, "buckets",
		[]string{rules.BucketAttention, rules.BucketActive, rules.BucketQuiet},
		v.Buckets)

	assertSetEqual(t, "agent_phases", []string{
		string(agents.Queued), string(agents.Planning), string(agents.Planned),
		string(agents.AwaitingApproval), string(agents.Executing), string(agents.Executed),
		string(agents.Running), string(agents.Done), string(agents.Failed), string(agents.Killed),
	}, v.AgentPhases)

	assertSetEqual(t, "check_statuses",
		[]string{string(health.StatusPass), string(health.StatusFail), string(health.StatusSkip)},
		v.CheckStatuses)

	assertSetEqual(t, "monitor_statuses",
		[]string{string(monitor.StatusUp), string(monitor.StatusDown), string(monitor.StatusUnknown)},
		v.MonitorStatuses)

	assertSetEqual(t, "stream_events", []string{
		stream.EventHello, stream.EventSnapshot, stream.EventAttentionEnter,
		stream.EventAttentionLeave, stream.EventApprovals, stream.EventError,
	}, v.StreamEvents)
}

// Audit H7: three enum-like sets crossed the Go/Swift boundary with NO
// lockstep guard -- chat modes, autonomy tiers, and the floor/policy
// vocabularies (PolicySettingsPane.swift hand-mirrors all 27 DefaultFloor
// entries with a "keep in sync" comment, which is precisely the drift class
// that already bit once with "auto"). Pin the Go side here; the Swift side
// asserts the same fixture in WireVocabTests.
func TestVocabCoversModesTiersAndFloorModes(t *testing.T) {
	var v struct {
		ChatModes     []string `json:"chat_modes"`
		AutonomyTiers []string `json:"autonomy_tiers"`
		FloorModes    []string `json:"floor_modes"`
		PolicyTiers   []string `json:"policy_tiers"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	// Chat modes must equal agents.ModeNames exactly (order-insensitive).
	want := map[string]bool{}
	for _, m := range agents.ModeNames {
		want[m] = true
	}
	if len(v.ChatModes) != len(want) {
		t.Errorf("vocab chat_modes (%d) != agents.ModeNames (%d)", len(v.ChatModes), len(want))
	}
	for _, m := range v.ChatModes {
		if !want[m] {
			t.Errorf("vocab chat_modes has %q, not in agents.ModeNames", m)
		}
	}
	if len(v.AutonomyTiers) != 4 || len(v.FloorModes) != 2 || len(v.PolicyTiers) != 4 {
		t.Errorf("vocab sets wrong size: tiers=%v floors=%v policy=%v",
			v.AutonomyTiers, v.FloorModes, v.PolicyTiers)
	}
}
