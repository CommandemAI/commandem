package buildslot

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The library, not only the `slot run` verb, must refuse a relative or
// in-worktree slot dir: any caller of AppendRecord/Acquire/scale writes
// through Dir(). Trigger: untracked slots/ (runs.jsonl, scale.json,
// slot-0.lock, queue/mutex) appeared in a workbench.
func TestLibraryWritesRefuseRelativeSlotDir(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	t.Setenv(EnvSlotSupportDir, "rel/dir")
	err := AppendRecord(Record{Label: "guard"})
	if err == nil || !strings.Contains(err.Error(), "relative") {
		t.Fatalf("AppendRecord accepted a relative slot dir: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(cwd, "rel")); serr == nil {
		t.Fatal("a relative slot dir was created in the working directory")
	}
}

func TestLibraryWritesRefuseWorktreeSlotDir(t *testing.T) {
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvSlotSupportDir, filepath.Join(wt, "sub"))
	err := AppendRecord(Record{Label: "guard"})
	if err == nil || !strings.Contains(err.Error(), "git worktree") {
		t.Fatalf("AppendRecord accepted an in-worktree slot dir: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(wt, "sub")); serr == nil {
		t.Fatal("slot state was written inside a git worktree")
	}
}

// TestMain fails the package if its test run left slot state under the repo
// root (the instrument for the stray slots/ dir that could not be convicted).
func TestMain(m *testing.M) {
	code := m.Run()
	if root := repoRoot(); root != "" {
		if stray := untrackedUnignored(root, straySlotState(root)); len(stray) > 0 {
			os.Stderr.WriteString("commandem: slot: test run left slot state under the repo root: " + strings.Join(stray, ", ") + " (" + callerContext() + ")\n")
			code = 1
		}
	}
	os.Exit(code)
}

func repoRoot() string {
	wd, _ := os.Getwd()
	for p := wd; ; p = filepath.Dir(p) {
		if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
			return p
		}
		if filepath.Dir(p) == p {
			return ""
		}
	}
}

// straySlotState lists slots/ dirs holding slot files anywhere under root.
func straySlotState(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() && d.Name() == "slots" {
			for _, f := range []string{"runs.jsonl", "scale.json", "slot-0.lock", "queue"} {
				if _, err := os.Lstat(filepath.Join(p, f)); err == nil {
					out = append(out, p)
					break
				}
			}
		}
		return nil
	})
	return out
}

// The stray detector can fail: it must see a planted slots/ dir.
func TestStraySlotDetectorSeesPlantedState(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "pkg", "slots")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := straySlotState(root); len(got) != 0 {
		t.Fatalf("empty slots dir flagged: %v", got)
	}
	if err := os.WriteFile(filepath.Join(d, "runs.jsonl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := straySlotState(root); len(got) != 1 {
		t.Fatalf("planted slot state not found: %v", got)
	}
}

// untrackedUnignored drops paths git ignores (e.g. menubar/.live-support).
func untrackedUnignored(root string, paths []string) []string {
	var out []string
	for _, p := range paths {
		c := exec.Command("git", "-C", root, "check-ignore", "-q", p)
		if c.Run() != nil {
			out = append(out, p)
		}
	}
	return out
}

// A refusal must say who called: the stray slots/ writer was never convicted
// because the old error named only the directory.
func TestRefusalNamesCaller(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	t.Setenv(EnvSlotSupportDir, "rel/dir")
	err := AppendRecord(Record{Label: "guard"})
	if err == nil {
		t.Fatal("relative slot dir accepted")
	}
	msg := err.Error()
	wd, _ := os.Getwd()
	for _, want := range []string{
		"commandem: slot:",
		"command=" + filepath.Base(os.Args[0]),
		"ppid=" + strconv.Itoa(os.Getppid()),
		"cwd=" + wd,
		"slot_dir=",
		"via=" + EnvSlotSupportDir + "=rel/dir",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal lacks %q: %s", want, msg)
		}
	}
}

func TestCallerContextNamesEnvVar(t *testing.T) {
	t.Setenv(EnvSlotSupportDir, "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", "/x/support")
	if got := callerContext(); !strings.Contains(got, "via=COMMANDEM_SUPPORT_DIR=/x/support") {
		t.Fatalf("env var not named: %s", got)
	}
}

// A refusal and the TestMain stray-slots message must never carry argv or
// env values: a command line can hold a token. Negative control for the
// caller context.
func TestCallerContextNeverLeaksSecrets(t *testing.T) {
	old := os.Args
	os.Args = []string{"/usr/bin/fake", "--token=sk-test-PLANTED123", "PLANTED123"}
	t.Cleanup(func() { os.Args = old })
	t.Setenv("ANTHROPIC_API_KEY", "sk-test-PLANTED123")
	t.Chdir(t.TempDir())
	t.Setenv(EnvSlotSupportDir, "rel/dir")
	err := AppendRecord(Record{Label: "guard"})
	if err == nil {
		t.Fatal("relative slot dir accepted")
	}
	for name, msg := range map[string]string{"refusal": err.Error(), "context": callerContext()} {
		if strings.Contains(msg, "PLANTED123") {
			t.Errorf("%s leaks a planted secret: %s", name, msg)
		}
		if !strings.Contains(msg, "command=fake ") {
			t.Errorf("%s lacks the executable basename: %s", name, msg)
		}
	}
}
