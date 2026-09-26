package approvals

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWriteListGetRemove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Empty registry.
	if es, err := List(); err != nil || len(es) != 0 {
		t.Fatalf("List (empty) = %v, %v; want nil, nil", es, err)
	}

	// Write a live entry (owned by this very process).
	e := Entry{ID: "toolu_01abc", Project: "polaris", Tool: "Bash",
		Preview: "go test ./...", Socket: "/tmp/x.sock", OwnerPID: os.Getpid(),
		Pattern: "go test ./...", Kind: "gate"}
	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	es, err := List()
	if err != nil || len(es) != 1 {
		t.Fatalf("List = %v, %v; want 1 live entry", es, err)
	}
	if es[0].ID != "toolu_01abc" || es[0].Tool != "Bash" || es[0].Socket != "/tmp/x.sock" {
		t.Errorf("entry round-trip mismatch: %+v", es[0])
	}
	// The disclosure fields the home surfaces render (review C1) survive
	// the registry round-trip.
	if es[0].Pattern != "go test ./..." || es[0].Kind != "gate" {
		t.Errorf("pattern/kind round-trip mismatch: %+v", es[0])
	}
	if es[0].ProcStarted == "" {
		t.Error("Write should have stamped ProcStarted for the live pid")
	}

	got, ok, err := Get("toolu_01abc")
	if err != nil || !ok || got.Project != "polaris" {
		t.Fatalf("Get = %+v, %v, %v", got, ok, err)
	}

	Remove("toolu_01abc")
	if _, ok, _ := Get("toolu_01abc"); ok {
		t.Error("entry still present after Remove")
	}
}

func TestListReconcilesDeadOwner(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// A pid that is definitely dead: spawn `true`, let it exit, reuse pid.
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("spawn true: %v", err)
	}
	deadPID := cmd.Process.Pid

	if err := Write(Entry{ID: "ghost", Project: "p", Tool: "Edit", OwnerPID: deadPID}); err != nil {
		t.Fatal(err)
	}
	// Also a live one, to prove only the dead is pruned.
	if err := Write(Entry{ID: "live", Project: "p", Tool: "Write", OwnerPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}

	es, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].ID != "live" {
		t.Fatalf("List should prune the dead owner, kept %+v", es)
	}
	// The ghost's file must be unlinked, not just filtered.
	if _, ok, _ := Get("ghost"); ok {
		t.Error("dead-owner entry should be unlinked from disk")
	}
}

func TestListPrunesExpiredEntryFromLiveOwner(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Write(Entry{ID: "expired-cap", Project: "p", Tool: "CapBroker",
		Kind: "cap", OwnerPID: os.Getpid(), ExpiresAt: time.Now().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	entries, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expired entry remained visible: %+v", entries)
	}
	if _, ok, err := Get("expired-cap"); err != nil || ok {
		t.Fatalf("expired entry was not removed: ok=%v err=%v", ok, err)
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"toolu_01ABC": "toolu_01ABC",
		"a/b c":       "a-b-c",
		"":            "x",
	}
	for in, want := range cases {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}
