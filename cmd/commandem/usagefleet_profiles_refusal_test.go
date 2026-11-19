package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
)

type profileRefusalOutput struct {
	mu    sync.Mutex
	bytes []byte
}

func (out *profileRefusalOutput) Write(value []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	remaining := 8192 - len(out.bytes)
	if remaining > len(value) {
		remaining = len(value)
	}
	if remaining > 0 {
		out.bytes = append(out.bytes, value[:remaining]...)
	}
	return len(value), nil
}

// Existing readFleetUsageNoProbe API, in one bounded owned child. No provider
// executable, account login, inherited support directory or provider quota RPC runs.
func TestFleetCodexProfileSourceFailureReturnsUnknown(t *testing.T) {
	const childKey = "COMMANDEM_FLEET_PROFILE_REFUSAL_CHILD"
	if mode := os.Getenv(childKey); mode != "" {
		root := os.Getenv("COMMANDEM_FLEET_PROFILE_REFUSAL_ROOT")
		if root == "" || !filepath.IsAbs(root) {
			t.Fatal("PROFILE_REFUSAL_INSTRUMENT_INVALID: no owned root")
		}
		t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
		t.Setenv("HOME", filepath.Join(root, "home"))
		t.Setenv("CODEX_HOME", filepath.Join(root, "hostile-named-home"))
		t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "tools", "codex"))
		if mode == "missing-home" {
			t.Setenv("HOME", "")
		}
		now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
		minutes, reset := 300, now.Add(time.Hour).Unix()
		cache := fleetCodexSnapshot{SchemaVersion: fleetCodexSnapshotVersion, WrittenAt: now,
			Accounts: []fleetCodexSnapshotAccount{{Name: agentaccount.DefaultName,
				SourceHome: filepath.Join(root, "home", ".codex"),
				Report: &agents.CodexQuotaReport{Account: agentaccount.DefaultName, CheckedAt: now,
					RateLimits: &agents.CodexQuotaSnapshot{Primary: &agents.CodexQuotaWindow{
						UsedPercent: 21, WindowDurationMins: &minutes, ResetsAt: &reset}}}}}}
		original, err := json.Marshal(cache)
		if err != nil {
			t.Fatal(err)
		}
		cachePath := filepath.Join(root, "support", "usage_fleet_codex.json")
		if err := os.WriteFile(cachePath, original, 0600); err != nil {
			t.Fatal(err)
		}
		// The untreated recursion must fail inside this owned child rather
		// than exhausting the parent test's stack or memory.
		debug.SetMaxStack(256 << 10)
		var report fleetUsageReport
		if mode == "empty-source" {
			calls := 0
			report = readFleetUsageWithCodexSource(context.Background(), now, true, true,
				func() ([]agentaccount.Profile, error) {
					if calls == 0 {
						fmt.Println("PROFILE_SOURCE_EMPTY_INJECTED")
					}
					calls++
					return nil, nil
				})
		} else {
			profiles, sourceErr := agentaccount.StorageProfiles("codex")
			if mode == "cached-healthy" {
				if sourceErr != nil || len(profiles) == 0 {
					t.Fatal("PROFILE_REFUSAL_INSTRUMENT_INVALID: healthy physical source not delivered")
				}
				fmt.Println("PROFILE_SOURCE_HEALTHY_DELIVERED")
			} else {
				if sourceErr == nil {
					t.Fatal("PROFILE_REFUSAL_INSTRUMENT_INVALID: real StorageProfiles error was not delivered")
				}
				fmt.Println("PROFILE_SOURCE_ERROR_DELIVERED")
			}
			report = readFleetUsageNoProbe(now)
		}
		remaining, err := os.ReadFile(cachePath)
		if err != nil || !bytes.Equal(remaining, original) {
			t.Fatal("profile enumeration rewrote owned cached quota")
		}
		var rows []fleetUsageRow
		for _, row := range report.Rows {
			if row.Provider == "codex" {
				rows = append(rows, row)
			}
		}
		data, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("PROFILE_RESULT " + string(data))
		return
	}
	for _, mode := range []string{"invalid-profile-home", "missing-home", "empty-source", "cached-healthy"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			for _, relative := range []string{"support", "home", "tools", "hostile-named-home"} {
				if err := os.MkdirAll(filepath.Join(root, relative), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "invalid-profile-home" {
				invalid := `{"profiles":[{"name":"spare","home":"relative-home"}]}`
				if err := os.WriteFile(filepath.Join(root, "support", "codex_accounts.json"), []byte(invalid), 0600); err != nil {
					t.Fatal(err)
				}
			}
			witness := filepath.Join(root, "unexpected-provider-call")
			fake := "#!/bin/sh\n: > \"$COMMANDEM_FLEET_PROFILE_REFUSAL_WITNESS\"\nexit 91\n"
			if err := os.WriteFile(filepath.Join(root, "tools", "codex"), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFleetCodexProfileSourceFailureReturnsUnknown$", "-test.count=1", "-test.v")
			child.Dir = root
			child.Env = []string{"PATH=" + filepath.Join(root, "tools") + ":/usr/bin:/bin", "HOME=" + filepath.Join(root, "home"),
				childKey + "=" + mode, "COMMANDEM_FLEET_PROFILE_REFUSAL_ROOT=" + root,
				"COMMANDEM_FLEET_PROFILE_REFUSAL_WITNESS=" + witness, "GOTRACEBACK=none", "GH_TELEMETRY=0"}
			child.WaitDelay = time.Second
			var output, diagnostics profileRefusalOutput
			child.Stdout, child.Stderr = &output, &diagnostics
			err := child.Run()
			text := string(output.bytes)
			marker := "PROFILE_SOURCE_ERROR_DELIVERED"
			if mode == "empty-source" {
				marker = "PROFILE_SOURCE_EMPTY_INJECTED"
			}
			if mode == "cached-healthy" {
				marker = "PROFILE_SOURCE_HEALTHY_DELIVERED"
			}
			if !strings.Contains(text, marker) {
				t.Fatalf("PROFILE_REFUSAL_INSTRUMENT_INVALID: %v\n%s\n%s", err, text, string(diagnostics.bytes))
			}
			if err != nil {
				t.Fatalf("CODEX_PROFILE_ERROR_DID_NOT_RETURN_BOUNDED_UNKNOWN: %v\n%s\n%s", err, text, string(diagnostics.bytes))
			}
			var payload string
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, "PROFILE_RESULT ") {
					payload = strings.TrimPrefix(line, "PROFILE_RESULT ")
				}
			}
			var rows []fleetUsageRow
			if err := json.Unmarshal([]byte(payload), &rows); err != nil {
				t.Fatalf("PROFILE_REFUSAL_INSTRUMENT_INVALID: missing result: %v", err)
			}
			if len(rows) == 0 {
				t.Fatal("failed profile source disappeared instead of rendering unknown")
			}
			for _, row := range rows {
				if mode == "cached-healthy" {
					if row.Account != agentaccount.DefaultName || row.UsedPct == nil || *row.UsedPct != 21 || row.LimitState != fleetLimitOK {
						t.Fatalf("healthy physical default quota changed: %+v", row)
					}
				} else if row.UsedPct != nil || row.Freshness != nil || row.LimitState != fleetLimitUnknown ||
					!strings.HasPrefix(row.Source, "Codex account profiles unavailable: ") {
					t.Fatalf("failed profile source was not explicit unknown: %+v", row)
				}
			}
			if _, err := os.Stat(witness); !os.IsNotExist(err) {
				t.Fatalf("profile refusal invoked a provider: %v", err)
			}
			if bytes.Contains([]byte(payload), []byte("hostile-named-home")) {
				t.Fatal("profile refusal guessed an inherited physical home")
			}
		})
	}
}
