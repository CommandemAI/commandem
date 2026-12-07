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
				!strings.Contains(string(out), "Network egress is not confined") ||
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
