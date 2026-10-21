package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func pushAuditGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l",
		"GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func pushAuditCommit(t *testing.T, dir, name, content, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pushAuditGit(t, dir, "add", "-A")
	pushAuditGit(t, dir, "commit", "-q", "-m", msg)
	return pushAuditGit(t, dir, "rev-parse", "HEAD")
}

// TestDoctorReportsPushAuditFinding wires internal/pushaudit end to end
// through the `doctor` verb: a registered project whose origin/main
// advanced via a second-clone push with no local audit record must show
// up in both `doctor --json`'s "push_audit" key and the plain-text
// "Unaudited remote advance" section -- the same way the idle-workbench
// and stale-fleet-node signals already do.
func TestDoctorReportsPushAuditFinding(t *testing.T) {
	home := wbpruneHome(t)

	bare := filepath.Join(home, "remote.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	pushAuditGit(t, bare, "init", "-q", "--bare")
	pushAuditGit(t, bare, "symbolic-ref", "HEAD", "refs/heads/main")

	work := filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	pushAuditGit(t, work, "init", "-q", "-b", "main")
	pushAuditGit(t, work, "remote", "add", "origin", bare)
	sha0 := pushAuditCommit(t, work, "a.txt", "a", "chore: init")
	pushAuditGit(t, work, "push", "-q", "origin", "main")

	// Simulate the pre-push hook having recorded that first push.
	commonDir := pushAuditGit(t, work, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(work, commonDir)
	}
	auditDir := filepath.Join(commonDir, "commandem-hook")
	if err := os.MkdirAll(auditDir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := time.Now().Add(-1*time.Hour).UTC().Format("2006-01-02T15:04:05Z") +
		" remote=origin url=" + bare + " cwd=" + work + " chain= refs=" + sha0 + ":refs/heads/main\n"
	if err := os.WriteFile(filepath.Join(auditDir, "push-audit.log"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	// A second clone with NO hook pushes directly to the (fake, local)
	// bare remote -- the "unknown pusher" shape.
	clone2 := filepath.Join(home, "clone2")
	pushAuditGit(t, home, "clone", "-q", bare, clone2)
	shaX := pushAuditCommit(t, clone2, "x.txt", "x", "feat: x (no hook)")
	pushAuditGit(t, clone2, "push", "-q", "origin", "main")

	// work observes the advance via a local fetch against the fake
	// remote set up above (never a real network remote).
	pushAuditGit(t, work, "fetch", "-q", "origin")

	if _, err := registry.Register(registry.ProjectConfig{Name: "pushauditproj", WorkingDir: work}); err != nil {
		t.Fatal(err)
	}

	code, jsonOut := execVerb(t, "doctor", "--json")
	if !strings.Contains(jsonOut, `"push_audit"`) {
		t.Fatalf("doctor --json missing push_audit key: %s", jsonOut)
	}
	if !strings.Contains(jsonOut, shaX) {
		t.Fatalf("doctor --json push_audit does not name the flagged sha %s: %s", shaX, jsonOut)
	}
	if !strings.Contains(jsonOut, "not pushed from this machine") {
		t.Fatalf("doctor --json missing the flagged reason: %s", jsonOut)
	}
	// Non-failing signal: push_audit findings must not flip the exit code.
	if code != 0 {
		t.Fatalf("doctor --json exit = %d, want 0 (push_audit is non-failing)", code)
	}

	_, textOut := execVerb(t, "doctor")
	if !strings.Contains(textOut, "Unaudited remote advance") {
		t.Fatalf("doctor text output missing the push-audit section: %s", textOut)
	}
	if !strings.Contains(textOut, shaX[:8]) {
		t.Fatalf("doctor text output does not name the flagged sha: %s", textOut)
	}
}

// TestDoctorOmitsUninstrumentedProjectFromPushAudit: a registered project
// with no push-audit.log at all must never appear in push_audit -- its
// absence from the list is the disclosed "not watched yet" state, never
// a false "clean".
func TestDoctorOmitsUninstrumentedProjectFromPushAudit(t *testing.T) {
	wbpruneHome(t)
	dir := t.TempDir()
	pushAuditGit(t, dir, "init", "-q", "-b", "main")
	pushAuditCommit(t, dir, "a.txt", "a", "chore: init")
	if _, err := registry.Register(registry.ProjectConfig{Name: "uninstrumented", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}

	_, jsonOut := execVerb(t, "doctor", "--json")
	if !strings.Contains(jsonOut, `"push_audit": []`) {
		t.Fatalf("expected an empty push_audit list for a project with no hook installed: %s", jsonOut)
	}
}
