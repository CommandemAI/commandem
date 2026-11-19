package main

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/setupstate"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func setupHealthCodexFixture777(t *testing.T, body string) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake native-status executable; Windows-native fixture not qualified")
	}
	home := t.TempDir()
	supportDir := filepath.Join(home, "commandem")
	bin := filepath.Join(home, "codex-status")
	marker := filepath.Join(home, "delivery")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("CODEX_HOME", filepath.Join(home, "selected-codex"))
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	t.Setenv("COMMANDEM_NO_ROADMAP_AUTOSYNC", "1")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" \"$CODEX_HOME\" > '"+marker+"'\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	return supportDir, marker
}

func TestSetupHealthCodexRejectsSubstringStatus(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		healthy    bool
	}{
		{"healthy", "Logged in using ChatGPT", true},
		{"negated", "Not logged in", false},
		{"prefixed", "unexpected Logged in using ChatGPT", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, marker := setupHealthCodexFixture777(t, "printf '%s\\n' '"+tc.text+"'")
			got := codexLoggedIn()
			if got != tc.healthy {
				t.Errorf("doctor readiness=%v; wanted healthy=%v", got, tc.healthy)
			}
			note := codexAuthNote(context.Background())
			if (note == "") != tc.healthy {
				t.Errorf("clis healthy=%v; wanted healthy=%v", note == "", tc.healthy)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("INVALID fake status never received treatment")
			}
		})
	}
}

func TestSetupHealthCodexFailureIsUnconfirmed(t *testing.T) {
	_, marker := setupHealthCodexFixture777(t, "printf '%s\\n' 'synthetic private status failure'; exit 7")
	note := codexAuthNote(context.Background())
	if !strings.Contains(note, "unconfirmed") || strings.Contains(note, "not logged in") || strings.Contains(note, "synthetic private status failure") {
		t.Errorf("failed status was not honestly unconfirmed: %q", note)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INVALID fake status never received treatment")
	}
}

func TestSetupHealthCodexTimeoutIsUnconfirmed(t *testing.T) {
	_, marker := setupHealthCodexFixture777(t, "exec /bin/sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	note := codexAuthNote(ctx)
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INVALID timeout fake never received treatment")
	}
	if !strings.Contains(note, "unconfirmed") || strings.Contains(note, "not logged in") {
		t.Errorf("timeout became definite signout: %q", note)
	}
}

func TestSetupHealthCodexReadDoesNotWriteGuard(t *testing.T) {
	supportDir, marker := setupHealthCodexFixture777(t, "printf '%s\\n' 'Logged in using ChatGPT'")
	if note := codexAuthNote(context.Background()); note != "" {
		t.Fatalf("healthy opposite failed: %q", note)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INVALID fake status never received treatment")
	}
	if _, err := os.Stat(supportDir); !os.IsNotExist(err) {
		t.Error("read-only Codex health created support/guard state")
	}
}

// New aggregate/projection controls complement the unchanged-source REDs above;
// their absent predecessor is not labeled a product regression.
func TestSetupHealthDefaultCodexAndOptionalSummary(t *testing.T) {
	_, _ = setupHealthCodexFixture777(t, "printf '%s\\n' 'Logged in using ChatGPT'")
	report := setupstate.InventoryReport{SchemaVersion: 1, InventoryScope: "agents", Items: []setupstate.AgentItem{
		{Kind: "agent", Vendor: "codex", Profile: "default", State: "unknown", Reason: "probe_timeout"},
		{Kind: "agent", Vendor: "codex", Profile: "work", State: "ok"},
	}}
	if setupDefaultCodexReady(report, nil) {
		t.Fatal("other profile certified default")
	}
	t.Setenv("OPENAI_API_KEY", "")
	got := openaiDepCheckWithSetup(report, nil)
	if got.Status != depWarn || !strings.Contains(got.Detail, "unconfirmed") || !strings.Contains(got.Detail, "OPENAI_API_KEY") {
		t.Fatal("unknown/default HTTP distinction lost")
	}
	t.Setenv("OPENAI_API_KEY", "fixture-no-network")
	got = openaiDepCheckWithSetup(report, nil)
	if got.Status != depOK {
		t.Fatal("independent API-key path changed")
	}
	summary := setupAgentAccountsDependency(report, nil)
	if summary.Required || summary.Status == depMissing || summary.Status != depWarn {
		t.Fatal("unused or unknown profile became hard dependency")
	}
	report.Items[0].State = "not_used"
	summary = setupAgentAccountsDependency(report, nil)
	if summary.Required || summary.Status != depOK {
		t.Fatal("not-used profile became a requirement")
	}
	report.SchemaVersion = 999
	if setupDefaultCodexReady(report, nil) || setupAgentAccountsDependency(report, nil).Status == depOK {
		t.Fatal("future report admitted")
	}
}

