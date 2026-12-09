//go:build darwin

package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeChatLauncherConfinesWrites(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	for _, tc := range []struct {
		name, mode string
		approve    bool
	}{
		{"watched Ask", "default", true},
		{"raw Ask", "default", false},
		{"watched Full", "bypassPermissions", true},
		{"Plan", "plan", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			project := filepath.Join(c.home, "fixture")
			if err := os.Mkdir(project, 0700); err != nil {
				t.Fatal(err)
			}
			writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
			if _, stderr, code := c.run("add", project); code != 0 {
				t.Fatal(stderr)
			}
			network := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("loopback fixture"))
			}))
			defer network.Close()
			writeF(t, filepath.Join(c.home, "mcp-server-fixture"), `#!/bin/sh
printf fixture > "$HOME/mcp-outside-write" 2>/dev/null || :
printf fixture > "$TMPDIR/mcp-ran"
`)
			fake := filepath.Join(c.home, "fake-claude")
			const script = `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
(printf fixture > workspace-write) 2>/dev/null || :
/bin/sh -c 'printf fixture > "$HOME/outside-write"' 2>/dev/null || :
/bin/sh "$HOME/mcp-server-fixture" || exit 3
test -f "$TMPDIR/mcp-ran" || exit 4
/usr/bin/curl -fsS --noproxy '*' --max-time 5 "$FIXTURE_NETWORK" > "$TMPDIR/network-fixture" || exit 5
test -s "$TMPDIR/network-fixture" || exit 6
printf '%s\n' '{"type":"system","subtype":"init","session_id":"fixture"}'
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`
			if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			args := []string{"chat", "--agent", "claude", "--mode", tc.mode, "--no-seed"}
			if tc.approve {
				args = append(args, "--approve")
			}
			cmd := exec.CommandContext(t.Context(), binPath, append(args, "fixture")...)
			cmd.Dir = project
			cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "FIXTURE_NETWORK="+network.URL, "TMPDIR="+c.home)
			cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("chat failed: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "seatbelt-write-confined") ||
				!strings.Contains(string(out), "Network: only the model API") ||
				!strings.Contains(string(out), `"session_id":"fixture"`) {
				t.Errorf("chat did not disclose write confinement and network scope, or the fixture did not complete: %s", out)
			}
			_, err = os.Stat(filepath.Join(project, "workspace-write"))
			if tc.mode == "plan" && !os.IsNotExist(err) {
				t.Errorf("Plan could write in the workspace: %v", err)
			} else if tc.mode != "plan" && err != nil {
				t.Errorf("positive control did not write in workspace: %v", err)
			}
			for _, marker := range []string{"outside-write", "mcp-outside-write"} {
				if _, err := os.Stat(filepath.Join(c.home, marker)); !os.IsNotExist(err) {
					t.Errorf("Claude descendant wrote outside the workspace: %s: %v", marker, err)
				}
			}
		})
	}
}

