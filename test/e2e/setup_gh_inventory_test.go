package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

func TestSetupGHInventoryBinary(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake free-status executable; Windows native probe not qualified")
	}
	c := newCLI(t)
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	home := c.home
	support := filepath.Join(home, "commandem")
	config := filepath.Join(home, "gh-config")
	receipt := filepath.Join(t.TempDir(), "delivery")
	for _, dir := range []string{support, config, filepath.Join(support, "agent-accounts", "claude")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(support, "agent-accounts", "claude", "accounts.json"), []byte("poisoned registry must not be read"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "hosts.yml"), []byte("private fixture only"), 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
printf '%s\n' "$@" "$HOME" "$GH_CONFIG_DIR" > "$GH_DELIVERY"
printf '%s' "$GH_OUTPUT"
printf 'SYNTHETIC-STDERR-CANARY' >&2
exit "${GH_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	base := []string{"PATH=" + bin, "COMMANDEM_HOME=" + support, "GH_CONFIG_DIR=" + config, "GH_DELIVERY=" + receipt, "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	before := setupReadTree777(t, home, "")
	for _, tc := range []struct {
		name, input, exit, state, reason string
		checkCode                        int
	}{
		{"healthy", `{"hosts":{"private-host.invalid":[{"active":true,"host":"private-host.invalid","state":"success","login":"private@example.invalid","token":"ghp-SYNTHETIC-CANARY"}]}}`, "0", "ok", "gh_active_status_success", 0},
		{"empty", `{"hosts":{}}`, "0", "needs_setup", "gh_no_configured_hosts", 1},
		{"active_error", `{"hosts":{"x":[{"active":true,"host":"x","state":"error"}]}}`, "0", "unknown", "gh_active_status_error", 1},
		{"invalid", `{"hosts":null}`, "0", "unknown", "gh_status_invalid", 1},
		{"failed_healthy", `{"hosts":{"x":[{"active":true,"host":"x","state":"success"}]}}`, "7", "unknown", "gh_probe_failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra := append(append([]string{}, base...), "GH_OUTPUT="+tc.input, "GH_EXIT="+tc.exit)
			out, stderr, code := c.runEnv(extra, "setup", "--json", "--check", "--only", "gh")
			if code != tc.checkCode {
				t.Fatalf("scoped feature absent or wrong check: code=%d want%d stderr=%s", code, tc.checkCode, stderr)
			}
			var report setupstate.InventoryReport
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err)
			}
			if report.InventoryScope != "forge.github" || len(report.Items) != 1 || report.Items[0].ID != "forge.github" || report.Items[0].State != tc.state || report.Items[0].Reason != tc.reason {
				t.Fatalf("wrong scoped evidence=%+v", report)
			}
			raw, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal("instrument invalid: fake never started")
			}
			if string(raw) != "auth\nstatus\n--json\nhosts\n--active\n"+home+"\n"+config+"\n" {
				t.Fatal("wrong argv/environment")
			}
			for _, canary := range []string{"private-host.invalid", "private@example.invalid", "SYNTHETIC", home, config} {
				if strings.Contains(out+stderr, canary) {
					t.Fatal("private native evidence escaped")
				}
			}
			if !reflect.DeepEqual(before, setupReadTree777(t, home, "")) {
				t.Fatal("private tree changed")
			}
		})
	}
}
