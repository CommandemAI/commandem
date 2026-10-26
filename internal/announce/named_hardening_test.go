package announce

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNamedHardeningBusyLockRefusesWithoutWaiting(t *testing.T) {
	dir := namedFixture(t)
	path := filepath.Join(dir, "held.lck")
	release, err := namedLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	result := make(chan error, 1)
	go func() {
		unlock, err := namedLock(path)
		if err == nil {
			unlock()
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("busy lock admitted")
		}
	case <-time.After(250 * time.Millisecond):
		// Release and join even on the old blocking implementation.
		release()
		<-result
		t.Fatal("busy named lock waited instead of refusing")
	}
}

func TestNamedHardeningPrivateStateRefusesPublicAndHardLinks(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	path := filepath.Join(dir, "announce_names.json")
	before, _ := os.ReadFile(path)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNames(); err == nil {
		t.Error("public registry admitted")
	}
	if _, err := SetName(NameBinding{Name: "other", Project: "Fixture", PreferenceKey: "Fixture"}); err == nil {
		t.Error("public registry replaced")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("unsafe registry bytes changed")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNames(); err == nil {
		t.Error("hard-linked registry admitted")
	}
	if err := os.Remove(filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNames(); err != nil {
		t.Fatalf("private healthy opposite: %v", err)
	}
}

func TestNamedHardeningUnsafeMailboxIsNotRepaired(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	if err := os.Mkdir(NamedDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(NamedDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := StageNamed("planner", Record{ID: "unsafe", Message: "synthetic"}, namedNow()); err == nil {
		t.Error("public mailbox admitted")
	}
	info, err := os.Stat(NamedDir())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Error("unsafe preexisting directory mode changed")
	}
	if _, err := os.Stat(filepath.Join(NamedDir(), "unsafe.json")); !errors.Is(err, os.ErrNotExist) {
		t.Error("unsafe mailbox received payload")
	}
}

func TestNamedHardeningUncertainIsContentFreeHistory(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "uncertain")
	resolved := n.CreatedAt.Add(time.Second)
	n.Outcome = Outcome("uncertain")
	n.Message = ""
	n.Options = nil
	n.ResolvedAt = &resolved
	n.RecipientAddress = "codex@22222222-2222-4222-8222-222222222222"
	if err := ValidateNamedRecord(n); err != nil {
		t.Fatalf("valid uncertain refused: %v", err)
	}
	for _, bad := range []NamedRecord{storedTerminalBody(n, "synthetic"), func() NamedRecord { x := n; x.Options = []string{"reply"}; return x }(), func() NamedRecord { x := n; x.ResolvedAt = nil; return x }(), func() NamedRecord { x := n; x.RecipientAddress = "codex"; return x }()} {
		if ValidateNamedRecord(bad) == nil {
			t.Error("invalid uncertain admitted")
		}
	}
	putNamedJSON(t, filepath.Join(NamedDir(), n.ID+".json"), n)
	for _, now := range []time.Time{resolved, n.ExpiresAt.Add(time.Hour)} {
		r, err := NamedReceipts(now)
		if err != nil || len(r) != 1 {
			t.Fatalf("uncertain history refused: %v", err)
		}
		if r[0].Outcome != Outcome("uncertain") || r[0].Reason != ReceiptReason("named_delivery_uncertain") || r[0].MatchingLanes != 0 {
			t.Fatalf("false uncertainty projection: %+v", r[0])
		}
		if err := WriteReceipt(r[0]); err != nil {
			t.Fatal(err)
		}
		if !ReceiptExists(n.ID) {
			t.Error("uncertain outcome did not suppress replay")
		}
	}
}
