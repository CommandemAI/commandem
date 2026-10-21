package pushaudit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --- test helpers: hermetic temp repos + a bare "remote", no network. ---

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func newWorkRepo(t *testing.T, home string) (work, bare string) {
	t.Helper()
	bare = filepath.Join(home, "remote.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, bare, "init", "-q", "--bare")
	runGit(t, bare, "symbolic-ref", "HEAD", "refs/heads/main")

	work = filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "init", "-q", "-b", "main")
	runGit(t, work, "config", "user.email", "t@e.com")
	runGit(t, work, "config", "user.name", "t")
	runGit(t, work, "remote", "add", "origin", bare)
	return work, bare
}

// commitFile writes a file, commits it, and returns the new commit's full sha.
func commitFile(t *testing.T, dir, name, content, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", msg)
	return strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
}

// auditLine formats one push-audit.log line exactly like the pre-push
// hook writes it (see scripts/git-hooks/pre-push), timestamp given
// explicitly so tests can place it before/after real git activity
// without needing to sleep across hour-scale gaps.
func auditLine(ts time.Time, remote, url, cwd, chain string, refs []RefUpdate) string {
	var parts []string
	for _, r := range refs {
		parts = append(parts, r.LocalSHA+":"+r.RemoteRef)
	}
	return fmt.Sprintf("%s remote=%s url=%s cwd=%s chain=%s refs=%s",
		ts.UTC().Format("2006-01-02T15:04:05Z"), remote, url, cwd, chain, strings.Join(parts, ","))
}

