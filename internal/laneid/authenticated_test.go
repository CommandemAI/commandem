package laneid

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestAuthenticatedChatProcessRejectsAncestorAndSpoofedHints(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("native process birth is unavailable")
	}
	pid := os.Getpid()
	// observeProcessBirth reads the kernel table on darwin and falls back to
	// ps elsewhere, so it works in lanes that deny /bin/ps.
	birth := observeProcessBirth(pid)
	if birth == "" {
		t.Skip("process birth unavailable (kernel table and ps both denied)")
	}
	ancestors := observeProcessAncestors()
	if len(ancestors) == 0 {
		t.Skip("test runner has no observable parent")
	}
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "spoof")
	t.Setenv("COMMANDEM_TAKE_OWNER_PID", strconv.Itoa(ancestors[0].pid))
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	path := filepath.Join(dir, "chat_processes.json")
	save := func(rows ...chatlanes.Entry) {
		t.Helper()
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ancestor := authenticatedFixture(int64(ancestors[0].pid), ancestors[0].birth, "other-session", "other-lane", "")
	const selfAddress = "codex@12345678-1234-1234-1234-123456789abc"
	self := authenticatedFixture(int64(pid), string(birth), "self-session", "self-lane", selfAddress)
	stale := authenticatedFixture(int64(pid), "reused PID", "old-session", "old-lane", "")
	for _, rows := range [][]chatlanes.Entry{{ancestor}, {ancestor, stale}, {self, self}} {
		save(rows...)
		if id, ok := AuthenticatedChatProcess(); ok {
			t.Fatalf("unverified self was authenticated: %+v", id)
		}
	}
	save(ancestor, self)
	if id, ok := AuthenticatedChatProcess(); !ok || id.PID != pid || id.LaneKey != "self-lane" || id.Address != selfAddress {
		t.Fatalf("authenticated chat = %+v, ok=%v, want ledger self", id, ok)
	}
}

func authenticatedFixture(pid int64, birth, session, key, address string) chatlanes.Entry {
	agent := "codex"
	return chatlanes.Entry{
		PID: &pid, Lstart: &birth, SessionID: &session, PreferenceKey: &key, Address: &address, Agent: &agent,
	}
}

func TestAuthenticatedCallerUsesNearestLedgerAncestor(t *testing.T) {
	t.Setenv("COMMANDEM_TAKE_OWNER_PID", "110")
	t.Setenv("COMMANDEM_SESSION_ID", "coordinator")
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "coord-lane")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "codex@8e92a7a0-5804-4ae8-931c-09322e808cdc")
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "coordinator")
	const builder = "codex@2a3f9bbd-d425-4e47-93ed-e9a30e74f61a"
	rows := []chatlanes.Entry{
		authenticatedFixture(110, "coordinator birth", "coordinator", "coord-lane", "codex@8e92a7a0-5804-4ae8-931c-09322e808cdc"),
		authenticatedFixture(130, "builder birth", "builder", "builder-lane", builder),
	}
	ancestors := []processAncestor{
		{pid: 140, birth: "shell birth"},
		{pid: 135, birth: "engine birth"},
		{pid: 130, birth: "builder   birth"},
		{pid: 110, birth: "coordinator birth"},
	}
	got, ok := authenticatedCallerFrom(ancestors, rows)
	if !ok || got.SessionID != "builder" || got.LaneKey != "builder-lane" || got.PID != 130 || got.Address != builder ||
		got.MemberID != "" || got.ParentSession != "" {
		t.Fatalf("authenticated caller = %+v, ok=%t; want only the nearest ledger proxy", got, ok)
	}
}