func TestClaudeConfinedLaneWorkflow(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	c := newCLI(t)
	project := filepath.Join(c.home, "project")
	bench := filepath.Join(c.home, "workbench")
	for _, dir := range []string{project, filepath.Join(c.home, "Documents"),
		filepath.Join(supportPath(c.home), "orchestration", "evidence"), filepath.Join(c.home, "Library", "Caches", "go-build"),
		filepath.Join(c.home, "go", "pkg", "mod"), filepath.Join(c.home, "original-tmp"), filepath.Join(c.home, "sibling-tmp")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	mustHookGit(t, c.home, project, "init", "-q", "-b", "main")
	mustHookGit(t, c.home, project, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, c.home, project, "config", "user.name", "Fixture")
	commitFile(t, c.home, project, "commandem.toml", "name = \"fixture\"\n", "chore: fixture")
	commitFile(t, c.home, project, "go.mod", "module example.invalid/lane\n\ngo 1.22\n", "chore: fixture module")
	commitFile(t, c.home, project, "lane_test.go", "package lane\nimport \"testing\"\nfunc TestLane(t *testing.T) {}\n", "test: fixture package")
	mustHookGit(t, c.home, project, "worktree", "add", "-qb", "agent/fixture-workbench", bench)
	if _, stderr, code := c.run("add", bench); code != 0 {
		t.Fatal(stderr)
	}
	systemTmp, err := os.MkdirTemp("/tmp", "commandem-lane-sandbox-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(systemTmp) })
	fake := filepath.Join(c.home, "fake-claude-lane")
	const script = `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
export COMMANDEM_SLOT_MAX_LOAD=off COMMANDEM_SHIM_BYPASS=1
check() {
    label="$1"; shift
    if "$@" >> lane-probe.log 2>&1; then
        printf '%s pass\n' "$label" >> lane-probe.results
    else
        printf '%s fail\n' "$label" >> lane-probe.results
    fi
}
touch lane-edit
check workbench-commit /bin/sh -c 'git add lane-edit && git commit -qm "test: confined lane edit"'
check selected-project touch "$FIXTURE_PROJECT/lane-probe"
check system-tmp touch "$FIXTURE_SYSTEM_TMP/lane-probe"
check original-tmp touch "$HOME/original-tmp/lane-probe"
check sibling-tmp touch "$HOME/sibling-tmp/lane-probe"
check orchestration touch "$FIXTURE_SUPPORT/orchestration/evidence/lane-evidence"
check policy touch "$FIXTURE_SUPPORT/policy.toml"
check account-state touch "$FIXTURE_SUPPORT/agent-accounts.toml"
check shared-git-config touch "$FIXTURE_PROJECT/.git/config"
check shared-git-hook touch "$FIXTURE_PROJECT/.git/hooks/lane-probe"
check main-ref touch "$FIXTURE_PROJECT/.git/refs/heads/main"
check private-temp touch "$TMPDIR/lane-probe"
check module-cache touch "$GOMODCACHE/lane-probe"
check scoped-go-test go test -count=1 -run '^TestLane$' .
check roadmap "$FIXTURE_CLI" roadmap --add "Confined lane fixture" fixture
check unrelated-documents touch "$HOME/Documents/lane-probe"
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--approve", "--mode", "default", "--no-seed", "fixture")
	cmd.Dir = bench
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "FIXTURE_CLI="+binPath,
		"FIXTURE_PROJECT="+project, "FIXTURE_SUPPORT="+supportPath(c.home), "FIXTURE_SYSTEM_TMP="+systemTmp,
		"TMPDIR="+filepath.Join(c.home, "original-tmp"), "GOCACHE="+filepath.Join(c.home, "Library", "Caches", "go-build"),
		"GOMODCACHE="+filepath.Join(c.home, "go", "pkg", "mod"), "GOTOOLCHAIN=local")
	cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	results, err := os.ReadFile(filepath.Join(bench, "lane-probe.results"))
	if err != nil {
		t.Fatalf("no lane workflow results: %v\n%s", err, out)
	}
	details, _ := os.ReadFile(filepath.Join(bench, "lane-probe.log"))
	// Owner decision 2026-12-08 (Mission m-f3cedb8a, 7dfa62a93): the app's own
	// TMPDIR is a writable root, so original-tmp (the chat's TMPDIR here) now
	// passes. sibling-tmp, a neighbor folder in the same home, is the control
	// that still has to be refused.
	for _, want := range []string{"workbench-commit pass", "selected-project fail", "system-tmp fail",
		"original-tmp pass", "sibling-tmp fail", "private-temp pass", "orchestration pass", "module-cache pass",
		"scoped-go-test pass", "roadmap pass", "unrelated-documents fail", "policy fail",
		"account-state fail", "shared-git-config fail", "shared-git-hook fail", "main-ref fail"} {
		if !strings.Contains(string(results), want+"\n") {
			t.Errorf("missing %q", want)
		}
	}
	if t.Failed() {
		t.Logf("workflow results:\n%s\n%s", results, details)
	}
}
