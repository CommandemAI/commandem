package postureguard

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setup(t *testing.T) (sup string, g *Guard, got *[]Flag) {
	t.Helper()
	home := t.TempDir()
	sup = filepath.Join(home, "sup")
	if err := os.MkdirAll(filepath.Join(sup, "approvals"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"policy.toml", "settings.toml"} {
		if err := os.WriteFile(filepath.Join(sup, f), []byte("v1 "+f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var flags []Flag
	g = New(Targets(sup, filepath.Join(home, "commandem.toml")), filepath.Join(sup, "posture_flags.jsonl"), func(f Flag) { flags = append(flags, f) })
	return sup, g, &flags
}

func TestPostureNoChangeNoFlag(t *testing.T) {
	_, g, got := setup(t)
	g.Allowed(Call{ID: "a", Tool: "Bash"})
	if out := g.Check(); len(out) != 0 || len(*got) != 0 {
		t.Fatalf("flagged without a change: %v", out)
	}
}

func TestPostureModifyRemoveCreateAreAttributed(t *testing.T) {
	sup, g, _ := setup(t)
	g.Allowed(Call{ID: "c1", Agent: "claude", Session: "s", Tool: "Bash", Preview: "x"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v2"), 0o600)
	os.Remove(filepath.Join(sup, "settings.toml"))
	os.WriteFile(filepath.Join(sup, "permissions.json"), []byte("{}"), 0o600)
	out := g.Check()
	effects := map[string]string{}
	for _, f := range out {
		effects[f.File] = f.Effect
		if f.Attributed != "call" || f.CallIDs[0] != "c1" || f.Agent != "claude" {
			t.Errorf("bad attribution: %+v", f)
		}
	}
	want := map[string]string{"policy.toml": "modified", "settings.toml": "removed", "permissions.json": "created"}
	for k, v := range want {
		if effects[k] != v {
			t.Errorf("%s: %q want %q (all: %v)", k, effects[k], v, effects)
		}
	}
}

func TestPostureSameSizeRewriteIsSeen(t *testing.T) {
	sup, g, _ := setup(t)
	g.Allowed(Call{ID: "c1"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v2 policy.toml"), 0o600) // same length
	if out := g.Check(); len(out) != 1 || out[0].Effect != "modified" {
		t.Fatalf("same-length rewrite missed: %v", out)
	}
}

func TestPostureAmbiguousAndExternal(t *testing.T) {
	sup, g, _ := setup(t)
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v2"), 0o600)
	out := g.Check()
	if len(out) != 1 || out[0].Attributed != "external" || out[0].Agent != "" || len(out[0].CallIDs) != 0 {
		t.Fatalf("a change with no pending call must be external and unblamed: %+v", out)
	}
	g.Allowed(Call{ID: "a", Agent: "claude"})
	g.pending = append(g.pending, Call{ID: "b"}) // two suspects since the last check
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v3"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "ambiguous" || len(out[0].CallIDs) != 2 {
		t.Fatalf("want ambiguous with both calls: %v", out)
	}
	// the call is settled; a later change is external, not blamed on "a"
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v4"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "external" || out[0].Agent != "" {
		t.Fatalf("a late change must not be blamed on the last call: %+v", out)
	}
}

func TestPostureDirChurnIsQuietRewriteIsNot(t *testing.T) {
	sup, g, _ := setup(t)
	g.Allowed(Call{ID: "c"})
	os.WriteFile(filepath.Join(sup, "approvals", "p1.json"), []byte("{}"), 0o600) // gate adds a card
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("an added approval entry flagged: %v", out)
	}
	os.Remove(filepath.Join(sup, "approvals", "p1.json")) // gate retires it
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("a removed approval entry flagged: %v", out)
	}
	os.WriteFile(filepath.Join(sup, "approvals", "p2.json"), []byte("{}"), 0o600)
	g.Check()
	os.WriteFile(filepath.Join(sup, "approvals", "p2.json"), []byte(`{"decision":"allow"}`), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].File != "approvals" || out[0].Entries != "p2.json" {
		t.Fatalf("a rewritten approval entry missed: %v", out)
	}
	os.RemoveAll(filepath.Join(sup, "approvals"))
	if out := g.Check(); len(out) != 1 || out[0].Effect != "removed" {
		t.Fatalf("the approvals dir vanishing missed: %v", out)
	}
}

func TestPostureAppendOnlyGrowsQuietShrinkIsFlagged(t *testing.T) {
	sup, g, _ := setup(t)
	p := filepath.Join(sup, "policy_audit.jsonl")
	os.WriteFile(p, []byte("one\ntwo\n"), 0o600)
	g.Check() // creation of a fresh log is quiet
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("three\n")
	f.Close()
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("an append flagged: %v", out)
	}
	os.WriteFile(p, []byte("one\n"), 0o600) // truncate
	if out := g.Check(); len(out) != 1 || out[0].File != "policy_audit.jsonl" {
		t.Fatalf("a truncation missed: %v", out)
	}
	os.WriteFile(p, []byte("XXXX\n"), 0o600) // rewrite in place at the same size
	g.Check()
	os.WriteFile(p, []byte("XXXX\nmore\n"), 0o600)
	g.Check()
	os.WriteFile(p, []byte("YYYY\nmore\n"), 0o600) // same size, different bytes
	if out := g.Check(); len(out) != 1 {
		t.Fatalf("a same-size rewrite of the log missed: %v", out)
	}
}

func TestPostureRebaseFileCoversOnlyTheFileWritten(t *testing.T) {
	sup, g, _ := setup(t)
	g.Allowed(Call{ID: "c1", Agent: "claude"})
	grants := filepath.Join(sup, "permissions.json")
	os.WriteFile(grants, []byte("{}"), 0o600) // an owner grant, written in-process
	RebaseFile(grants)
	os.WriteFile(filepath.Join(sup, "settings.toml"), []byte("agent"), 0o600) // not rebased
	out := g.Check()
	if len(out) != 1 || out[0].File != "settings.toml" || out[0].Attributed != "call" {
		t.Fatalf("only settings.toml should be reported, against the call: %+v", out)
	}
	// rebasing a policy file the owner did not write by this path must not
	// hide an agent edit: RebaseFile is by exact path, and callers never pass
	// policy.toml or settings.toml.
	RebaseFile(filepath.Join(sup, "not-a-target"))
}

func TestPostureRebaseReachesEveryOpenGuard(t *testing.T) {
	sup, a, _ := setup(t)
	b := New(Targets(sup, ""), filepath.Join(sup, "posture_flags.jsonl"), nil)
	defer b.Close()
	a.Allowed(Call{ID: "pending-on-a"})
	grants := filepath.Join(sup, "permissions.json")
	os.WriteFile(grants, []byte("{}"), 0o600)
	RebaseFile(grants)
	if out := a.Check(); len(out) != 0 {
		t.Fatalf("the owner's grant was blamed on gate A's call: %+v", out)
	}
	if out := b.Check(); len(out) != 0 {
		t.Fatalf("gate B saw the owner's grant as a change: %+v", out)
	}
}

func TestPostureSinkMayCallBackIntoTheGuard(t *testing.T) {
	sup, _, _ := setup(t)
	var g *Guard
	done := make(chan struct{})
	g = New(Targets(sup, ""), "", func(Flag) { g.Check(); g.Close(); close(done) })
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v2"), 0o600)
	go g.Check()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock: the sink ran under the guard lock")
	}
}

func TestPostureManifestPolicyTableOnly(t *testing.T) {
	sup, _, _ := setup(t)
	m := filepath.Join(t.TempDir(), "commandem.toml")
	os.WriteFile(m, []byte("[policy]\nallow = [\"echo\"]\n[roadmap]\nn = \"a\"\n"), 0o600)
	g := New(Targets(sup, m), "", nil)
	defer g.Close()
	os.WriteFile(m, []byte("# comment\n[roadmap]\nn = \"b\"\n[policy]\nallow = [\"echo\"]\n"), 0o600)
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("a roadmap edit or reformat flagged: %+v", out)
	}
	os.WriteFile(m, []byte("[policy]\nallow = [\"rm\"]\n"), 0o600)
	out := g.Check()
	if len(out) != 1 || out[0].File != "commandem.toml[policy]" || out[0].Effect != "modified" {
		t.Fatalf("a [policy] edit was missed: %+v", out)
	}
	os.WriteFile(m, []byte("[roadmap]\nn = \"c\"\n"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].Effect != "removed" {
		t.Fatalf("removing [policy] was missed: %+v", out)
	}
}

func TestPostureOwnFlagWriteIsNotReported(t *testing.T) {
	sup, g, _ := setup(t)
	g.Allowed(Call{ID: "c"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("v2"), 0o600)
	g.Check() // appends posture_flags.jsonl itself
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("the guard's own flag append was reported: %v", out)
	}
}

// A saved-grant reuse by ANOTHER process stamps last_used_at into
// permissions.json. This guard has no in-process registry hint for it, so the
// fingerprint itself must ignore the stamp; a real change to a grant still shows.
func TestPostureGrantReuseStampIsNotAChange(t *testing.T) {
	sup, g, _ := setup(t)
	p := filepath.Join(sup, "permissions.json")
	doc := func(stamp, resource string) []byte {
		return []byte(`{"version":1,"grants":[{"id":"g1","scope":"project","actions":[{"kind":"command","resource":"` +
			resource + `"}],"last_used_at":"` + stamp + `","created_at":"2026-12-01T00:00:00Z"}]}`)
	}
	os.WriteFile(p, doc("2026-12-04T10:00:00Z", "go test"), 0o600)
	g.Check() // created
	os.WriteFile(p, doc("2026-12-04T11:00:00Z", "go test"), 0o600)
	if out := g.Check(); len(out) != 0 {
		t.Fatalf("a last_used_at stamp was reported as a change: %+v", out)
	}
	os.WriteFile(p, doc("2026-12-04T12:00:00Z", "rm -rf"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].File != "permissions.json" {
		t.Fatalf("a real grant change was missed: %+v", out)
	}
}

func TestOwnerEditRebasesAndIsNotBlamed(t *testing.T) {
	sup, g, got := setup(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	g.Allowed(Call{ID: "c1", Agent: "claude", Session: "s", Tool: "Bash"})
	// Control: the same write without the owner path is blamed on the call.
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("agent write"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "call" {
		t.Fatalf("control: want one change attributed to the call, got %v", out)
	}
	g.Allowed(Call{ID: "c2", Agent: "claude", Session: "s", Tool: "Bash"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("owner write"), 0o600)
	appendOwnerEdit(filepath.Join(sup, "policy.toml")) // the verb process records the hash
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "owner_verb" {
		t.Fatalf("an owner edit must be journaled as owner_verb, not blamed or dropped: %v", out)
	}
	// A later write with different content is attributed again.
	g.Allowed(Call{ID: "c3", Agent: "claude", Session: "s", Tool: "Bash"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("agent write 2"), 0o600)
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "call" {
		t.Fatalf("a later agent write must be attributed, got %v (%d sink)", out, len(*got))
	}
}

func TestOwnerEditRecordIsNarrow(t *testing.T) {
	sup, g, _ := setup(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	// Only policy.toml is excused: a settings.toml change with a recorded hash is still blamed.
	g.Allowed(Call{ID: "c1", Agent: "claude", Session: "s", Tool: "Bash"})
	os.WriteFile(filepath.Join(sup, "settings.toml"), []byte("owner?"), 0o600)
	appendOwnerEdit(filepath.Join(sup, "settings.toml"))
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "call" {
		t.Fatalf("settings.toml must not be excused by an owner record: %v", out)
	}
	// An old record (before the baseline) is not replayed for a later write of the same content.
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("old owner state"), 0o600)
	appendOwnerEdit(filepath.Join(sup, "policy.toml"))
	g.Check() // consumes it
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("other"), 0o600)
	g.Check()
	g.Allowed(Call{ID: "c2", Agent: "claude", Session: "s", Tool: "Bash"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("old owner state"), 0o600) // replay
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "call" {
		t.Fatalf("a replayed owner state must be attributed to the call: %v", out)
	}
}

func TestOwnerEditRefusedFromAChatDescendant(t *testing.T) {
	sup, g, _ := setup(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	old := OwnerEditRefusal
	OwnerEditRefusal = func() string { return "descends from a chat" }
	t.Cleanup(func() { OwnerEditRefusal = old })
	g.Allowed(Call{ID: "c1", Agent: "claude", Session: "s", Tool: "Bash"})
	os.WriteFile(filepath.Join(sup, "policy.toml"), []byte("agent via verb"), 0o600)
	RecordOwnerEdit(filepath.Join(sup, "policy.toml"))
	if out := g.Check(); len(out) != 1 || out[0].Attributed != "call" {
		t.Fatalf("a chat descendant's verb must be blamed on the call: %v", out)
	}
}

// Package YO-1: the YOLO grant record is guarded like the other posture files.
func TestTargetsGuardTheYOLORecord(t *testing.T) {
	sup, g, _ := setup(t)
	_ = g
	var found bool
	for _, tg := range Targets(sup, "") {
		if tg.Name == "yolo_grants.json" {
			found = true
		}
	}
	if !found {
		t.Fatal("Targets lacks yolo_grants.json")
	}
	rec := filepath.Join(sup, "yolo_grants.json")
	if err := os.WriteFile(rec, []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var flags []Flag
	gd := New(Targets(sup, ""), filepath.Join(sup, "posture_flags.jsonl"), func(f Flag) { flags = append(flags, f) })
	gd.Allowed(Call{ID: "c", Agent: "claude", Tool: "Bash", Preview: "x"})
	if err := os.WriteFile(rec, []byte(`{"v":1,"grants":[{"id":"y"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := gd.Check(); len(out) == 0 {
		t.Fatalf("an edit to yolo_grants.json raised no flag")
	}
}
