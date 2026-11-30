package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const (
	ownsAddrA = "codex@00000000-0000-4000-8000-00000000000a"
	ownsAddrB = "codex@00000000-0000-4000-8000-00000000000b"
	ownsAddrC = "codex@00000000-0000-4000-8000-00000000000c"
)

// ownsRow is a ledger row for a live tab (this test process stands in for the
// agent) or, when dead, one whose process identity no longer matches.
func ownsRow(addr, session, key string, live bool) map[string]any {
	pid := os.Getpid()
	lstart := agents.ProcLstart(pid)
	if !live {
		lstart = "a different start"
	}
	return map[string]any{"address": addr, "session_id": session, "preferenceKey": key, "project": "own",
		"agent": "codex", "state": "idle", "pid": pid, "lstart": lstart}
}

// ownsCaller sets the identity environment and clears everything else.
func ownsCaller(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"COMMANDEM_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "COMMANDEM_CHAT_ADDRESS",
		"COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_AGENT", "COMMANDEM_SQUADRON_MEMBER",
		"COMMANDEM_SQUADRON_PARENT_SESSION", "COMMANDEM_TAKE_OWNER_PID"} {
		t.Setenv(k, env[k])
	}
}

func ownsFixture(t *testing.T) (repo string) {
	t.Helper()
	wbpruneHome(t)
	return wbpruneRepo(t, "own")
}

func ownsLease(t *testing.T, slot string) *wblease.Lease {
	t.Helper()
	l := wblease.Default().Peek("own", slot)
	if l == nil {
		t.Fatalf("no lease for %s", slot)
	}
	return l
}

func owns(t *testing.T, repo, slot string) (int, string) {
	t.Helper()
	return execVerb(t, "workbench", "owns", "--dir", wbpruneWorktree(repo, "own", slot))
}

