package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

type squadronWorkbenchFixture struct {
	takeLeaseFixture
	id, wt string
	path   string
	lease  wblease.Lease
	pid    int
	birth  string
}

func newSquadronWorkbenchFixture(t *testing.T) squadronWorkbenchFixture {
	t.Helper()
	return newSquadronWorkbenchFixtureObserved(t, true)
}

// newSquadronWorkbenchFixtureUnobserved builds the same lease fixture when
// this process cannot read its own start time. READY owner matching uses the
// parent session, so those cases do not need ps. Pid-matching cases still skip.
func newSquadronWorkbenchFixtureUnobserved(t *testing.T) squadronWorkbenchFixture {
	t.Helper()
	return newSquadronWorkbenchFixtureObserved(t, false)
}

func newSquadronWorkbenchFixtureObserved(t *testing.T, requireIdentity bool) squadronWorkbenchFixture {
	t.Helper()
	f, wt := newWorkbenchListFixture(t)
	// The child CLI already receives f.state, but this test process writes
	// lease fixtures through store.WriteAtomic too. Its state-sync lookup
	// must see the same private root even when invoked with raw go test.
	t.Setenv("COMMANDEM_SUPPORT_DIR", f.state)
	pid := os.Getpid()
	birth := workbench.ProcessStart(pid)
	if birth == "" && requireIdentity {
		t.Skip("cannot observe test process identity")
	}
	out, stderr, code := f.run(t, "", nil, "squadron", "new", "lease-fixture", "--title", "Workspace lease qualification")
	if code != 0 {
		t.Fatalf("new squadron = %d: %s%s", code, out, stderr)
	}
	id := strings.TrimSpace(out)
	if out, stderr, code := f.run(t, "", nil, "squadron", "join", "--squadron", id, "--as", "builder", "--dir", wt, "--task", "Board task"); code != 0 {
		t.Fatalf("squadron join = %d: %s%s", code, out, stderr)
	}
	at := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339Nano)
	lease := wblease.Lease{
		SchemaVersion: wblease.SchemaVersion, Slot: "codex-1", BaseProject: "lease-fixture", Squadron: id,
		Owner: wblease.Owner{Agent: "codex", ParentSession: "parent-fixture", MemberID: "builder"},
		Task:  "Initial lease task", Blocked: "Original review hold", TakenAt: at, UpdatedAt: at,
	}
	s := squadronWorkbenchFixture{
		takeLeaseFixture: f, id: id, wt: wt, path: filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json"),
		lease: lease, pid: pid, birth: birth,
	}
	s.writeLease(t, lease)
	if birth != "" {
		f.ledger(t, map[string]any{"session_id": "parent-fixture", "pid": pid, "lstart": birth, "state": "busy"})
	}
	return s
}

func (f squadronWorkbenchFixture) writeLease(t *testing.T, lease wblease.Lease) {
	t.Helper()
	if err := wblease.New(filepath.Join(f.state, "workbenches")).Write("lease-fixture", lease); err != nil {
		t.Fatal(err)
	}
}

func (f squadronWorkbenchFixture) readLease(t *testing.T) (string, wblease.Lease) {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	var lease wblease.Lease
	if err := json.Unmarshal(data, &lease); err != nil {
		t.Fatal(err)
	}
	return string(data), lease
}

func (f squadronWorkbenchFixture) beat(t *testing.T, env []string, args ...string) (string, string, int) {
	t.Helper()
	return f.run(t, f.wt, env, append([]string{"squadron", "beat", "--squadron", f.id, "--as", "builder"}, args...)...)
}

