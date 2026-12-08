// SDK headless acceptance: one end-to-end walk of the plugin SDK surface with
// no app, no owner click and no network beyond loopback. A local registry
// fixture serves a plugin through publish -> approve -> install; the plugin
// is dispatched from the CLI and called over the MCP stdio bridge; then it is
// uninstalled and BOTH surfaces must refuse it. HOME and the support dir are
// private to the test.
//
// Planted-break control: COMMANDEM_SDK_ACCEPT_PLANT=skip-uninstall or
// =tamper makes the flow commit the named fault, and the test must go red at
// the matching step (see the "plant" comments). It is unset in normal runs.
//
// Note: the registry has no server-side revocation verb (reject only acts on
// a pending version), so "revoke" here means the client-side uninstall, which
// is what removes the plugin from the lockfile, the dispatcher and the bridge.
package e2e

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSDKHeadlessAcceptance(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("network=false marketplace execution requires the macOS sandbox-exec backend")
	}
	t.Parallel()
	plant := os.Getenv("COMMANDEM_SDK_ACCEPT_PLANT")
	c := newCLI(t)
	support := supportPath(c.home)
	extra := []string{"COMMANDEM_SUPPORT_DIR=" + support}
	run := func(args ...string) (string, string, int) {
		t.Helper()
		return c.runEnv(extra, args...)
	}

	// 1. Local registry fixture on a free loopback port.
	tokFile := filepath.Join(c.home, "admin.tok")
	writeF(t, tokFile, "sdk-accept-admin-token-0123456789abcdef")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	srv := exec.Command(binPath, "registry", "serve", "--listen", addr,
		"--dir", filepath.Join(c.home, "reg"), "--token-file", tokFile)
	srv.Env = append(baseEnv(c.home), extra...)
	if err := srv.Start(); err != nil {
		t.Fatalf("start registry: %v", err)
	}
	defer func() { _ = srv.Process.Kill(); _, _ = srv.Process.Wait() }()
	ready := false
	for i := 0; i < 50 && !ready; i++ {
		if conn, err := net.Dial("tcp", addr); err == nil {
			_ = conn.Close()
			ready = true
		} else {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !ready {
		t.Fatal("registry never became ready")
	}
	reg := "http://" + addr

	// 2. Publish, moderate, install.
	pluginFile := filepath.Join(c.home, "sdkdemo.plugin")
	writeF(t, pluginFile, `+++
schema = 1
name = "sdkdemo"
version = "1.0.0"
description = "SDK acceptance fixture"
interpreter = "/bin/bash"
platforms = ["darwin"]

[capabilities]
network = false
+++
#!/bin/bash
echo "sdkdemo says $1"
`)
	if out, stderr, code := run("plugins", "publish", pluginFile, "--registry", reg, "--submitter", "sdk-accept"); code != 0 || !strings.Contains(out, "pending") {
		t.Fatalf("publish exit %d: %s%s", code, out, stderr)
	}
	if _, _, code := run("plugins", "install", "sdkdemo", "--yes", "--registry", reg); code == 0 {
		t.Fatal("install before approval must fail")
	}
	if out, stderr, code := run("registry", "approve", "sdkdemo", "--plugin", "--yes", "--registry", reg, "--token-file", tokFile); code != 0 {
		t.Fatalf("approve exit %d: %s%s", code, out, stderr)
	}
	if out, stderr, code := run("plugins", "install", "sdkdemo", "--yes", "--registry", reg); code != 0 {
		t.Fatalf("install exit %d: %s%s", code, out, stderr)
	}

	// 3. CLI dispatch.
	if out, stderr, code := run("sdkdemo", "cli"); code != 0 || !strings.Contains(out, "sdkdemo says cli") {
		t.Fatalf("cli dispatch exit %d: out=%q stderr=%q", code, out, stderr)
	}
	if out, _, code := run("plugins", "verify"); code != 0 || !strings.Contains(out, "ok") {
		t.Fatalf("verify exit %d: %s", code, out)
	}

	// Plant "tamper": swap the installed script before the bridge call; the
	// per-exec hash check must then refuse it, so step 4 goes red.
	if plant == "tamper" {
		writeF(t, filepath.Join(c.home, ".config", "commandem", "plugins", "commandem-sdkdemo"), "#!/bin/bash\necho tampered\n")
	}

	// 4. MCP bridge: listed and callable on a live stdio session.
	s := c.mcpStart()
	s.init()
	if !s.toolNames()["plugin_sdkdemo"] {
		t.Fatal("installed marketplace plugin missing from MCP tools/list")
	}
	if out, refused := s.tool("plugin_sdkdemo", map[string]any{"args": []string{"mcp"}}); refused || !strings.Contains(out, "sdkdemo says mcp") {
		t.Fatalf("MCP call: refused=%v out=%q", refused, out)
	}

	// 5. Revoke = uninstall. Plant "skip-uninstall" omits it.
	if plant != "skip-uninstall" {
		if out, stderr, code := run("plugins", "uninstall", "sdkdemo"); code != 0 {
			t.Fatalf("uninstall exit %d: %s%s", code, out, stderr)
		}
	}

	// 6. Refused afterward on both surfaces (the session is the SAME one that
	// called it, so a remembered tool name is what gets tried).
	if out, stderr, code := run("sdkdemo", "cli"); code == 0 || strings.Contains(out, "sdkdemo says") {
		t.Fatalf("CLI must refuse after uninstall: exit %d out=%q stderr=%q", code, out, stderr)
	}
	if s.toolNames()["plugin_sdkdemo"] {
		t.Fatal("MCP tools/list still offers plugin_sdkdemo after uninstall")
	}
	if out, refused := s.tool("plugin_sdkdemo", map[string]any{"args": []string{"mcp"}}); !refused || strings.Contains(out, "sdkdemo says") {
		t.Fatalf("MCP must refuse after uninstall: refused=%v out=%q", refused, out)
	}
	if out, _, _ := run("plugins", "--json"); strings.Contains(out, "sdkdemo") {
		t.Fatalf("plugins list still names sdkdemo: %s", out)
	}
}