func TestOwnsCodexShapedCallerOwnSlotNotAnothers(t *testing.T) {
	repo := ownsFixture(t)
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", true), ownsRow(ownsAddrB, "sess-b", "tab-b", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	if code, out := execVerb(t, "workbench", "new", "codex-1", "own"); code != 0 {
		t.Fatalf("new: %d %s", code, out)
	}
	if l := ownsLease(t, "codex-1"); l.Owner.SessionID != "sess-a" || l.Owner.LaneKey != "tab-a" {
		t.Fatalf("lease owner = %+v", l.Owner)
	}
	if code, out := owns(t, repo, "codex-1"); code != 0 {
		t.Fatalf("own slot refused: %d %s", code, out)
	}
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrB})
	code, out := owns(t, repo, "codex-1")
	if code != 1 || !strings.Contains(out, "sess-a") || !strings.Contains(out, "tab-a") {
		t.Fatalf("different tab must be refused naming the holder: %d %s", code, out)
	}
	code, out = execVerbStdout(t, "workbench", "owns", "--json", "--dir", filepath.Join(wbpruneWorktree(repo, "own", "codex-1"), "sub", "dir"))
	var res struct {
		Owns struct {
			Owns bool   `json:"owns"`
			Slot string `json:"slot"`
		} `json:"owns"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 1 || res.Owns.Owns || res.Owns.Slot != "codex-1" {
		t.Fatalf("json: %d %v %s", code, err, out)
	}
}

func TestOwnsSameTabNewSessionAndAddressRefreshesLease(t *testing.T) {
	repo := ownsFixture(t)
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	execVerb(t, "workbench", "new", "codex-1", "own")
	first := ownsLease(t, "codex-1")

	// The tab restarted: new address, new session, same preference key.
	writeLaneLedger(t, ownsRow(ownsAddrC, "sess-a2", "tab-a", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrC, "COMMANDEM_CHAT_PREFERENCE_KEY": "tab-a"})
	if code, out := owns(t, repo, "codex-1"); code != 0 {
		t.Fatalf("same tab refused: %d %s", code, out)
	}
	if code, out := execVerb(t, "workbench", "claim", "codex-1", "own"); code != 0 {
		t.Fatalf("claim: %d %s", code, out)
	}
	got := ownsLease(t, "codex-1")
	if got.Owner.SessionID != "sess-a2" || got.Owner.LaneKey != "tab-a" || got.TakenAt != first.TakenAt {
		t.Fatalf("lease not refreshed in place: before %+v after %+v", first, got)
	}
}

func TestOwnsSubagentAndMember(t *testing.T) {
	repo := ownsFixture(t)
	ownsCaller(t, nil)
	leaseFor := func(slot string, o wblease.Owner) {
		t.Helper()
		l := wblease.Lease{SchemaVersion: wblease.SchemaVersion, Slot: slot, BaseProject: "own", Owner: o,
			TakenAt: "2026-11-30T00:00:00Z", UpdatedAt: "2026-11-30T00:00:00Z"}
		if err := wblease.Default().Write("own", l); err != nil {
			t.Fatal(err)
		}
	}
	for _, slot := range []string{"codex-1", "codex-2"} {
		if code, out := execVerb(t, "workbench", "new", slot, "own"); code != 0 {
			t.Fatalf("new: %d %s", code, out)
		}
	}
	leaseFor("codex-1", wblease.Owner{Agent: "codex", SessionID: "sess-parent"})
	ownsCaller(t, map[string]string{"COMMANDEM_SESSION_ID": "sess-child", "COMMANDEM_SQUADRON_PARENT_SESSION": "sess-parent"})
	if code, out := owns(t, repo, "codex-1"); code != 0 {
		t.Fatalf("subagent of the holder refused: %d %s", code, out)
	}
	leaseFor("codex-2", wblease.Owner{Agent: "codex", ParentSession: "sess-parent", MemberID: "m1"})
	ownsCaller(t, map[string]string{"COMMANDEM_SESSION_ID": "sess-parent", "COMMANDEM_SQUADRON_MEMBER": "m1"})
	if code, out := owns(t, repo, "codex-2"); code != 0 {
		t.Fatalf("member refused: %d %s", code, out)
	}
	ownsCaller(t, map[string]string{"COMMANDEM_SESSION_ID": "sess-parent", "COMMANDEM_SQUADRON_MEMBER": "m2"})
	if code, out := owns(t, repo, "codex-2"); code != 1 {
		t.Fatalf("different member must be refused: %d %s", code, out)
	}
}

func TestOwnsPassesWhenUnknownAndLogsAgentLanes(t *testing.T) {
	repo := ownsFixture(t)
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	execVerb(t, "workbench", "new", "codex-1", "own")

	// Not a pool slot, and a slot with no lease, pass without a log line.
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_AGENT": "codex", "COMMANDEM_TAKE_OWNER_PID": "1"})
	if code, out := execVerb(t, "workbench", "owns", "--dir", repo); code != 0 {
		t.Fatalf("non-slot: %d %s", code, out)
	}
	logPath := filepath.Join(support.Dir(), "workbench-guard.log")
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("a pass that needed no identity must not log")
	}
	// Legacy caller: no identity at all, no agent marker. Passes quietly.
	ownsCaller(t, map[string]string{"COMMANDEM_TAKE_OWNER_PID": "1"})
	if code, out := owns(t, repo, "codex-1"); code != 0 {
		t.Fatalf("legacy: %d %s", code, out)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("a legacy caller must not log")
	}
	// Agent lane whose identity cannot be resolved: passes, one log line.
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_AGENT": "codex", "COMMANDEM_TAKE_OWNER_PID": "1"})
	if code, out := owns(t, repo, "codex-1"); code != 0 {
		t.Fatalf("unresolved agent lane: %d %s", code, out)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || len(strings.Split(strings.TrimSpace(string(data)), "\n")) != 1 {
		t.Fatalf("want exactly one guard-log line, got %q (%v)", data, err)
	}
}

func TestOwnsClosedTabReusingAddressDoesNotInherit(t *testing.T) {
	repo := ownsFixture(t)
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	execVerb(t, "workbench", "new", "codex-1", "own")

	// Tab A closed; a new tab took its number/address with its own key.
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-c", "tab-c", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA, "COMMANDEM_CHAT_PREFERENCE_KEY": "tab-c"})
	if code, out := owns(t, repo, "codex-1"); code != 1 {
		t.Fatalf("a new tab inherited the closed tab's slot: %d %s", code, out)
	}
	// Address alone with a dead process never resolves to the old tab.
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", false))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	if id := laneid.Caller(); id.Resolved() {
		t.Fatalf("dead row resolved: %+v", id)
	}
}

func TestOneIdentityAcrossTakeLeaseWindowAndJoin(t *testing.T) {
	ownsFixture(t)
	writeLaneLedger(t, ownsRow(ownsAddrA, "sess-a", "tab-a", true))
	ownsCaller(t, map[string]string{"COMMANDEM_CHAT_ADDRESS": ownsAddrA})
	id := laneid.Caller()
	if id.SessionID != "sess-a" || id.LaneKey != "tab-a" {
		t.Fatalf("caller = %+v", id)
	}
	if got := takeSessionID(); got != id.SessionID {
		t.Errorf("take session = %q", got)
	}
	if got := writeWindowCallerSession(); got != id.SessionID {
		t.Errorf("window session = %q", got)
	}
	if got := squadronCallerSession(ownsAddrA); got != id.SessionID {
		t.Errorf("squadron join session = %q", got)
	}
	owner := observeTakeLeaseOwner(wblease.Owner{Agent: "codex"}, 0, "", false)
	if owner.SessionID != id.SessionID || owner.LaneKey != id.LaneKey {
		t.Errorf("take owner = %+v", owner)
	}
	if !ownsSquadronLease(owner, id, "") {
		t.Error("squadron lease does not recognize the take's own owner")
	}
	_ = workbench.DirName
}
