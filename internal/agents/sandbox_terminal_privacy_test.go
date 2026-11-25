package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAgentSandboxTerminalReadRules(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec is macOS-only")
	}
	for _, mode := range []string{"write", "loopback", "full"} {
		t.Run(mode, func(t *testing.T) {
			project := t.TempDir()
			state, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(t.TempDir(), "support")
			if err := os.Symlink(state, alias); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_SUPPORT_DIR", alias)
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			ctx := t.Context()
			switch mode {
			case "write":
				ctx = WithWriteConfinement(ctx)
			case "loopback":
				t.Setenv("COMMANDEM_EGRESS_SANDBOX", "1")
			case "full":
				t.Setenv("COMMANDEM_EGRESS_SANDBOX", "1")
				ctx = WithWriteConfinement(ctx, project)
			}
			_, args, _, closeFn, err := setupEgressSandbox(ctx, "/bin/cat", nil, project)
			if err != nil {
				t.Fatal(err)
			}
			defer closeFn()
			for _, leaf := range []string{"terminal-sessions", "terminal-evidence", "terminal-scrollback",
				"terminal-access.jsonl", "terminal-share.json", "terminal-requests", "terminal-commands.json"} {
				dir := filepath.Join(state, leaf)
				if !strings.Contains(args[1], fmt.Sprintf(`(deny file-read* (subpath %q))`, dir)) {
					t.Errorf("profile is missing the read-deny rule for %s", leaf)
				}
			}
			if t.Failed() {
				return
			}
			for _, fixture := range []string{"terminal-sessions/fixture.marks", "terminal-sessions/fixture.nonce",
				"terminal-evidence/fixture.json", "terminal-scrollback/fixture.txt",
				"terminal-access.jsonl", "terminal-share.json", "terminal-requests/fixture.json",
				"terminal-commands.json", "terminal-sessions/cmterm-hc-fixture/screen.txt",
				"registry-fixture.json", "project.txt"} {
				path := filepath.Join(state, fixture)
				allowed := fixture == "project.txt" || fixture == "registry-fixture.json"
				if fixture == "project.txt" {
					path = filepath.Join(project, fixture)
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("synthetic fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
				out, err := exec.Command("/usr/bin/sandbox-exec", "-p", args[1], "/bin/cat", path).CombinedOutput()
				if allowed && (err != nil || string(out) != "synthetic fixture") {
					t.Errorf("legitimate read %s failed: %v", fixture, err)
				} else if !allowed && (err == nil || !strings.Contains(string(out), "Operation not permitted")) {
					t.Errorf("expected a kernel denial for %s: %v", fixture, err)
				}
			}
		})
	}
}