// writeAuditLog installs push-audit.log under work's git-common-dir with
// the given lines, simulating what the pre-push hook would have written.
func writeAuditLog(t *testing.T, work string, lines []string) string {
	t.Helper()
	commonDir := strings.TrimSpace(runGit(t, work, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(work, commonDir)
	}
	dir := filepath.Join(commonDir, auditSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, auditFile)
	content := strings.Join(lines, "\n")
	if len(lines) > 0 {
		content += "\n"
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// --- scenario 1: a normal push, from THIS repo, is logged and not flagged. ---

func TestCheckRef_NormalPushNotFlagged(t *testing.T) {
	home := t.TempDir()
	work, bare := newWorkRepo(t, home)

	sha0 := commitFile(t, work, "a.txt", "a", "chore: init")
	runGit(t, work, "push", "-q", "origin", "main")

	// The hook would have recorded this push BEFORE it happened (pre-push
	// runs before the network push); backdate the audit log's only line
	// so the real push lands after FirstAudit and is "Considered".
	writeAuditLog(t, work, []string{
		auditLine(time.Now().Add(-1*time.Hour), "origin", bare, work, "",
			[]RefUpdate{{LocalSHA: sha0, RemoteRef: "refs/heads/main"}}),
	})

	report, err := CheckRef(work, "origin", "main")
	if err != nil {
		t.Fatalf("CheckRef: %v", err)
	}
	if !report.Installed {
		t.Fatal("expected Installed=true (audit log present)")
	}
	if !report.ReflogAvailable {
		t.Fatal("expected ReflogAvailable=true (we just pushed)")
	}
	if report.Considered != 1 {
		t.Fatalf("Considered = %d, want 1 (the one push)", report.Considered)
	}
	if report.IgnoredOld != 0 {
		t.Fatalf("IgnoredOld = %d, want 0", report.IgnoredOld)
	}
	if len(report.Flagged) != 0 {
		t.Fatalf("a normal local push must never be flagged: %+v", report.Flagged)
	}
}

// --- scenario 2: an advance via a push from a SECOND clone with no hook
// installed there is flagged (the exact shape of the 2026-10-15/10-20
// mystery: origin/main advanced here via `fetch`, not `update by push`,
// and no audit line anywhere covers the new tip). ---

func TestCheckRef_UnauditedAdvanceFlagged(t *testing.T) {
	home := t.TempDir()
	work, bare := newWorkRepo(t, home)

	sha0 := commitFile(t, work, "a.txt", "a", "chore: init")
	runGit(t, work, "push", "-q", "origin", "main")
	writeAuditLog(t, work, []string{
		auditLine(time.Now().Add(-1*time.Hour), "origin", bare, work, "",
			[]RefUpdate{{LocalSHA: sha0, RemoteRef: "refs/heads/main"}}),
	})

	// A second clone, with NO pre-push hook, pushes directly to the SAME
	// (fake, local) bare remote. This is the "unknown pusher" shape: content
	// lands on the remote with no local audit trail anywhere.
	clone2 := filepath.Join(home, "clone2")
	runGit(t, home, "clone", "-q", bare, clone2)
	runGit(t, clone2, "config", "user.email", "t@e.com")
	runGit(t, clone2, "config", "user.name", "t")
	shaX := commitFile(t, clone2, "x.txt", "x", "feat: x (pushed with no hook)")
	runGit(t, clone2, "push", "-q", "origin", "main")

	// work picks the advance up via a local fetch against the FAKE bare
	// remote set up above (never the real GitHub remote) -- the same way
	// a real repo's reflog shows "fetch ...: fast-forward" for someone
	// else's push.
	runGit(t, work, "fetch", "-q", "origin")

	report, err := CheckRef(work, "origin", "main")
	if err != nil {
		t.Fatalf("CheckRef: %v", err)
	}
	if report.Considered != 2 {
		t.Fatalf("Considered = %d, want 2 (the push + the fetch-advance)", report.Considered)
	}
	if len(report.Flagged) != 1 {
		t.Fatalf("Flagged = %+v, want exactly one entry for %s", report.Flagged, shaX)
	}
	got := report.Flagged[0]
	if got.SHA != shaX {
		t.Fatalf("flagged sha = %s, want %s", got.SHA, shaX)
	}
	if !strings.Contains(got.Reason, "not pushed from this machine") {
		t.Fatalf("reason = %q, want it to name the missing push-audit record", got.Reason)
	}
}

// --- scenario 3: advances before the audit log's first line predate the
// instrument and are counted + disclosed, never evaluated/flagged. ---

func TestCheckRef_AdvancesBeforeInstrumentAreIgnored(t *testing.T) {
	home := t.TempDir()
	work, _ := newWorkRepo(t, home)

	commitFile(t, work, "a.txt", "a", "chore: init")
	runGit(t, work, "push", "-q", "origin", "main")

	// A cutoff strictly AFTER the push above but BEFORE the next one --
	// crafted explicitly so the split is deterministic rather than
	// relying on sub-second git timestamp resolution.
	time.Sleep(1100 * time.Millisecond)
	cutoff := time.Now()
	time.Sleep(1100 * time.Millisecond)

	commitFile(t, work, "b.txt", "b", "chore: more")
	runGit(t, work, "push", "-q", "origin", "main")

	writeAuditLog(t, work, []string{
		auditLine(cutoff, "origin", "", work, "", nil),
	})

	report, err := CheckRef(work, "origin", "main")
	if err != nil {
		t.Fatalf("CheckRef: %v", err)
	}
	if !report.Installed {
		t.Fatal("expected Installed=true")
	}
	if report.IgnoredOld != 1 {
		t.Fatalf("IgnoredOld = %d, want 1 (the push before the cutoff)", report.IgnoredOld)
	}
	if report.Considered != 1 {
		t.Fatalf("Considered = %d, want 1 (the push after the cutoff)", report.Considered)
	}
	if len(report.Flagged) != 0 {
		t.Fatalf("both pushes are legitimately local; want nothing flagged, got %+v", report.Flagged)
	}
}

// --- scenario 4: no push-audit.log at all is an explicit "not installed"
// state -- never a false "clean" (0 flagged looks identical to "fully
// verified clean" unless a caller also checks Installed). ---

func TestCheckRef_MissingAuditLogIsDisclosedNotInstalled(t *testing.T) {
	home := t.TempDir()
	work, _ := newWorkRepo(t, home)
	commitFile(t, work, "a.txt", "a", "chore: init")
	runGit(t, work, "push", "-q", "origin", "main")
	// Deliberately: no writeAuditLog call. The hook has simply never run
	// here (or was never installed).

	report, err := CheckRef(work, "origin", "main")
	if err != nil {
		t.Fatalf("CheckRef: %v", err)
	}
	if report.Installed {
		t.Fatal("expected Installed=false: no push-audit.log was written")
	}
	if !report.FirstAudit.IsZero() {
		t.Fatalf("FirstAudit should be zero when uninstalled, got %v", report.FirstAudit)
	}
	if report.Considered != 0 || report.IgnoredOld != 0 || len(report.Flagged) != 0 {
		t.Fatalf("uninstalled report should evaluate nothing: %+v", report)
	}
	// The trap this guards against: Clean() alone is true here even
	// though NOTHING was verified. A caller (commandem doctor) MUST
	// branch on Installed before treating Clean() as meaningful.
	if !report.Clean() {
		t.Fatal("Clean() is defined as len(Flagged)==0, which is vacuously true when uninstalled")
	}
}

// --- a missing reflog (the ref was never fetched here) is its own
// disclosed state, same discipline as a missing audit log. ---

func TestCheckRef_NoReflogIsDisclosed(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "init", "-q", "-b", "main")
	runGit(t, work, "config", "user.email", "t@e.com")
	runGit(t, work, "config", "user.name", "t")
	commitFile(t, work, "a.txt", "a", "chore: init")
	// No remote, no fetch, no push: refs/remotes/origin/main never existed.
	writeAuditLog(t, work, []string{
		auditLine(time.Now(), "origin", "https://example.invalid/x.git", work, "", nil),
	})

	report, err := CheckRef(work, "origin", "main")
	if err != nil {
		t.Fatalf("CheckRef: %v", err)
	}
	if report.ReflogAvailable {
		t.Fatal("expected ReflogAvailable=false: the ref has no reflog")
	}
	if report.Considered != 0 || len(report.Flagged) != 0 {
		t.Fatalf("nothing should be evaluated without a reflog: %+v", report)
	}
}

// --- the ancestor-covering rule, isolated: a push whose recorded tip is a
// strict DESCENDANT of the advance under test still counts as covering it
// (the push necessarily carried that ancestor's content too). ---

func TestCoveredByAudit_AncestorCovering(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "init", "-q", "-b", "main")
	runGit(t, work, "config", "user.email", "t@e.com")
	runGit(t, work, "config", "user.name", "t")
	shaA := commitFile(t, work, "a.txt", "a", "chore: a")
	shaB := commitFile(t, work, "b.txt", "b", "chore: b, descendant of a")

	records := []PushRecord{{
		Refs: []RefUpdate{{LocalSHA: shaB, RemoteRef: "refs/heads/main"}},
	}}
	if !coveredByAudit(work, shaA, "main", records) {
		t.Fatalf("shaA is an ancestor of the audited push's tip shaB; expected covered")
	}
	if !coveredByAudit(work, shaB, "main", records) {
		t.Fatalf("an exact match (shaB covers shaB) must also count as covered")
	}
	if coveredByAudit(work, strings.Repeat("0", 40), "main", records) {
		t.Fatal("an unrelated sha must not be covered")
	}
	// A push recorded against a DIFFERENT branch proves nothing about main.
	otherBranchRecords := []PushRecord{{
		Refs: []RefUpdate{{LocalSHA: shaB, RemoteRef: "refs/heads/other"}},
	}}
	if coveredByAudit(work, shaA, "main", otherBranchRecords) {
		t.Fatal("a push to refs/heads/other must not cover an advance on main")
	}
}

// --- parser robustness: a pre-existing audit log line written before
// refs= shipped (no refs field at all) must still parse, since the real
// Commandem repo already has lines in exactly this shape. ---

func TestParsePushLine(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		wantOK  bool
		wantRef int
	}{
		{
			name:    "with refs",
			line:    "2026-10-20T22:55:18Z remote=origin url=https://example.invalid/x.git cwd=/x chain= | 1:bash refs=abc123:refs/heads/main,def456:refs/heads/other",
			wantOK:  true,
			wantRef: 2,
		},
		{
			name:    "pre-existing line with no refs field (old format)",
			line:    "2026-10-20T22:55:18Z remote=origin url=https://example.invalid/x.git cwd=/x chain= | 1:bash | 2:git",
			wantOK:  true,
			wantRef: 0,
		},
		{
			name:   "malformed, no markers",
			line:   "not a valid audit line",
			wantOK: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec, ok := parsePushLine(c.line)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if !ok {
				return
			}
			if len(rec.Refs) != c.wantRef {
				t.Fatalf("len(Refs) = %d, want %d (%+v)", len(rec.Refs), c.wantRef, rec.Refs)
			}
		})
	}
}