func (f squadronWorkbenchFixture) view(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	out, stderr, code := f.run(t, "", nil, "squadron", "show", f.id, "--json")
	if code != 0 {
		t.Fatalf("squadron show = %d: %s%s", code, out, stderr)
	}
	var doc struct {
		Squadron struct {
			Members []map[string]json.RawMessage `json:"members"`
		} `json:"squadron"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	for _, member := range doc.Squadron.Members {
		if string(member["id"]) == `"builder"` {
			return member
		}
	}
	t.Fatal("squadron member builder missing")
	return nil
}

func TestSquadronWorkbenchLeaseMatchesListingBeforeAndAfterLand(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	writeF(t, filepath.Join(f.wt, "unlanded-proof.txt"), "ahead only")
	gitIn(t, f.wt, "add", "unlanded-proof.txt")
	gitIn(t, f.wt, "commit", "-m", "unlanded fixture head")
	if out, stderr, code := f.run(t, "", nil, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--done"); code != 0 {
		t.Fatalf("report done = %d: %s%s", code, out, stderr)
	}
	assertBoth := func(t *testing.T, wantState string, ahead int) {
		t.Helper()
		member := f.view(t)
		var workspace map[string]json.RawMessage
		if err := json.Unmarshal(member["workspace"], &workspace); err != nil {
			t.Fatal(err)
		}
		if string(member["reported_status"]) != `"done"` || string(member["status"]) != `"done"` ||
			string(member["task"]) != `"Board task"` || string(workspace["ahead"]) != strconv.Itoa(ahead) ||
			string(workspace["behind"]) != "0" || string(workspace["dirty_count"]) != "0" ||
			string(workspace["branch"]) != `"agent/codex-1"` || len(workspace["last_commit"]) == 0 {
			t.Fatalf("prior JSON fields changed: %v %v", member, workspace)
		}
		list := f.listRow(t)
		if string(list["ahead"]) != strconv.Itoa(ahead) || string(list["state"]) != strconv.Quote(wantState) ||
			string(workspace["state"]) != string(list["state"]) {
			t.Errorf("workspace state %s differs from listing state %s; want %q with ahead=%d", workspace["state"], list["state"], wantState, ahead)
		}
		out, stderr, code := f.run(t, "", nil, "squadron", "show", f.id)
		if code != 0 || !strings.Contains(out, "workbench state: "+wantState) {
			t.Errorf("show text = %d, wanted workbench state %q:\n%s%s", code, wantState, out, stderr)
		}
	}
	t.Run("reported done with ahead work is not landed", func(t *testing.T) { assertBoth(t, "blocked", 1) })
	t.Run("successful local land clears block and both views land", func(t *testing.T) {
		if out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture"); code != 0 {
			t.Fatalf("land = %d: %s%s", code, out, stderr)
		}
		assertBoth(t, "landed", 0)
		raw, lease := f.readLease(t)
		if lease.Blocked != "" || lease.Owner != f.lease.Owner || lease.TakenAt != f.lease.TakenAt ||
			lease.UpdatedAt == f.lease.UpdatedAt || strings.Contains(raw, `"state"`) {
			t.Fatalf("landed lease should only clear block and update timestamp: %s", raw)
		}
	})
	t.Run("detached primary leaves both lease views unknown", func(t *testing.T) {
		gitIn(t, f.repo, "checkout", "--detach")
		assertBoth(t, "unknown", 0)
	})
}

func TestSquadronWorkbenchLeaseBeatMatchesOwnerAndDedups(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	if out, stderr, code := f.run(t, "", nil, "squadron", "--help"); code != 0 ||
		!strings.Contains(out, "With beat, update the matching workbench lease's Mission.") {
		t.Errorf("squadron help omitted beat's mission use (%d): %s%s", code, out, stderr)
	}
	f.lease.Owner.PID, f.lease.Owner.PIDStart = f.pid, "earlier parent worker"
	f.writeLease(t, f.lease)
	caller := []string{"COMMANDEM_SESSION_ID=parent-fixture", "COMMANDEM_SQUADRON_MEMBER=builder",
		"COMMANDEM_TAKE_OWNER_PID=" + strconv.Itoa(f.pid)}
	update := []string{"--task", "Qualify metadata patch", "--mission", "m-11111111", "--blocked", "Waiting for review"}
	doBeat := func(t *testing.T, env []string, args ...string) {
		t.Helper()
		if out, stderr, code := f.beat(t, env, args...); code != 0 {
			t.Fatalf("beat = %d: %s%s", code, out, stderr)
		}
	}
	doBeat(t, caller, update...)
	raw, lease := f.readLease(t)
	if lease.Task != "Qualify metadata patch" || lease.Mission != "m-11111111" || lease.Blocked != "Waiting for review" ||
		lease.Owner != f.lease.Owner || lease.TakenAt != f.lease.TakenAt || lease.UpdatedAt == f.lease.UpdatedAt {
		t.Errorf("matching beat did not update only reported metadata: %s", raw)
	}
	assertUntouched := func(t *testing.T) {
		t.Helper()
		after, _ := f.readLease(t)
		if after != raw {
			t.Fatalf("lease changed despite no valid new metadata:\nbefore %s\nafter %s", raw, after)
		}
	}
	doBeat(t, caller, update...)
	doBeat(t, caller)
	assertUntouched(t)
	doBeat(t, []string{"COMMANDEM_SESSION_ID=parent-fixture", "COMMANDEM_SQUADRON_MEMBER=sibling"}, "--task", "Wrong member")
	assertUntouched(t)
	doBeat(t, nil, "--session", "parent-fixture", "--task", "Explicit session is not caller proof")
	assertUntouched(t)
	if _, stderr, code := f.beat(t, caller, "--status", "invalid", "--task", "Failed beat"); code == 0 || !strings.Contains(stderr, "unknown status") {
		t.Errorf("invalid beat = %d: %s", code, stderr)
	}
	assertUntouched(t)
	if _, stderr, code := f.beat(t, caller, "--task", strings.Repeat("x", 201)); code == 0 || !strings.Contains(stderr, "task") {
		t.Errorf("overlong matched task = %d: %s", code, stderr)
	}
	assertUntouched(t)
	doBeat(t, caller, "--status", "running")
	_, lease = f.readLease(t)
	if lease.Blocked != "" || lease.Mission != "m-11111111" || lease.Task != "Qualify metadata patch" {
		t.Errorf("running beat should clear only block: %+v", lease)
	}
}

func TestSquadronWorkbenchLeaseBeatAcceptsMatchingDiscoveredCLIProcess(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	lease := f.lease
	lease.Owner = wblease.Owner{Agent: "codex", MemberID: "builder", PID: f.pid, PIDStart: f.birth}
	f.writeLease(t, lease)
	caller := []string{"COMMANDEM_TAKE_OWNER_PID=" + strconv.Itoa(f.pid)}
	if out, stderr, code := f.beat(t, caller, "--task", "CLI holder update"); code != 0 {
		t.Fatalf("CLI-holder beat = %d: %s%s", code, out, stderr)
	}
	_, after := f.readLease(t)
	if after.Task != "CLI holder update" || after.Owner != lease.Owner {
		t.Errorf("CLI holder progress not recorded: %+v", after)
	}
}

func TestSquadronWorkbenchLeaseBeatRejectsMismatchedStandaloneProcess(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	lease := f.lease
	lease.Owner = wblease.Owner{
		Agent: "codex", MemberID: "builder", SessionID: "standalone",
		PID: f.pid, PIDStart: "older process birth",
	}
	f.writeLease(t, lease)
	before, _ := f.readLease(t)
	caller := []string{"COMMANDEM_SESSION_ID=standalone", "COMMANDEM_TAKE_OWNER_PID=" + strconv.Itoa(f.pid)}
	if out, stderr, code := f.beat(t, caller, "--task", "Mismatched process"); code != 0 {
		t.Fatalf("board beat = %d: %s%s", code, out, stderr)
	}
	if after, _ := f.readLease(t); after != before {
		t.Errorf("same session with different process birth changed lease:\nbefore %s\nafter %s", before, after)
	}
}