func TestAuthenticatedCallerRejectsMissingStaleAndDuplicateRows(t *testing.T) {
	const address = "codex@2a3f9bbd-d425-4e47-93ed-e9a30e74f61a"
	live := authenticatedFixture(130, "observed birth", "fixture", "fixture-lane", address)
	stale := authenticatedFixture(130, "other birth", "fixture", "fixture-lane", address)
	other := authenticatedFixture(140, "observed birth", "fixture", "fixture-lane", address)
	anonymous := authenticatedFixture(130, "observed birth", "", "", "")
	cases := map[string][]chatlanes.Entry{
		"no row":         nil,
		"pid reuse":      {stale},
		"unrelated pid":  {other},
		"duplicate rows": {live, live},
		"anonymous row":  {anonymous},
	}
	for name, rows := range cases {
		t.Run(name, func(t *testing.T) {
			if got, ok := authenticatedCallerFrom([]processAncestor{{pid: 130, birth: "observed birth"}}, rows); ok || got.Resolved() {
				t.Fatalf("unverified ancestry authenticated as %+v", got)
			}
		})
	}
}

func TestProcessAncestorsUsesOnlyCallerChain(t *testing.T) {
	snapshot := `
  pid ppid started
  1   0    system birth
  110 1    coordinator birth
  130 110  builder     birth
  140 130  shell birth
  150 140  caller birth
  160 110  unrelated birth
`
	got := processAncestorsFrom(snapshot, 150)
	want := []processAncestor{
		{pid: 140, birth: "shell birth"},
		{pid: 130, birth: "builder birth"},
		{pid: 110, birth: "coordinator birth"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("caller ancestors = %+v, want %+v", got, want)
	}
	if got := processAncestorsFrom("130 140 builder birth\n140 130 caller birth", 140); got != nil {
		t.Fatalf("caller in an invalid ancestry cycle = %+v, want no verified chain", got)
	}
}

func TestAuthenticatedCallerObservesSystemParentDespiteHints(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("native process ancestry is not implemented on this platform")
	}
	ancestors := observeProcessAncestors()
	if os.Getppid() <= 1 {
		t.Skip("test runner has no observable parent")
	}
	if len(ancestors) == 0 || ancestors[0].pid != os.Getppid() {
		t.Fatalf("first process ancestor = %+v, want parent PID %d", ancestors, os.Getppid())
	}
	parent := ancestors[0]
	spoof := processAncestor{pid: os.Getpid(), birth: "self is not an ancestor"}
	if len(ancestors) > 1 {
		spoof = ancestors[1]
	}
	t.Setenv("COMMANDEM_TAKE_OWNER_PID", strconv.Itoa(spoof.pid))
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "spoofed-lane")
	t.Setenv("COMMANDEM_SESSION_ID", "spoofed-session")
	const actualAddress = "codex@2a3f9bbd-d425-4e47-93ed-e9a30e74f61a"
	const spoofAddress = "codex@8e92a7a0-5804-4ae8-931c-09322e808cdc"
	t.Setenv("COMMANDEM_CHAT_ADDRESS", spoofAddress)
	data, err := json.Marshal([]chatlanes.Entry{
		authenticatedFixture(int64(parent.pid), parent.birth, "actual-session", "actual-lane", actualAddress),
		authenticatedFixture(int64(spoof.pid), spoof.birth, "spoofed-session", "spoofed-lane", spoofAddress),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	path := filepath.Join(dir, "chat_processes.json")
	if got := support.InspectionPath("chat_processes.json"); got != path {
		t.Fatalf("fixture ledger resolved outside private support dir: %q", got)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok := AuthenticatedCaller()
	if !ok || got.PID != parent.pid || got.LaneKey != "actual-lane" || got.SessionID != "actual-session" || got.Address != actualAddress {
		t.Fatalf("identified %+v, ok=%t; want the actual parent identity despite copied hints", got, ok)
	}
}

func TestDarwinAncestrySurvivesPSTimeout(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getppid() <= 1 {
		t.Skip("requires an observable Darwin parent")
	}
	ancestors := observeProcessAncestorsWithFallback(func() []processAncestor {
		return nil // The ps observation returned no rows before its deadline.
	})
	if len(ancestors) == 0 || ancestors[0].pid != os.Getppid() {
		t.Fatalf("could not observe parent without ps: %+v", ancestors)
	}
}