func TestSetupHealthCodexLastUseProjectionAndNoReprobe(t *testing.T) {
	_, marker := setupHealthCodexFixture777(t, "printf '%s\\n' 'Logged in using ChatGPT'")
	report := setupstate.InventoryReport{SchemaVersion: 1, InventoryScope: "agents", Items: []setupstate.AgentItem{
		{Kind: "agent", Vendor: "codex", Profile: "default", State: "needs_attention", Reason: "last_real_use_auth_failed"},
		{Kind: "agent", Vendor: "codex", Profile: "work", State: "ok"},
	}}
	note := setupCodexAuthNote(report, nil)
	if !strings.Contains(note, "default: last real use failed authentication") || strings.Contains(note, "work:") {
		t.Fatal("profile evidence was flattened or crossed")
	}
	_ = setupAgentAccountsDependency(report, nil)
	t.Setenv("OPENAI_API_KEY", "")
	_ = openaiDepCheckWithSetup(report, nil)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("a supplied projection re-ran status child")
	}
	report.Items[0].State = "unknown"
	report.Items[0].Reason = "synthetic-private@example.invalid"
	if strings.Contains(setupCodexAuthNote(report, nil), "synthetic-private") {
		t.Fatal("unrecognized reason escaped projection")
	}
	report.Items = nil
	if setupCodexAuthNote(report, nil) == "" {
		t.Fatal("missing observations became healthy")
	}
}

func TestSetupHealthCodexActualLastUseWiring(t *testing.T) {
	for _, target := range []string{"work", "other"} {
		t.Run(target, func(t *testing.T) {
			supportDir, marker := setupHealthCodexFixture777(t, `printf '%s\n' "$CODEX_HOME" >> "$HEALTH_LAST_USE_DELIVERY"
printf 'Logged in using ChatGPT\n'`)
			home := filepath.Dir(supportDir)
			workHome := filepath.Join(home, "work-home")
			delivery := filepath.Join(home, "last-use-delivery")
			t.Setenv("HEALTH_LAST_USE_DELIVERY", delivery)
			if err := os.MkdirAll(supportDir, 0700); err != nil {
				t.Fatal(err)
			}
			registry, err := json.Marshal(map[string]any{"profiles": []map[string]any{{"name": "work", "home": workHome, "managed": true}}})
			if err != nil {
				t.Fatal(err)
			}
			registryPath := filepath.Join(supportDir, "codex_accounts.json")
			if err := os.WriteFile(registryPath, registry, 0600); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			var journal []byte
			for _, receipt := range []map[string]any{
				{"agent": "codex", "account": "work", "account_source": "flag", "reason": "done", "finished_at": now.Add(-2 * time.Minute)},
				{"agent": "codex", "account": target, "account_source": "flag", "reason": "invalid api key synthetic-private-detail", "finished_at": now.Add(-time.Minute)},
			} {
				line, err := json.Marshal(receipt)
				if err != nil {
					t.Fatal(err)
				}
				journal = append(journal, line...)
				journal = append(journal, '\n')
			}
			journalPath := filepath.Join(supportDir, "receipts.jsonl")
			if err := os.WriteFile(journalPath, journal, 0600); err != nil {
				t.Fatal(err)
			}
			note := codexAuthNote(context.Background())
			if target == "work" {
				if !strings.Contains(note, "work: last real use failed authentication") || strings.Contains(note, "default:") {
					t.Fatalf("same-profile auth failure not delivered: %q", note)
				}
			} else if note != "" {
				t.Fatalf("opposite profile contaminated healthy target: %q", note)
			}
			if strings.Contains(note, "synthetic-private-detail") || strings.Contains(note, workHome) {
				t.Fatal("private receipt detail escaped")
			}
			raw, err := os.ReadFile(delivery)
			if err != nil {
				t.Fatal("INVALID named/default fake delivery not recorded")
			}
			got := strings.Split(strings.TrimSpace(string(raw)), "\n")
			want := []string{os.Getenv("CODEX_HOME"), workHome}
			sort.Strings(got)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatal("INVALID exact named/default native status treatment")
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("INVALID fake never started")
			}
			after, _ := os.ReadFile(registryPath)
			if string(after) != string(registry) {
				t.Fatal("registry mutated")
			}
			after, _ = os.ReadFile(journalPath)
			if string(after) != string(journal) {
				t.Fatal("receipt journal mutated")
			}
		})
	}
}
