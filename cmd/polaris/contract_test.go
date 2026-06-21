package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/health"
	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/rules"
	"github.com/example-org/private-repo/internal/stream"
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
	// Tests run with CWD = package dir (cmd/polaris); the fixture is at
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
