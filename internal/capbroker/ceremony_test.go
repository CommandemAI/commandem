package capbroker

import (
	"os"
	"strings"
	"testing"
)

// The ceremony's defining property (design rows 2-4): a NON-interactive
// caller -- an agent piping stdin, a --yes run, anything without a real
// terminal factor -- cannot mint a grant. `go test` runs with stdin not a
// tty, so Authorize must refuse here by construction.
func TestAuthorizeRefusesWithoutATerminalFactor(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// Even with a passphrase enrolled, a non-tty caller is refused BEFORE any
	// prompt (the terminal itself is the "factor the machine does not hold").
	if err := Enroll("a-sufficiently-long-passphrase"); err != nil {
		t.Fatal(err)
	}
	_, err := Authorize(Card{Pattern: marsh("aws", "s3", "sync", "a", "b"), RunID: "r", Uses: 1})
	if err == nil {
		t.Fatal("Authorize must refuse a non-interactive caller (no grant without a live factor)")
	}
}

func TestEnrollRejectsShortPassphrase(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := Enroll("short"); err == nil {
		t.Error("a short passphrase must be rejected (the sealed key is offline-crackable)")
	}
	if Enrolled() {
		t.Error("a rejected enroll must not leave a seal")
	}
}

// The passphrase unseals a SIGNING KEY; a wrong passphrase yields a key whose
// signature fails verification -- there is no early "wrong passphrase" oracle,
// and the seal round-trips for the right one.
func TestSealRoundTripAndWrongPassphraseFails(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := Enroll("correct-horse-battery"); err != nil {
		t.Fatal(err)
	}
	if !verifyPassphrase("correct-horse-battery") {
		t.Error("the right passphrase must verify")
	}
	if verifyPassphrase("wrong-passphrase-here") {
		t.Error("a wrong passphrase must NOT verify (no key -> no valid signature)")
	}
}

func TestResolveEffectsNamesTheRealRemote(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(dir+"/.git", 0o755)
	_ = os.WriteFile(dir+"/.git/config",
		[]byte("[remote \"origin\"]\n\turl = git@github.com:x/y.git\n"), 0o644)
	eff := ResolveEffects(dir, "git push origin main")
	if len(eff) != 1 || eff[0] != "git remote origin -> git@github.com:x/y.git" {
		t.Errorf("resolved effects wrong: %v", eff)
	}
	// A non-git pattern resolves nothing.
	if e := ResolveEffects(dir, "aws s3 sync a b"); len(e) != 0 {
		t.Errorf("non-git pattern should resolve no git effect, got %v", e)
	}
}

// Authorize runs ValidatePattern FIRST, so a broad/non-floor pattern is refused
// at mint before any terminal factor. It ASSERTS THE ERROR TEXT so the guard
// can't pass for the wrong reason -- a re-audit (2026-09-11) showed the prior
// version passed even with the ValidatePattern call removed, because Authorize
// also refuses a non-TTY under `go test`. The specific message convicts wiring.
func TestAuthorizeRefusesBroadPattern(t *testing.T) {
	_, err := Authorize(Card{Pattern: marsh("*", "anything"), RunID: "r"})
	if err == nil || !strings.Contains(err.Error(), "must be a bare, concrete binary name") {
		t.Errorf("a wildcard argv[0] must be refused with the ValidatePattern message, got %v", err)
	}
	_, err = Authorize(Card{Pattern: marsh("evilwrapper", "x"), RunID: "r"})
	if err == nil || !strings.Contains(err.Error(), "not brokerable") {
		t.Errorf("a non-brokerable binary must be refused with the ValidatePattern message, got %v", err)
	}
}

// EnrollPassphraseStdin is the GUI enroll path (the app has a SecureField, not
// a TTY). [new] enrolls; [current, new] replaces only if current verifies.
func TestEnrollPassphraseStdin(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// Hermetic w.r.t. the ambient environment: EnrollPassphraseStdin refuses
	// by design when COMMANDEM_AGENT_RUN=1 (see
	// TestEnrollPassphraseStdinRefusesInAgentRun below), so this test -- which
	// exercises the ALLOWED path -- must not inherit that marker from
	// whatever process happens to be running `go test` (including a real
	// agent run, where it would otherwise be set and this test would fail
	// for a reason that has nothing to do with the behavior under test).
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if err := EnrollPassphraseStdin(strings.NewReader("first-pass-123456")); err != nil {
		t.Fatalf("first enroll from stdin: %v", err)
	}
	if !verifyPassphrase("first-pass-123456") {
		t.Error("the stdin-enrolled passphrase must verify")
	}
	// Replacing with the WRONG current is refused (the overwrite gate).
	if EnrollPassphraseStdin(strings.NewReader("wrong-current\nsecond-pass-123456")) == nil {
		t.Error("replacing with an incorrect current passphrase must be refused")
	}
	if !verifyPassphrase("first-pass-123456") {
		t.Error("a refused replace must leave the original enrolled")
	}
	// Replacing with the correct current succeeds.
	if err := EnrollPassphraseStdin(strings.NewReader("first-pass-123456\nsecond-pass-123456")); err != nil {
		t.Fatalf("replace with correct current: %v", err)
	}
	if !verifyPassphrase("second-pass-123456") || verifyPassphrase("first-pass-123456") {
		t.Error("replace must swap the enrolled passphrase")
	}
	// A too-short new passphrase is refused (Enroll's length gate).
	if EnrollPassphraseStdin(strings.NewReader("second-pass-123456\nshort")) == nil {
		t.Error("a too-short new passphrase must be refused")
	}
}

// TestEnrollPassphraseStdinRefusesInAgentRun pins the behavior
// TestEnrollPassphraseStdin above deliberately isolates itself from: an agent
// run (COMMANDEM_AGENT_RUN=1) must never be able to mint or replace the cap
// passphrase seal, GUI path included.
func TestEnrollPassphraseStdinRefusesInAgentRun(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	err := EnrollPassphraseStdin(strings.NewReader("first-pass-123456"))
	if err == nil || !strings.Contains(err.Error(), "agent run") {
		t.Fatalf("EnrollPassphraseStdin inside an agent run = %v, want a refusal naming the agent run", err)
	}
	if Enrolled() {
		t.Error("a refused agent-run enroll must not leave a seal")
	}
}
