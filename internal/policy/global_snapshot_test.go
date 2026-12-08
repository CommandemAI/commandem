package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-9f0d252a: the per-session global policy pin.
func writeGlobal(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), "policy.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func snapshotEnv(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_HOME", d)
	t.Setenv("COMMANDEM_SUPPORT_DIR", d)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
}

func hasEntry(list []string, want string) bool {
	for _, e := range list {
		if NormalizeEntry(e) == NormalizeEntry(want) {
			return true
		}
	}
	return false
}

func TestSnapshotUnchangedFileIsTheFile(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "floor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n")
	s := SnapshotGlobal()
	if got := s.Load(); got.FloorMode != "disclosed" || !hasEntry(got.UnsafeAllow, "ssh") {
		t.Fatalf("an unchanged file must load as written: %+v", got)
	}
}

func TestSnapshotMidSessionLiftIsRefused(t *testing.T) {
	snapshotEnv(t)
	s := SnapshotGlobal() // no file at start
	writeGlobal(t, "floor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n")
	got := s.Load()
	if len(got.UnsafeAllow) != 0 {
		t.Fatalf("a lift added mid-session must not apply: %+v", got)
	}
}

func TestSnapshotNeedsTheLiftAtStartAndNow(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "floor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n")
	s := SnapshotGlobal()
	writeGlobal(t, "floor_mode = 'disclosed'\nunsafe_allow = ['ssh', 'scp']\n")
	got := s.Load()
	if !hasEntry(got.UnsafeAllow, "ssh") || hasEntry(got.UnsafeAllow, "scp") {
		t.Fatalf("only the lift present at start survives: %v", got.UnsafeAllow)
	}
	writeGlobal(t, "floor_mode = 'disclosed'\nunsafe_allow = []\n")
	if got := s.Load(); hasEntry(got.UnsafeAllow, "ssh") {
		t.Fatalf("a lift the owner removed must go at once: %v", got.UnsafeAllow)
	}
}

func TestSnapshotKeepsStartTimeAskAndDenyAndAddsNewOnes(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "ask = ['make']\ndeny = ['rm']\n")
	s := SnapshotGlobal()
	writeGlobal(t, "ask = ['npm']\ndeny = []\n") // the ask and deny rules were deleted, another added
	got := s.Load()
	if !hasEntry(got.Ask, "make") || !hasEntry(got.Ask, "npm") || !hasEntry(got.Deny, "rm") {
		t.Fatalf("deleting a rule mid-session must not loosen it; adding one tightens: ask %v deny %v", got.Ask, got.Deny)
	}
}

func TestSnapshotAllowRemovalAppliesAtOnceAdditionWaits(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "allow = ['git status']\n")
	s := SnapshotGlobal()
	writeGlobal(t, "allow = ['git diff']\n")
	got := s.Load()
	if hasEntry(got.Allow, "git status") || hasEntry(got.Allow, "git diff") {
		t.Fatalf("allow is the intersection of start and now: %v", got.Allow)
	}
}

// The digest and the rules come from the same bytes: an unreadable-then-valid
// race cannot pair a stale digest with new rules.
func TestSnapshotOfAnInvalidFileFailsClosed(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "ask = ['make']\n")
	s := SnapshotGlobal()
	writeGlobal(t, "this is = not [valid toml")
	if err := s.Load().readErr; err == nil {
		t.Fatal("an invalid file must surface its read error, not the stale rules")
	}
}

// A snapshot taken on an unparseable file is a failed pin: after the owner
// repairs the file the session must not adopt it. The error names the fix.
func TestSnapshotTakenOnAnInvalidFileStaysFailedAfterRepair(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "this is = not [valid toml")
	s := SnapshotGlobal()
	writeGlobal(t, "allow = ['make']\nfloor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n")
	got := s.Load()
	if got.readErr == nil {
		t.Fatal("a session that started on an invalid policy must stay unavailable after the repair")
	}
	if msg := got.readErr.Error(); !strings.Contains(msg, "new chat") && !strings.Contains(msg, "start a new") {
		t.Fatalf("the error must name the fix: %q", msg)
	}
	if hasEntry(got.UnsafeAllow, "ssh") {
		t.Fatalf("the later file's lift must not apply: %v", got.UnsafeAllow)
	}
}

func TestSnapshotHonorsEarlierRunAuthorization(t *testing.T) {
	snapshotEnv(t)
	writeGlobal(t, "deny = ['fixture-old']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)

	// The process was authorized earlier than this local session snapshot.
	writeGlobal(t, "deny = ['fixture-new']\nunsafe_allow = ['ssh']\n")
	session := SnapshotGlobal()
	effective := EffectiveMerge(session.Load(), Policy{})
	if len(effective.Lifts) != 0 || len(effective.RefusedLifts) != 1 {
		t.Fatalf("snapshot weakened earlier run authorization: lifts=%v refused=%v", effective.Lifts, effective.RefusedLifts)
	}
	if verdict, _ := effective.Test("fixture-new"); verdict != "deny" {
		t.Fatalf("snapshot discarded tightening: %s", verdict)
	}
}
