package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// writeOwnershipTranscript drops a minimal, valid session file at
// <configDir>/projects/<encoded working_dir>/<id>.jsonl, the exact shape
// CheckOwnership/SessionPathAt look for.
func writeOwnershipTranscript(t *testing.T, configDir, workingDir, id string) string {
	t.Helper()
	dir := filepath.Join(configDir, "projects", EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	ownA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	ownB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	ownC = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

// A session that lives under the project's OWN dir is ALLOWED. This is the
// ordinary, overwhelmingly common case: resuming your own last chat.
func TestCheckOwnershipAllowsOwnSession(t *testing.T) {
	configDir := t.TempDir()
	mine := t.TempDir()
	writeOwnershipTranscript(t, configDir, mine, ownA)

	got, dir := CheckOwnership(configDir, []string{mine}, ownA)
	if got != OwnershipAllowed {
		t.Fatalf("got %v, want Allowed", got)
	}
	if dir != mine {
		t.Fatalf("owner dir = %q, want %q", dir, mine)
	}
}

// A session found under a SECOND candidate (a registered workbench of the
// project, not the project's own dir) is also ALLOWED -- the explicit
// must-handle edge case from the coordinator: a project's workbenches are
// valid owners too.
func TestCheckOwnershipAllowsSecondaryCandidate(t *testing.T) {
	configDir := t.TempDir()
	base := t.TempDir()
	workbenchDir := t.TempDir()
	writeOwnershipTranscript(t, configDir, workbenchDir, ownA)

	got, dir := CheckOwnership(configDir, []string{base, workbenchDir}, ownA)
	if got != OwnershipAllowed {
		t.Fatalf("got %v, want Allowed", got)
	}
	if dir != workbenchDir {
		t.Fatalf("owner dir = %q, want %q", dir, workbenchDir)
	}
}

// The RENAME-COPY case: the standing CLAUDE.md directive has an old encoded
// session dir copied to a new path's encoding on a project rename, so a
// legitimate session can exist under BOTH the current working_dir AND a
// stale, no-longer-registered one. Found under the project's own dir must
// ALLOW regardless of what else exists elsewhere.
func TestCheckOwnershipAllowsRenameCopiedSession(t *testing.T) {
	configDir := t.TempDir()
	current := t.TempDir()
	staleOld := t.TempDir()
	writeOwnershipTranscript(t, configDir, current, ownA)
	writeOwnershipTranscript(t, configDir, staleOld, ownA) // the pre-rename copy

	got, dir := CheckOwnership(configDir, []string{current}, ownA)
	if got != OwnershipAllowed {
		t.Fatalf("got %v, want Allowed even though the id also exists under a stale dir", got)
	}
	if dir != current {
		t.Fatalf("owner dir = %q, want %q", dir, current)
	}
}

// The INCIDENT case: a session found ONLY under a different project's
// encoded dir -- never the candidate set -- is FOREIGN. This is what must
// never reach --resume: claude resumes an id globally, so a foreign id
// silently loads someone else's conversation instead of being rejected.
func TestCheckOwnershipRefusesForeignSession(t *testing.T) {
	configDir := t.TempDir()
	mine := t.TempDir()
	theirs := t.TempDir()
	writeOwnershipTranscript(t, configDir, theirs, ownB)

	got, dir := CheckOwnership(configDir, []string{mine}, ownB)
	if got != OwnershipForeign {
		t.Fatalf("got %v, want Foreign", got)
	}
	// The second return is the claude SESSION STORE's encoded dir for the
	// foreign project (diagnostic only) -- EncodePath is lossy (claude's own
	// external contract, see its doc comment), so it can't be reversed back
	// to `theirs` itself. Assert the encoded dir it actually resolves to.
	wantDir := filepath.Join(configDir, "projects", EncodePath(theirs))
	if dir != wantDir {
		t.Fatalf("owner dir = %q, want the foreign session-store dir %q", dir, wantDir)
	}
}

// Workbenches are candidates, but still don't launder a session that
// genuinely belongs to some other, unrelated project.
func TestCheckOwnershipForeignEvenWithWorkbenchCandidates(t *testing.T) {
	configDir := t.TempDir()
	base := t.TempDir()
	workbenchDir := t.TempDir()
	theirs := t.TempDir()
	writeOwnershipTranscript(t, configDir, theirs, ownC)

	got, _ := CheckOwnership(configDir, []string{base, workbenchDir}, ownC)
	if got != OwnershipForeign {
		t.Fatalf("got %v, want Foreign", got)
	}
}

// Found nowhere at all is UNRESUMABLE (missing), a deliberately DIFFERENT
// classification from foreign: it is simply dead (deleted, or never
// written), not a dangerous cross-project load, and callers must not treat
// the two alike.
func TestCheckOwnershipMissingWhenFoundNowhere(t *testing.T) {
	configDir := t.TempDir()
	mine := t.TempDir()
	// configDir/projects doesn't even exist yet.
	got, dir := CheckOwnership(configDir, []string{mine}, ownA)
	if got != OwnershipMissing {
		t.Fatalf("got %v, want Missing", got)
	}
	if dir != "" {
		t.Fatalf("owner dir = %q, want empty for Missing", dir)
	}
}

// An empty or malformed id (never a real session, and the exact shape a
// path-traversal attempt would take) must classify as Unknown, not Missing
// or Foreign -- callers must not refuse or fall back on it as if it were a
// real, checked id.
func TestCheckOwnershipUnknownForInvalidID(t *testing.T) {
	configDir := t.TempDir()
	mine := t.TempDir()
	for _, bad := range []string{"", "../../etc/passwd", "a/b", ".."} {
		if got, _ := CheckOwnership(configDir, []string{mine}, bad); got != OwnershipUnknown {
			t.Errorf("CheckOwnership(%q) = %v, want Unknown", bad, got)
		}
	}
}

func TestOwnershipString(t *testing.T) {
	cases := map[Ownership]string{
		OwnershipAllowed: "allowed",
		OwnershipForeign: "foreign",
		OwnershipMissing: "missing",
		OwnershipUnknown: "unknown",
		Ownership(99):    "unknown",
	}
	for o, want := range cases {
		if got := o.String(); got != want {
			t.Errorf("Ownership(%d).String() = %q, want %q", o, got, want)
		}
	}
}
