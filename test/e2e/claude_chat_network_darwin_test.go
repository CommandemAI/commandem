//go:build darwin

package e2e

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// internetReachable reports whether this machine can open a direct TCP
// connection to a public address. The direct-egress probes only discriminate
// (confined refuses, unconfined connects) when it can.
func internetReachable() bool {
	conn, err := net.DialTimeout("tcp", "1.1.1.1:80", 3*time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func TestClaudeChatNetworkConfinement(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	if !internetReachable() {
		// Not silent: the direct-egress wall is NOT verified on this machine.
		if os.Getenv("COMMANDEM_REQUIRE_NETWORK_PROBE") == "1" {
			t.Fatal("NOT RUN: no direct internet route, and COMMANDEM_REQUIRE_NETWORK_PROBE=1 requires the direct-egress probe")
		}
		t.Skip("NOT RUN: no direct internet route, so the direct-egress wall is unverified on this machine (set COMMANDEM_REQUIRE_NETWORK_PROBE=1 to fail instead of skip)")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("cannot listen on loopback")
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("fixture")) }))
	server.Listener = listener
	server.Start()
	defer server.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	loopback := "http://127.0.0.1:" + port + "/"

	run := func(t *testing.T, policyFile string) (results, out, audit string) {
		c := newCLI(t)
		project := filepath.Join(c.home, "fixture")
		if err := os.Mkdir(project, 0700); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
		if _, stderr, code := c.run("add", project); code != 0 {
			t.Fatal(stderr)
		}
		if policyFile != "" {
			writeF(t, filepath.Join(supportPath(c.home), "policy.toml"), policyFile)
		}
		_ = os.MkdirAll(filepath.Join(c.home, "original-tmp"), 0700)
		fake := filepath.Join(c.home, "fake-claude")
		writeF(t, fake, `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
code() { /usr/bin/curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@" 2>/dev/null; }

printf 'direct-external %s\n' "$(code --noproxy '*' http://1.1.1.1/)" >> net.results
printf 'direct-loopback %s\n' "$(code --noproxy '*' "$FIXTURE_LOOPBACK")" >> net.results
printf 'proxy-blocked %s\n' "$(code -p -w '%{http_connect}' -x "$HTTPS_PROXY" http://blocked.example.invalid/)" >> net.results
bare="http://${HTTPS_PROXY##*@}"
printf 'proxy-nocred %s\n' "$(code -p -w '%{http_connect}' -x "$bare" "$FIXTURE_LOOPBACK")" >> net.results
printf 'proxy-loopback %s\n' "$(code -p -w '%{http_connect}' -x "$HTTPS_PROXY" "$FIXTURE_LOOPBACK")" >> net.results
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`)
		if err := os.Chmod(fake, 0700); err != nil {
			t.Fatal(err)
		}
		outFile := filepath.Join(project, "net.results")
		cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--mode", "default", "--no-seed", "--approve", "fixture")
		cmd.Dir = project
		cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "TMPDIR="+filepath.Join(c.home, "original-tmp"),
			"FIXTURE_LOOPBACK="+loopback)
		cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("chat failed: %v\n%s", err, b)
		}
		res, _ := os.ReadFile(outFile)
		a, _ := os.ReadFile(filepath.Join(supportPath(c.home), "policy_audit.jsonl"))
		return string(res), string(b), string(a)
	}
	has := func(t *testing.T, results string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(results, w+"\n") {
				t.Errorf("missing %q in:\n%s", w, results)
			}
		}
	}

	t.Run("default is the model API only", func(t *testing.T) {
		results, out, audit := run(t, "")
		has(t, results, "direct-external 000", "direct-loopback 200", "proxy-blocked 403", "proxy-loopback 403", "proxy-nocred 407")
		if !strings.Contains(out, "Network: only the model API") {
			t.Errorf("network posture not disclosed: %s", out)
		}
		if !strings.Contains(audit, `"tool":"claude_chat_network"`) || !strings.Contains(audit, "blocked.example.invalid") {
			t.Errorf("no policy_audit row for the refused host: %s", audit)
		}
	})
	t.Run("allowlist admits an owner host", func(t *testing.T) {
		results, out, _ := run(t, "[claude_sandbox]\nnetwork = \"allowlist\"\nallow_hosts = [\"127.0.0.1\"]\n")
		has(t, results, "direct-external 000", "proxy-blocked 403", "proxy-loopback 200", "proxy-nocred 407")
		if !strings.Contains(out, "127.0.0.1") {
			t.Errorf("allow list not disclosed: %s", out)
		}
	})
	t.Run("open restores unconfined egress", func(t *testing.T) {
		results, out, _ := run(t, "[claude_sandbox]\nnetwork = \"open\"\n")
		has(t, results, "direct-loopback 200")
		if strings.Contains(results, "direct-external 000") {
			t.Errorf("open network still blocked direct egress:\n%s", results)
		}
		if !strings.Contains(out, "Network egress is not confined") {
			t.Errorf("open network not disclosed: %s", out)
		}
	})
}
