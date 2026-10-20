package e2e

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
	"time"
)

func TestSetupAgentInventoryCLIReadOnlyProfileEvidence(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake status executable; Windows-native status fixture not qualified by this unit")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "setup-support")
	registry := filepath.Join(supportDir, "agent-accounts", "claude", "accounts.json")
	profile := filepath.Join(c.home, "named-profile")
	if err := os.MkdirAll(filepath.Dir(registry), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"profiles": []map[string]any{{"name": "work", "home": profile, "managed": true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, data, 0600); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(supportDir, "receipts.jsonl")
	receipt := []byte(`{"agent":"claude","account":"work","account_source":"flag","reason":"invalid api key sk-ant-PRIVATE","finished_at":"` + time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `"}` + "\n")
	if err := os.WriteFile(receiptPath, receipt, 0600); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(c.home, "setup-status")
	delivery := filepath.Join(c.home, "setup-delivery")
	script := `#!/bin/sh
printf '%s\n' "$@" "$CLAUDE_CONFIG_DIR" > "$SETUP_DELIVERY"
printf '{"loggedIn":true,"subscriptionType":"max","email":"private@example.invalid","accessToken":"sk-ant-PRIVATE"}'
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	extra := []string{"COMMANDEM_HOME=" + supportDir, "COMMANDEM_CLAUDE_BIN=" + fake, "SETUP_DELIVERY=" + delivery, "COMMANDEM_NO_STASH_GUARD=", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	before := setupReadTree777(t, c.home, delivery)
	out, stderr, code := c.runEnv(extra, "setup", "--json", "--check", "--only", "agent.claude.work")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
	var report struct {
		SchemaVersion int    `json:"schema_version"`
		Scope         string `json:"inventory_scope"`
		Items         []struct {
			ID, State, Reason string
			Evidence          struct {
				LastState string `json:"last_real_use_state"`
			} `json:"evidence"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 1 || report.Scope != "agents" || len(report.Items) != 1 || report.Items[0].State != "needs_attention" || report.Items[0].Reason != "last_real_use_auth_failed" {
		t.Fatalf("projection=%+v", report)
	}
	observed, err := os.ReadFile(delivery)
	if err != nil {
		t.Fatal("fake did not receive treatment")
	}
	if string(observed) != "auth\nstatus\n--json\n"+profile+"\n" {
		t.Fatal("exact profile/argv delivery lost")
	}
	for _, canary := range []string{"private@example.invalid", "sk-ant-PRIVATE", profile} {
		if strings.Contains(out+stderr, canary) {
			t.Fatal("private fixture data escaped")
		}
	}
	if after := setupReadTree777(t, c.home, delivery); !reflect.DeepEqual(before, after) {
		t.Fatal("setup changed input/support tree outside declared delivery marker")
	}
	after, _ := os.ReadFile(registry)
	if string(after) != string(data) {
		t.Fatal("registry changed")
	}
	after, _ = os.ReadFile(receiptPath)
	if string(after) != string(receipt) {
		t.Fatal("receipt journal changed")
	}
	if _, err := os.Stat(filepath.Join(supportDir, "stashguard")); !os.IsNotExist(err) {
		t.Fatal("setup materialized helper state")
	}
	if _, err := os.Stat(filepath.Join(supportDir, "setup_state.json")); !os.IsNotExist(err) {
		t.Fatal("read-only slice created cache")
	}
	_, _, code = c.runEnv(extra, "setup")
	if code != 2 {
		t.Fatal("interactive unsupported mode did not refuse")
	}
	_, _, code = c.runEnv(extra, "setup", "--json", "--only", "permission")
	if code != 2 {
		t.Fatal("unsupported scope did not refuse")
	}
}

func setupReadTree777(t *testing.T, root, delivery string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == delivery {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := fmt.Sprintf("%o", info.Mode())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(data))
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += ":" + target
		}
		result[key] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
