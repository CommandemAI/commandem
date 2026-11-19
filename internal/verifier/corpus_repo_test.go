package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// fixtureEnv strips the repo-pointing GIT_* variables so these helpers work
// when the tests run under a git hook (the same reason worktree.cleanGitEnv
// exists).
func fixtureEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="), strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="), strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="):
			continue
		}
		out = append(out, e)
	}
	return out
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = fixtureEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// ffile is one file of a fixture commit. A nil Content deletes the file.
type ffile struct {
	Content string
	Mode    os.FileMode
}

func f(content string) ffile { return ffile{Content: content, Mode: 0o644} }
func x(content string) ffile { return ffile{Content: content, Mode: 0o755} }

// fixture is a real temp git repo: a base commit and (optionally) a work
// commit on top of it. No mocked git, the project's convention.
type fixture struct {
	Dir      string
	Base     string
	Work     string
	TrunkRef string
}

func newFixture(t *testing.T, base map[string]ffile) *fixture {
	t.Helper()
	dir := t.TempDir()
	fx := &fixture{Dir: dir, TrunkRef: "refs/heads/main"}
	fixtureGit(t, dir, "init", "-q", "-b", "main")
	fixtureGit(t, dir, "config", "user.name", "fixture")
	fixtureGit(t, dir, "config", "user.email", "fixture@users.noreply.github.com")
	fixtureGit(t, dir, "config", "commit.gpgsign", "false")
	if _, ok := base["README"]; !ok {
		base["README"] = f("base\n")
	}
	// The feature check lives in a base script, so the check command names an
	// unchanged file: a command that names a file the work adds or edits has
	// that file overlaid on the base arm (design: the check as the work tree
	// defines it), which would make a presence test pass on base.
	if _, ok := base["has-feature.sh"]; !ok {
		base["has-feature.sh"] = f("test -f feature.txt\n")
	}
	fx.apply(t, base)
	fixtureGit(t, dir, "add", "-A")
	fixtureGit(t, dir, "commit", "-qm", "base")
	fx.Base = fixtureGit(t, dir, "rev-parse", "HEAD")
	return fx
}

func (fx *fixture) apply(t *testing.T, files map[string]ffile) {
	t.Helper()
	for name, file := range files {
		p := filepath.Join(fx.Dir, name)
		if file.Content == "\x00delete" {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(file.Content), file.Mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, file.Mode); err != nil {
			t.Fatal(err)
		}
	}
}

// work commits files on top of the base and moves the primary checkout back
// to the base, so the work lives only as a commit (the usual lane shape).
// The trunk ref therefore stays at base.
func (fx *fixture) work(t *testing.T, files map[string]ffile) *fixture {
	t.Helper()
	fixtureGit(t, fx.Dir, "checkout", "-q", "-b", "lane")
	fx.apply(t, files)
	fixtureGit(t, fx.Dir, "add", "-A")
	fixtureGit(t, fx.Dir, "commit", "-qm", "work")
	fx.Work = fixtureGit(t, fx.Dir, "rev-parse", "HEAD")
	fixtureGit(t, fx.Dir, "checkout", "-q", "main")
	return fx
}

func (fx *fixture) subject() Subject {
	return Subject{RepoDir: fx.Dir, BaseCommit: fx.Base, WorkCommit: fx.Work, TrunkRef: fx.TrunkRef}
}

// checkoutAt makes a throwaway detached checkout of commit for hand runs.
func (fx *fixture) checkoutAt(t *testing.T, commit string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "co")
	fixtureGit(t, fx.Dir, "worktree", "add", "-q", "--detach", dir, commit)
	t.Cleanup(func() { _ = exec.Command("git", "-C", fx.Dir, "worktree", "remove", "--force", dir).Run() })
	return dir
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

const goMod = "module fx\n\ngo 1.21\n"

// goBase is a Go module whose test fails until Feature returns true.
func goBase() map[string]ffile {
	return map[string]ffile{
		"go.mod":          f(goMod),
		"feature.go":      f("package fx\n\nfunc Feature() bool { return false }\n"),
		"feature_test.go": f("package fx\n\nimport \"testing\"\n\nfunc TestFeature(t *testing.T) {\n\tif !Feature() {\n\t\tt.Fatal(\"feature missing\")\n\t}\n}\n"),
	}
}

// contract builds a frozen contract with its revision computed.
func contract(t *testing.T, claims []gatecontract.CompletionClaim, protected []gatecontract.ProtectedInput) *gatecontract.GateContract {
	t.Helper()
	c := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "corpus", Title: "corpus", Project: "corpus", Goal: "corpus",
		Claims: claims, ProtectedInputs: protected,
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{"corpus fixture"},
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
	}
	c, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

func cmdCheck(id, command string) gatecontract.GateCheck {
	zero := 0
	return gatecontract.GateCheck{ID: id, Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"e-" + id}, Command: command,
		TimeoutSeconds: 20, Expected: gatecontract.CheckExpectation{ExitCode: &zero}}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
