package main

import (
	"context"
	"github.com/CommandemAI/commandem/internal/agents"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditExecuteRechecksCapAgainstResolvedAgentAndFailover(t *testing.T) {
	for _, entry := range []string{"approve", "runner"} {
		for _, change := range []string{"role", "failover"} {
			t.Run(entry+"_"+change, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				dir := roleFixture(t, "")
				store, err := agents.LoadStore()
				if err != nil {
					t.Fatal(err)
				}
				phase := agents.AwaitingApproval
				if entry == "runner" {
					phase = agents.Planning
				}
				run := budgetRun(t, store, "cap-route-"+entry+change, 1, 0, phase)
				run.Role = "worker"
				run.VerifyCmd = "true"
				if err := store.PutRun(run); err != nil {
					t.Fatal(err)
				}
				updated := "name = \"role-fixture\"\n"
				if change == "role" {
					updated += "[roles]\nworker = \"codex/gpt-fixture\"\n"
				} else {
					updated += "[limits]\non_exhausted = \"failover\"\nfailover = [\"agent:codex\"]\n"
					run.LimitFailover = []string{"agent:codex"}
					store.PutRun(run)
				}
				if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(updated), 0600); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(t.TempDir(), "spawned")
				bin := filepath.Join(t.TempDir(), "codex")
				os.WriteFile(bin, []byte("#!/bin/sh\nprintf ran > '"+marker+"'\nprintf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"s\"}' '{\"type\":\"turn.completed\"}'\n"), 0700)
				t.Setenv("COMMANDEM_CODEX_BIN", bin)
				claude, _ := budgetFakeClaude(t, "0.1")
				t.Setenv("COMMANDEM_CLAUDE_BIN", claude)
				if entry == "approve" {
					err = executeRun(context.Background(), store, run, false)
					if err == nil || !strings.Contains(err.Error(), "not enforceable") {
						t.Errorf("execute accepted changed capped route: %v", err)
					}
				} else {
					plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
						return "plan", 0.1, nil
					}
					execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
						return "done", "s", 0.1, nil
					}
					runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "true", plan, execute)
					if !strings.Contains(run.Err, "not enforceable") {
						t.Errorf("runner accepted changed capped route: phase=%s err=%s", run.Phase, run.Err)
					}
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Error("untracked provider spawned before cap validation")
				}
			})
		}
	}
}
