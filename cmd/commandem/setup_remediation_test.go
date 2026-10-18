package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func setupRemediationTree(t *testing.T, root, witness string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == witness {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := info.Mode().String()
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(data))
		} else if !info.IsDir() {
			return fmt.Errorf("unexpected nonregular fixture entry")
		}
		result[rel] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSetupRemediationCLIPrivateProfileDelivery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX pinned free-status fixture")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"} {
		t.Setenv(name, "")
	}
	work, err := agentaccount.Add("claude", "Work.1")
	if err != nil {
		t.Fatal(err)
	}
	personal, err := agentaccount.Add("claude", "Personal")
	if err != nil {
		t.Fatal(err)
	}
	witness := filepath.Join(home, "status-delivery")
	t.Setenv("SETUP_REMEDIATION_WORK", work.Home)
	t.Setenv("SETUP_REMEDIATION_PERSONAL", personal.Home)
	t.Setenv("SETUP_REMEDIATION_WITNESS", witness)
	bin := filepath.Join(home, "fake-status")
	script := `#!/bin/sh
if [ "$#" != 3 ] || [ "$1" != auth ] || [ "$2" != status ] || [ "$3" != --json ]; then exit 78; fi
case "$CLAUDE_CONFIG_DIR" in
  "$SETUP_REMEDIATION_WORK") printf 'work\n' >> "$SETUP_REMEDIATION_WITNESS"; printf '{"loggedIn":false,"detail":"fixture-auth-secret private@example.invalid"}'; exit 1 ;;
  "$SETUP_REMEDIATION_PERSONAL") printf 'personal\n' >> "$SETUP_REMEDIATION_WITNESS"; printf '{"loggedIn":true,"subscriptionType":"pro"}'; exit 0 ;;
  *) exit 78 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	before := setupRemediationTree(t, home, witness)
	for _, tc := range []struct {
		profile, state, fix string
		code                int
	}{
		{"Work.1", "needs_setup", "commandem account --agent claude login Work.1", 1},
		{"Personal", "ok", "", 0},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "agent.claude."+tc.profile)
			var report struct {
				Items []map[string]any `json:"items"`
			}
			if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Items) != 1 {
				t.Fatalf("INVALID CLI JSON delivery: %v", err)
			}
			item := report.Items[0]
			if code != tc.code || stderr != "" || item["profile"] != tc.profile || item["state"] != tc.state {
				t.Fatalf("INVALID selected profile/probe delivery: code=%d state=%v profile=%v", code, item["state"], item["profile"])
			}
			if strings.Contains(out, "fixture-auth-secret") || strings.Contains(out, "private@example.invalid") || strings.Contains(out, home) {
				t.Fatal("native detail/home canary escaped")
			}
			fix, _ := item["fix"].(string)
			if fix != tc.fix {
				t.Errorf("setup JSON fix=%q, want %q", fix, tc.fix)
			}
		})
	}
	data, err := os.ReadFile(witness)
	if err != nil || string(data) != "work\npersonal\n" {
		t.Fatalf("INVALID actual free-command witness: %q %v", data, err)
	}
	if after := setupRemediationTree(t, home, witness); !reflect.DeepEqual(before, after) {
		t.Fatal("read-only setup changed private fixture tree")
	}
}
