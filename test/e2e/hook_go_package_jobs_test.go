package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Read the real configured entry, including the old inline command. A missing
// future wrapper must never masquerade as the default-cap RED instrument.
func pushJobsEntry(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".pre-commit-config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Repos []struct {
			Hooks []struct {
				ID    string `yaml:"id"`
				Entry string `yaml:"entry"`
			} `yaml:"hooks"`
		} `yaml:"repos"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	var entries []string
	for _, repo := range config.Repos {
		for _, hook := range repo.Hooks {
			if hook.ID == "go-test-all" {
				entries = append(entries, hook.Entry)
			}
		}
	}
	if len(entries) != 1 || entries[0] == "" {
		t.Fatalf("invalid instrument: expected one actual go-test-all entry, got %q", entries)
	}
	return root, entries[0]
}

type pushJobsFixture struct {
	home, work, bin, argv, pins, goflags, listing, entry string
}

// The owned module the fake Go lists: the two whole-serial packages, a package
// defining one serial-named test beside an ordinary one, an ordinary package
// and one with no tests. Order is the order `go list ./...` prints.
const pushJobsModule = "example.com/owned"

var pushJobsPackages = []struct{ rel, source string }{
	{"internal/shellinteg", "func TestLaunch(t *testing.T) {}\n"},
	{"internal/terminals", "func TestHolder(t *testing.T) {}\n"},
	{"mixed", "func TestTerminalOwnedHolder(t *testing.T) {}\nfunc TestOrdinary(t *testing.T) {}\n"},
	{"notests", ""},
	{"plain", "func TestPlain(t *testing.T) {}\n// func TestTerminalInAComment(t *testing.T) {}\n"},
}

func pushJobsNewFixture(t *testing.T) pushJobsFixture {
	t.Helper()
	root, entry := pushJobsEntry(t)
	home := t.TempDir()
	f := pushJobsFixture{home: home, work: filepath.Join(home, "work"),
		bin: filepath.Join(home, "bin"), argv: filepath.Join(home, "go-argv"),
		pins: filepath.Join(home, "go-git-pins"), goflags: filepath.Join(home, "go-flags"),
		listing: filepath.Join(home, "go-list"), entry: entry}
	for _, dir := range []string{f.work, f.bin} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Copy only dependencies that exist in the current source. The baseline
	// entry is inline and therefore needs neither of these planned new files.
	for _, rel := range []string{"scripts/go_package_jobs.py", "scripts/git-hooks/go-test-capped.sh"} {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(f.work, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	var listing strings.Builder
	for _, p := range pushJobsPackages {
		dir := filepath.Join(f.work, p.rel)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		listing.WriteString(pushJobsModule + "/" + p.rel + "\t" + dir)
		if p.source != "" {
			if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte("package x\n\nimport \"testing\"\n\n"+p.source), 0600); err != nil {
				t.Fatal(err)
			}
			listing.WriteString("\tx_test.go")
		}
		listing.WriteString("\n")
	}
	if err := os.WriteFile(f.listing, []byte(listing.String()), 0600); err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
if [ "${1:-}" = list ]; then
  if [ "${2:-}" = -m ]; then printf '%s\n' "` + pushJobsModule + `"; else cat "$COMMANDEM_HOOK_GO_LISTING"; fi
  exit 0
fi
if [ "${1:-}" = env ]; then
  case "${2:-}" in
    GOCACHE) printf '%s\n' "${GOCACHE:-$HOME/go-cache}" ;;
    GOMODCACHE) printf '%s\n' "${GOMODCACHE:-$HOME/go-mod-cache}" ;;
    GOPATH) printf '%s\n' "${GOPATH:-$HOME/go-path}" ;;
    *) exit 91 ;;
  esac
  exit 0
fi
{ printf '%s\n' "$@"; printf '%s\n' '<end>'; } >> "$COMMANDEM_HOOK_GO_ARGV"
printf 'GIT_DIR=%s\nGIT_WORK_TREE=%s\nGIT_INDEX_FILE=%s\nGIT_OBJECT_DIRECTORY=%s\nGIT_COMMON_DIR=%s\nGIT_PREFIX=%s\n' "${GIT_DIR+x}" "${GIT_WORK_TREE+x}" "${GIT_INDEX_FILE+x}" "${GIT_OBJECT_DIRECTORY+x}" "${GIT_COMMON_DIR+x}" "${GIT_PREFIX+x}" > "$COMMANDEM_HOOK_GO_PINS"
printf '%s' "${GOFLAGS-}" > "$COMMANDEM_HOOK_GO_FLAGS"
if [ "${COMMANDEM_HOOK_GO_EXIT:-0}" != 0 ]; then
  printf 'owned fake go failure %s\n' "$COMMANDEM_HOOK_GO_EXIT" >&2
fi
exit "${COMMANDEM_HOOK_GO_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(f.bin, "go"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f pushJobsFixture) environment(extra ...string) []string {
	return append([]string{"HOME=" + f.home,
		"PATH=" + f.bin + ":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"GIT_CONFIG_NOSYSTEM=1", "GH_TELEMETRY=0",
		"COMMANDEM_HOOK_GO_ARGV=" + f.argv, "COMMANDEM_HOOK_GO_PINS=" + f.pins,
		"COMMANDEM_HOOK_GO_FLAGS=" + f.goflags, "COMMANDEM_HOOK_GO_LISTING=" + f.listing}, extra...)
}

func (f pushJobsFixture) run(t *testing.T, extra ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("/bin/bash", "-c", f.entry)
	cmd.Dir = f.work
	cmd.Env = f.environment(extra...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	}
	t.Fatalf("invalid instrument: actual hook entry did not start: %v", err)
	return -1, string(out)
}

func (f pushJobsFixture) requireArgs(t *testing.T, jobs string) {
	t.Helper()
	raw, err := os.ReadFile(f.argv)
	if err != nil {
		t.Fatalf("invalid instrument: actual fake Go received no invocation: %v", err)
	}
	var got [][]string
	for _, call := range strings.Split(strings.TrimSuffix(string(raw), "<end>\n"), "<end>\n") {
		got = append(got, strings.Split(strings.TrimSuffix(call, "\n"), "\n"))
	}
	// The serial step owns exactly what the parallel step leaves out: the
	// whole terminal packages, and the serial-named tests of mixed packages.
	const serial = "^(TestTerminal|TestMCPTerminal|TestSaveSkips)"
	pkg := func(rel string) string { return pushJobsModule + "/" + rel }
	want := [][]string{
		{"test", "-p", jobs, "-timeout", "30m", "-skip", serial, pkg("mixed"), pkg("notests"), pkg("plain")},
		{"test", "-p", "1", "-timeout", "30m", pkg("internal/shellinteg"), pkg("internal/terminals")},
		{"test", "-p", "1", "-timeout", "30m", "-run", serial, pkg("mixed")},
	}
	t.Logf("OWNED_GO_ARGV %q", got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("actual go-test-all argv = %q, want %q", got, want)
	}
}

func TestHookGoPackageJobsDefaultCapAndGitScrub(t *testing.T) {
	f := pushJobsNewFixture(t)
	var poisoned []string
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX"} {
		poisoned = append(poisoned, name+"=owned-fixture-pin")
	}
	if code, out := f.run(t, poisoned...); code != 0 {
		t.Fatalf("actual entry failed (%d): %s", code, out)
	}
	f.requireArgs(t, "4")
	pins, err := os.ReadFile(f.pins)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(pins)), "\n") {
		if !strings.HasSuffix(line, "=") {
			t.Errorf("hook leaked a Git repo pin to the actual fake Go: %s", line)
		}
	}
}

func TestHookGoPackageJobsQuietMachineOverride(t *testing.T) {
	f := pushJobsNewFixture(t)
	if code, out := f.run(t, "COMMANDEM_GO_JOBS=8"); code != 0 {
		t.Fatalf("explicit quiet-machine override refused (%d): %s", code, out)
	}
	f.requireArgs(t, "8")
}

func TestHookGoPackageJobsPreservesLowerGOFLAGSLimit(t *testing.T) {
	f := pushJobsNewFixture(t)
	const flags = "-p=2 -tags=owned_fixture"
	if code, out := f.run(t, "COMMANDEM_GO_JOBS=8", "GOFLAGS="+flags); code != 0 {
		t.Fatalf("lower GOFLAGS cap refused (%d): %s", code, out)
	}
	f.requireArgs(t, "2")
	raw, err := os.ReadFile(f.goflags)
	if err != nil || string(raw) != flags {
		t.Errorf("the original lower GOFLAGS must reach Go unchanged: %q, %v", raw, err)
	}
}

func TestHookGoPackageJobsInvalidZeroRefusesBeforeGo(t *testing.T) {
	f := pushJobsNewFixture(t)
	code, out := f.run(t, "COMMANDEM_GO_JOBS=0")
	if code != 2 || !strings.Contains(out, "COMMANDEM_GO_JOBS") {
		t.Errorf("invalid explicit package jobs must name the setting and exit 2, got %d: %s", code, out)
	}
	if _, err := os.Stat(f.argv); !os.IsNotExist(err) {
		t.Errorf("invalid jobs started Go: %v", err)
	}
}

func TestHookGoPackageJobsGoFailurePropagatesWithoutTestedMemo(t *testing.T) {
	f := pushJobsNewFixture(t)
	if code, out := f.run(t, "COMMANDEM_HOOK_GO_EXIT=17"); code != 17 || !strings.Contains(out, "owned fake go failure 17") {
		t.Fatalf("Go's actual failure must propagate unchanged, got %d: %s", code, out)
	}
	// Drive the real pre-push hook too: its framework failure must block the
	// local fixture push and must never record that failed tree as tested.
	work := newHookRepo(t, f.home, "owned-capped-hook", "")
	for _, rel := range []string{"scripts/go_package_jobs.py", "scripts/git-hooks/go-test-capped.sh"} {
		data, err := os.ReadFile(filepath.Join(f.work, rel))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(work, "scripts", "git-hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(testedTreeScript(t))
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(work, "scripts", "git-hooks", "tested-tree.sh"), string(data))
	writeF(t, filepath.Join(work, ".pre-commit-config.yaml"), "repos:\n  - repo: local\n    hooks:\n      - id: go-test-all\n        stages: [pre-push]\n")
	entryFile := filepath.Join(f.home, "actual-go-entry.sh")
	writeF(t, entryFile, "#!/bin/bash\n"+f.entry+"\n")
	if err := os.WriteFile(filepath.Join(f.bin, "pre-commit"), []byte("#!/bin/sh\nexec /bin/bash \"$COMMANDEM_HOOK_GO_ENTRY_FILE\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, f.home, work, "add", "-A")
	mustHookGit(t, f.home, work, "commit", "-q", "-m", "chore: own capped-hook fixture")
	cmd := exec.Command("git", "push", "-q", "origin", "main")
	cmd.Dir = work
	cmd.Env = f.environment("COMMANDEM_HOOK_GO_EXIT=17", "COMMANDEM_HOOK_GO_ENTRY_FILE="+entryFile,
		"COMMANDEM_TESTED_TREE_TOOLCHAIN=owned-fixture-toolchain")
	out, pushErr := cmd.CombinedOutput()
	exit, ok := pushErr.(*exec.ExitError)
	if !ok || exit.ExitCode() != 1 || !strings.Contains(string(out), "owned fake go failure "+strconv.Itoa(17)) {
		t.Fatalf("real pre-push must refuse fake Go failure, got %v: %s", pushErr, out)
	}
	memos, err := filepath.Glob(filepath.Join(work, ".git", "commandem-hook", "tested", "go.*"))
	if err != nil || len(memos) != 0 {
		t.Errorf("failed Go suite must not create a tested-tree memo: %v, %v", memos, err)
	}
}
