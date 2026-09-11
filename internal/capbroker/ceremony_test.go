package capbroker

import (
	"os"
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
// at mint before any terminal factor -- the self-minted general-exec door
// (audit #6) never becomes a grant.
func TestAuthorizeRefusesBroadPattern(t *testing.T) {
	if _, err := Authorize(Card{Pattern: marsh("*", "anything"), RunID: "r"}); err == nil {
		t.Error("a wildcard argv[0] pattern must be refused at mint")
	}
	if _, err := Authorize(Card{Pattern: marsh("/tmp/wrapper", "x"), RunID: "r"}); err == nil {
		t.Error("a non-floor binary pattern must be refused at mint")
	}
}
