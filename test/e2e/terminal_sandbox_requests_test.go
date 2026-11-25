package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// runDetachedLoopback runs the binary, detached from this test's process tree,
// under the loopback-only seatbelt profile with the agent read-denials for the
// protected terminal stores (what a sandboxed agent launch applies).
func (c *cli) runDetachedLoopback(args ...string) (string, string, int) {
	c.t.Helper()
	var deny []string
	for _, leaf := range []string{"terminal-sessions", "terminal-evidence", "terminal-scrollback",
		"terminal-share.json", "terminal-access.jsonl", "terminal-requests"} {
		deny = append(deny, supportPath(c.home, leaf))
	}
	name, wrapped, ok := sandbox.WrapLoopbackOnly(binPath, args, deny...)
	if !ok {
		c.t.Skip("sandbox-exec is not available")
	}
	dir := c.t.TempDir()
	script := `( "$@" >"$D/out" 2>"$D/err" </dev/null; echo $? >"$D/code.tmp"; mv "$D/code.tmp" "$D/code" ) &`
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "sh", name}, wrapped...)...)
	cmd.Env = append(baseEnv(c.home), "D="+dir)
	if err := cmd.Run(); err != nil {
		c.t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(filepath.Join(dir, "code")); err == nil {
			out, _ := os.ReadFile(filepath.Join(dir, "out"))
			errb, _ := os.ReadFile(filepath.Join(dir, "err"))
			code := 0
			for _, ch := range strings.TrimSpace(string(raw)) {
				code = code*10 + int(ch-'0')
			}
			return string(out), string(errb), code
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.t.Fatalf("sandboxed %v never finished", args)
	return "", "", 0
}

// Each verb, run from inside the sandbox, names the sandbox. The same call
// outside reports the ordinary condition, so the reason is not a generic
// failure. Inline `check` without a tab has no protected dependency.
func TestTerminalVerbsNameTheSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS seatbelt")
	}
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	tab := strings.Repeat("a", 24)
	sessions := supportPath(c.home, "terminal-sessions")
	requests := supportPath(c.home, "terminal-requests")
	for _, d := range []string{sessions, requests} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sessions, tab+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	rid := "tr-" + strings.Repeat("f", 24)
	now := time.Now().UTC()
	body := `{"schema_version":1,"id":"` + rid + `","kind":"run","project":"app","working_directory":"/tmp","label":"x","text":"ls","enter":false,` +
		`"requester":{"agent":"","lane":"","chat_project":"","proxy_pid":0,"proxy_lstart":"","verified":false},"access_mode":"none",` +
		`"policy":{"verdict":"allow"},"created_at":"` + now.Format(time.RFC3339) + `","expires_at":"` + now.Add(time.Minute).Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(requests, rid+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name         string
		args         []string
		wantOutside  string
		wantInside   string
		insideOKExit bool
	}{
		{"check --tab", []string{"terminal", "check", "app", "--tab", tab, "--json", "--", "ls"}, `"tab_gone"`, `"sandboxed"`, true},
		{"check --request", []string{"terminal", "check", "app", "--request", rid, "--json"}, `"action": "run"`, `"sandboxed"`, true},
		{"type", []string{"terminal", "type", "app", "--tab", tab, "--no-wait", "--", "yes"}, "(tab_gone)", "(sandboxed)", false},
		{"run", []string{"terminal", "run", "app", "--label", "x", "--dry-run", "--", "npm run dev"}, "", "(sandboxed)", false},
	}
	for _, tc := range cases {
		// Inside first: the unsandboxed call below may quarantine the stub
		// holder record, and the sandbox must see it exist.
		out, errOut, code := c.runDetachedLoopback(tc.args...)
		if all := out + errOut; !strings.Contains(all, tc.wantInside) || (code == 0) != tc.insideOKExit {
			t.Errorf("%s inside: code=%d out=%q err=%q", tc.name, code, out, errOut)
		}
		out, errOut, code = c.runDetached(nil, tc.args...)
		if all := out + errOut; !strings.Contains(all, tc.wantOutside) || strings.Contains(all, "sandboxed") {
			t.Errorf("%s outside: code=%d out=%q err=%q", tc.name, code, out, errOut)
		}
	}
	out, errOut, code := c.runDetachedLoopback("terminal", "check", "app", "--json", "--", "go test ./...")
	if code != 0 || !strings.Contains(out, `"action": "paste"`) || strings.Contains(out+errOut, "sandboxed") {
		t.Errorf("tabless check inside: code=%d out=%q err=%q", code, out, errOut)
	}
}
