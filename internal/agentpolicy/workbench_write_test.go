package agentpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestWorkbenchProofInputsArePostureProtected(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		want string
	}{
		{"project registry", filepath.Join(fxSD, "projects", "fixture.toml"), policy.EntryApprovalPolicyFiles},
		{"provenance record", filepath.Join(fxSD, "projects", "own-workbench-fixture.json"), policy.EntryProtectedPaths},
		{"git linkage", filepath.Join(fxProj, ".git", "worktrees", "fixture", "gitdir"), policy.EntryProtectedPaths},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !entrySet(ClassifyProtected(fxQuery("Write", "", tc.path)))[tc.want] {
				t.Fatalf("workbench identity input %q should require %s", tc.path, tc.want)
			}
		})
	}
	if hits := ClassifyProtected(fxQuery("Read", "", filepath.Join(fxSD, "projects", "fixture.toml"))); len(hits) != 0 {
		t.Fatalf("read-only registry lookup was classified as a write: %v", hits)
	}
}

func TestRegisteredWorkbenchProofIsLimitedToLiteralWrites(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("filesystem identity proof is supported on macOS and Linux")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	support := filepath.Join(home, "support")
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	project := filepath.Join(home, "Code", "fixture")
	slot := filepath.Join(home, "Code", "worktrees", "fixture-codex-1")
	for _, dir := range []string{filepath.Join(support, "projects"), project, filepath.Dir(slot)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v: %s", err, out)
		}
	}
	git("init", "-q")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com",
		"commit", "-q", "--allow-empty", "-m", "fixture")
	git("worktree", "add", "-q", "-b", "fixture-slot", slot)
	check := func(command, want string) {
		t.Helper()
		q := ProtectedQuery{
			PostureQuery: PostureQuery{SupportDir: support, Home: home, Cwd: project, Tool: "Bash", Command: command},
			ProjectRoot:  project,
		}
		verdict, hit := NamedVerdict(policy.Effective{}, q)
		if verdict != want {
			t.Errorf("gate verdict for %q = %q (%+v), want %q", command, verdict, hit, want)
		}
	}
	write := "cd " + shellQuoteForFixture(slot) + " && printf fixture > note.txt"
	check(write, "ask")
	if err := workbench.RecordOwnWorkbench(support, home, project, slot); err != nil {
		t.Fatal(err)
	}
	check(write, "")
	// Captured false card 2026-12-08: a relative heredoc write into a nested
	// directory of the proven slot is the lane's own work.
	if err := os.MkdirAll(filepath.Join(slot, "site", "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("cd "+shellQuoteForFixture(slot)+" && cat > site/assets/gallery.css <<'EOF'\nbody{}\nEOF", "")
	// Captured 2026-12-09: the exit-code idiom after a redirected build.
	if err := os.MkdirAll(filepath.Join(slot, "menubar"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("cd "+shellQuoteForFixture(slot)+"/menubar && (A=4 swift test > th-green.log 2>&1; echo exit=$?)", "")
	check("cd "+shellQuoteForFixture(slot)+"/menubar && (A=4 swift test > th-green.log 2>&1; echo $HOME)", "ask")
	// Relative-path controls: the same relative write from an unproven repo,
	// and a relative escape out of the slot, still ask.
	unproven := filepath.Join(home, "Code", "unproven")
	if err := os.MkdirAll(filepath.Join(unproven, "site", "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("cd "+shellQuoteForFixture(unproven)+" && cat > site/assets/gallery.css <<'EOF'\nbody{}\nEOF", "ask")
	// Review 2026-12-08: a segment that creates or retargets the path before
	// the write runs after the provenance check, so the line keeps the card.
	victim := filepath.Join(home, "Code", "unproven", "keep.go")
	check("ln -s "+shellQuoteForFixture(victim)+" "+shellQuoteForFixture(filepath.Join(slot, "f"))+
		" && printf x > "+shellQuoteForFixture(filepath.Join(slot, "f")), "ask")
	check("cd "+shellQuoteForFixture(slot)+" && ln -s "+shellQuoteForFixture(victim)+" f; printf x > f", "ask")
	check("cd "+shellQuoteForFixture(slot)+" && cat > ../fixture/site/assets/gallery.css <<'EOF'\nbody{}\nEOF", "ask")
	check("rm -f "+shellQuoteForFixture(filepath.Join(slot, "note.txt")), "ask")
	check("printf fixture > "+shellQuoteForFixture(filepath.Join(home, "Documents", "note.txt")), "ask")
	check("printf fixture > "+shellQuoteForFixture(filepath.Join(home, ".ssh", "note.txt")), "ask")
	if err := os.Symlink(filepath.Join(home, "Documents"), filepath.Join(slot, "linked")); err != nil {
		t.Fatal(err)
	}
	check("printf fixture > "+shellQuoteForFixture(filepath.Join(slot, "linked", "note.txt")), "ask")
}

func shellQuoteForFixture(path string) string { return "'" + path + "'" }
