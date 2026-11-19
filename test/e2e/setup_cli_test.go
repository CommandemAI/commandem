//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `setup cli` links the embedded CLI onto PATH. Hermetic: --dir, --source and
// COMMANDEM_LOGIN_PATH keep every write inside the test's temp tree.
func TestSetupCLIInstallStatusUninstall(t *testing.T) {
	c := newCLI(t)
	src := filepath.Join(c.home, "Commandem.app", "Contents", "Helpers", "commandem")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, src, "#!/bin/sh\n")
	if err := os.Chmod(src, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(c.home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_LOGIN_PATH=" + bin + ":/usr/bin"}

	type cliJSON struct {
		CLI struct {
			State  string `json:"state"`
			Path   string `json:"path"`
			Action string `json:"action"`
		} `json:"cli"`
	}
	get := func(args ...string) (cliJSON, string, int) {
		out, stderr, code := c.runEnv(env, append([]string{"setup", "cli", "--dir", bin, "--json"}, args...)...)
		var v cliJSON
		if code == 0 {
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Fatalf("bad json %q: %v", out, err)
			}
		}
		return v, stderr, code
	}

	if v, _, code := get("--status"); code != 0 || v.CLI.State != "not_installed" {
		t.Fatalf("status before: %+v %d", v, code)
	}
	if v, e, code := get("--install", "--source", src); code != 0 || v.CLI.Action != "installed" {
		t.Fatalf("install: %+v %d %s", v, code, e)
	}
	if d, err := os.Readlink(filepath.Join(bin, "commandem")); err != nil || d != src {
		t.Fatalf("link: %q %v", d, err)
	}
	if v, _, _ := get("--status"); v.CLI.State != "installed" {
		t.Fatalf("status after: %+v", v)
	}
	if _, _, code := get("--uninstall"); code != 0 {
		t.Fatal("uninstall failed")
	}
	if _, err := os.Lstat(filepath.Join(bin, "commandem")); err == nil {
		t.Fatal("link still present")
	}

	// A user's own binary is never overwritten.
	own := filepath.Join(bin, "commandem")
	writeF(t, own, "mine")
	_, stderr, code := get("--install", "--source", src)
	if code == 0 || !strings.Contains(stderr, "leaving it alone") {
		t.Fatalf("overwrote or silent: %d %q", code, stderr)
	}
	if b, _ := os.ReadFile(own); string(b) != "mine" {
		t.Fatal("user file changed")
	}
}
