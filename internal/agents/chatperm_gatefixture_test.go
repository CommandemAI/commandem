package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// Gate fixture shared by the Full access and posture-file tests (Mission
// m-9f0d252a). newFullAccessFixture builds a real permGate, serves it, and
// lets a test replay one hook request through handle() without running
// anything.
type fullAccessFixture struct {
	g      *permGate
	events chan ChatEvent
	state  string
	root   string
}

func newFullAccessFixture(t *testing.T, tier AutonomyTier, fullOrdinary bool, projectToml string) *fullAccessFixture {
	t.Helper()
	return newFullAccessFixtureAt(t, t.TempDir(), tier, fullOrdinary, projectToml)
}

// newFullAccessFixtureAt is the same fixture over an existing support dir.
func newFullAccessFixtureAt(t *testing.T, state string, tier AutonomyTier, fullOrdinary bool, projectToml ...string) *fullAccessFixture {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	// The approval lifecycle journal writes asynchronously; drain it before the
	// support dir is removed so a late write cannot recreate files in it or
	// leak a write_failed row into the next test.
	t.Cleanup(interactionevents.FlushApprovalJournal)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	if len(projectToml) > 0 && projectToml[0] != "" {
		if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte(projectToml[0]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	events := make(chan ChatEvent, 16)
	g, err := newPermGate(func(e ChatEvent) { events <- e }, "fixture", false, sharedApprovalPosture{interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)
	g.workingDir, g.conversation = root, "fixture"
	g.provider = "claude"
	g.tier = tier
	g.fullOrdinaryAuto = fullOrdinary
	g.autoApproveDefault = tier.isBypassTier() || fullOrdinary
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go g.serve(ctx)
	return &fullAccessFixture{g: g, events: events, state: state, root: root}
}

// ask sends one fixture hook request (no command runs) and returns the decision.
func (f *fullAccessFixture) ask(t *testing.T, tool string, input map[string]string) permDecision {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input, "tool_use_id": "id-" + tool + "-" + input["command"]})
	if err != nil {
		t.Fatal(err)
	}
	c := dialHook(t, f.g, string(payload))
	defer c.Close()
	// A card means the call is waiting on a human; answer deny so the read ends.
	done := make(chan permDecision, 1)
	go func() { done <- readDecision(t, c) }()
	select {
	case d := <-done:
		return d
	case ev := <-f.events:
		if ev.Event == "confirm" {
			f.events <- ev // keep it visible to the caller
			f.g.decidePending(ev.ConfirmID, pendingAnswer{decision: "deny", reason: "test: card raised"})
			d := <-done
			d.Reason = "CARD:" + d.Reason
			return d
		}
		return <-done
	case <-time.After(3 * time.Second):
		t.Fatal("no decision and no card")
		return permDecision{}
	}
}

func (f *fullAccessFixture) cards() int {
	n := 0
	for {
		select {
		case e := <-f.events:
			if e.Event == "confirm" {
				n++
			}
		default:
			return n
		}
	}
}

func (f *fullAccessFixture) auditRows(t *testing.T) []map[string]any {
	t.Helper()
	fh, err := os.Open(filepath.Join(f.state, "policy_audit.jsonl"))
	if err != nil {
		return nil
	}
	defer fh.Close()
	var rows []map[string]any
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var row map[string]any
		if json.Unmarshal(sc.Bytes(), &row) == nil {
			rows = append(rows, row)
		}
	}
	return rows
}

func (f *fullAccessFixture) rowFor(t *testing.T, previewContains string) map[string]any {
	t.Helper()
	for _, r := range f.auditRows(t) {
		if p, _ := r["preview"].(string); strings.Contains(p, previewContains) && r["decision"] == "allow" {
			return r
		}
	}
	return nil
}
