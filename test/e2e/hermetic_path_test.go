package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentinstall"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/musebin"
)

// The e2e harness must never run an agent CLI the owner has installed: version
// probes (setup agents, clis, open) execute real binaries under a throwaway
// HOME, which is slow, depends on the machine, and let vendor helpers write into
// the temp directory after a test ended (the Muse TempDir flake). Every
// subprocess therefore gets a PATH of one shim directory of stub scripts, one
// per tracked or installable agent CLI, followed only by system directories.
// git, go, python3 and make are symlinked into the shim directory so the system tail never
// needs /opt/homebrew/bin or /usr/local/bin, where real agent CLIs live.
// Providers with out-of-PATH discovery also get explicit executable pins.
// Tests can override those pins with their own fixtures.

// hermeticShimDir is set by TestMain; empty in the fixture-child processes.
var hermeticShimDir string

var hermeticAgentPins = []struct{ env, binary string }{
	{"COMMANDEM_CLAUDE_BIN", "claude"},
	{"COMMANDEM_CODEX_BIN", "codex"},
	{"COMMANDEM_GEMINI_BIN", "gemini"},
	{"COMMANDEM_ANTIGRAVITY_BIN", "agy"},
	{"COMMANDEM_GROK_BIN", "grok"},
	{"COMMANDEM_MUSE_BIN", "muse"},
}

func appendHermeticAgentPins(env []string) []string {
	if hermeticShimDir == "" {
		return env
	}
	// ACP presets otherwise search standard host install directories even
	// when a case replaces PATH to simulate a missing CLI.
	env = append(env, "COMMANDEM_STANDARD_BIN_DIRS=")
	for _, pin := range hermeticAgentPins {
		env = append(env, pin.env+"="+filepath.Join(hermeticShimDir, pin.binary))
	}
	return env
}

// hermeticSystemDirs are the only non-shim PATH entries.
var hermeticSystemDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// hermeticAgentBinaries includes both tracked CLIs and installable ACP presets.
func hermeticAgentBinaries() []string {
	var names []string
	for _, t := range clitracking.Registry() {
		if t.Binary != "" {
			names = append(names, t.Binary)
		}
	}
	for _, entry := range agentinstall.Catalog() {
		if entry.Binary != "" && !slices.Contains(names, entry.Binary) {
			names = append(names, entry.Binary)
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

// The provider resolvers can look outside PATH. Start the actual harness with
// stand-ins for host-installed agents and inherited binary overrides, then
// check that a subprocess sees the harness stubs and pins.
func TestHarnessPinsFakeAgentCLIs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hermetic PATH is unix only")
	}
	// Keep this independent of hermeticAgentPins so a missing entry fails.
	required := []struct {
		env, binary string
		resolve     func() string
	}{
		{"COMMANDEM_CLAUDE_BIN", "claude", claudebin.Path},
		{"COMMANDEM_CODEX_BIN", "codex", codexbin.Path},
		{"COMMANDEM_GEMINI_BIN", "gemini", geminibin.Path},
		{"COMMANDEM_ANTIGRAVITY_BIN", "agy", antigravitybin.Path},
		{"COMMANDEM_GROK_BIN", "grok", grokbin.Path},
		{"COMMANDEM_MUSE_BIN", "muse", musebin.Path},
	}
	const hostBinEnv = "COMMANDEM_E2E_CANARY_HOST_BIN"
	hostBin := os.Getenv(hostBinEnv)
	if hostBin == "" {
		hostBin = t.TempDir()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(t.Context(), exe, "-test.run=^TestHarnessPinsFakeAgentCLIs$")
		child.Env = append(os.Environ(), hostBinEnv+"="+hostBin,
			"PATH="+hostBin+string(os.PathListSeparator)+os.Getenv("PATH"))
		for _, agent := range required {
			path := filepath.Join(hostBin, agent.binary)
			if err := os.WriteFile(path, []byte("#!/bin/sh\necho host agent reached >&2\nexit 99\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			child.Env = append(child.Env, agent.env+"="+path)
		}
		if out, err := child.CombinedOutput(); err != nil {
			t.Fatalf("harness with planted host agents: %v\n%s", err, out)
		}
		return
	}

	env := baseEnv(t.TempDir())
	if slices.Contains(filepath.SplitList(envValue(env, "PATH")), hostBin) {
		t.Error("harness PATH retains the planted host agent directory")
	}
	for _, agent := range required {
		t.Run(agent.binary, func(t *testing.T) {
			want := filepath.Join(hermeticShimDir, agent.binary)
			// Direct resolver calls and subprocesses using os.Environ do not
			// pass through baseEnv. Enforce the boundary on that path too.
			if got := agent.resolve(); got != want {
				t.Errorf("inherited %s resolves to %q, want fake %q", agent.binary, got, want)
			}
			if got := envValue(env, agent.env); got != want {
				t.Errorf("%s = %q, want fake %q", agent.env, got, want)
			}
			probe := exec.CommandContext(t.Context(), "/bin/sh", "-c", `
resolved=$(command -v "$1") || exit 1
printf '%s\n' "$resolved"
[ "$resolved" = "$2" ] && "$resolved" --version
`, "agent-canary", agent.binary, want)
			probe.Env = env
			wantOutput := want + "\n" + agent.binary + " 0.0.0-e2e-stub\n"
			if out, err := probe.CombinedOutput(); err != nil || string(out) != wantOutput {
				t.Errorf("shell probe of %s returned %q (%v), want %q", agent.binary, out, err, wantOutput)
			}
		})
	}
}
