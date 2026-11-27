package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// The e2e harness must never run an agent CLI the owner has installed: version
// probes (setup agents, clis, open) execute real binaries under a throwaway
// HOME, which is slow, depends on the machine, and let vendor helpers write into
// the temp directory after a test ended (the Muse TempDir flake). Every
// subprocess therefore gets a PATH of one shim directory of stub scripts, one
// per agent binary in internal/clitracking, followed only by system directories.
// git, go, python3 and make are symlinked into the shim directory so the system tail never
// needs /opt/homebrew/bin or /usr/local/bin, where real agent CLIs live.
// Tests that need a specific fake keep their COMMANDEM_*_BIN override or put
// their own directory first on PATH; those still win over the stubs.

// hermeticShimDir is set by TestMain; empty in the fixture-child processes.
var hermeticShimDir string

// hostHasCodex records whether the real PATH held codex before it was replaced.
var hostHasCodex bool

// hermeticSystemDirs are the only non-shim PATH entries.
var hermeticSystemDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// hermeticAgentBinaries lists every agent CLI binary the product knows about.
func hermeticAgentBinaries() []string {
	var names []string
	for _, t := range clitracking.Registry() {
		if t.Binary != "" {
			names = append(names, t.Binary)
		}
	}
	return names
}

// setupHermeticShim writes the stubs and the git/go symlinks under root.
func setupHermeticShim(root string) (string, error) {
	dir := filepath.Join(root, "shim")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, name := range hermeticAgentBinaries() {
		script := fmt.Sprintf("#!/bin/sh\n"+
			"# e2e hermetic stub for %[1]s: the harness never runs an installed agent CLI.\n"+
			"case \"$1\" in\n"+
			"  --version|-V|version) echo '%[1]s 0.0.0-e2e-stub';;\n"+
			"  --help|-h) printf 'Usage: %[1]s [options]\\n';;\n"+
			"  *) echo 'e2e stub: %[1]s is a hermetic fake; set its COMMANDEM_*_BIN override or put a fake first on PATH' >&2; exit 2;;\n"+
			"esac\n", name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			return "", err
		}
	}
	for _, tool := range []string{"git", "go", "python3", "make"} {
		real, err := exec.LookPath(tool)
		if err != nil {
			continue // optional tools: tests that need one skip or fail on their own
		}
		if resolved, err := filepath.EvalSymlinks(real); err == nil {
			real = resolved
		}
		if err := os.Symlink(real, filepath.Join(dir, tool)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// hermeticPATH is the PATH TestMain installs in the test process; baseEnv and
// the tests that prepend a fake directory to os.Getenv("PATH") inherit it.
func hermeticPATH() string {
	if runtime.GOOS == "windows" || hermeticShimDir == "" {
		return os.Getenv("PATH")
	}
	return strings.Join(append([]string{hermeticShimDir}, hermeticSystemDirs...), string(os.PathListSeparator))
}

// lookPathIn resolves name against an explicit PATH value.
func lookPathIn(pathValue, name string) string {
	for _, d := range filepath.SplitList(pathValue) {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func envValue(env []string, key string) string {
	v := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			v = strings.TrimPrefix(kv, key+"=")
		}
	}
	return v
}

// The guard: with the harness environment, every agent binary resolves to its
// stub inside the shim directory, never to an installed CLI, and the PATH holds
// nothing but the shim directory and system directories.
func TestHarnessPathResolvesNoRealAgentCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hermetic PATH is unix only")
	}
	if hermeticShimDir == "" {
		t.Fatal("TestMain did not create the hermetic shim directory")
	}
	pathValue := envValue(baseEnv(t.TempDir()), "PATH")
	for _, name := range hermeticAgentBinaries() {
		got := lookPathIn(pathValue, name)
		if got != filepath.Join(hermeticShimDir, name) {
			t.Errorf("%s resolves to %q under the harness PATH, want the stub in %s", name, got, hermeticShimDir)
		}
	}
	allowed := map[string]bool{hermeticShimDir: true}
	for _, d := range hermeticSystemDirs {
		allowed[d] = true
	}
	for _, d := range filepath.SplitList(pathValue) {
		if !allowed[d] {
			t.Errorf("harness PATH holds %q, which is neither the shim directory nor a system directory", d)
		}
	}
}
