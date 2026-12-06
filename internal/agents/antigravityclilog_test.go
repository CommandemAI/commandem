package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestAntigravityFailedTurnUsesOnlyItsOwnCLILogQuota(t *testing.T) {
	for _, outcome := range []string{"quota", "warnings", "another process", "old quota", "other profile", "successful turn"} {
		t.Run(outcome, func(t *testing.T) {
			agyLimitsEnv(t)
			ctx := context.Background()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAntigravityCLILogChild$")
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "COMMANDEM_AGY_CLI_LOG_FIXTURE="+outcome)
			if outcome == "other profile" {
				cmd.Env = append(cmd.Env, "COMMANDEM_AGY_CLI_LOG_OTHER_HOME="+t.TempDir())
			}
			_, err := runAntigravityTurnCmd(ctx, ChatOpts{Account: "fixture-profile"},
				&antigravityAgent{}, cmd, "", func(ChatEvent) {})
			var quota *QuotaExhaustedError
			got := errors.As(err, &quota)
			if got != (outcome == "quota") {
				t.Fatalf("observed quota = %v; generic failed turn diagnostics must only use its own log's account 429", got)
			}
			limits := AntigravityLimits()
			if !got {
				if len(limits) != 0 {
					t.Fatal("non-quota fixture wrote an account limit")
				}
				return
			}
			if quota.Provider != "antigravity" || quota.Account != "fixture-profile" ||
				quota.Error() != "Antigravity quota reached for fixture-profile, resets in 1h16m36s" {
				t.Fatalf("unexpected quota: %+v", quota)
			}
			if limits["fixture-profile"].ResetsAt != quota.ResetAt || quota.ResetAt == "" {
				t.Fatal("quota wasn't recorded with its reset for usage reporting")
			}
		})
	}
}

func TestAntigravityCLILogChild(t *testing.T) {
	outcome := os.Getenv("COMMANDEM_AGY_CLI_LOG_FIXTURE")
	if outcome == "" {
		return
	}
	home := os.Getenv("HOME")
	if other := os.Getenv("COMMANDEM_AGY_CLI_LOG_OTHER_HOME"); other != "" {
		home = other
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "log")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Sanitized structure: token-source warnings are followed by silent
	// authentication, then a gRPC account quota error on the same turn.
	at := time.Now()
	if outcome == "old quota" {
		at = at.Add(-time.Hour)
	}
	stamp := at.Format("0102 15:04:05.000000")
	pid := os.Getpid()
	log := fmt.Sprintf("W%s %d credential.go:12] error getting token source: unavailable\n", stamp, pid)
	log += fmt.Sprintf("I%s %d auth.go:42] silent auth succeeded\n", stamp, pid)
	if outcome == "another process" {
		pid++
	}
	if outcome != "warnings" {
		log += fmt.Sprintf("E%s %d client.go:31] native error: API error (RESOURCE_EXHAUSTED, code 429): Individual quota reached. Resets in 1h16m36s.\n", stamp, pid)
	}
	if err := os.WriteFile(filepath.Join(dir, "cli-20000101_000000.log"), []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	if outcome == "successful turn" {
		fmt.Println(`{"event":"result","result":{"conversation_id":"fixture-id","status":"SUCCESS","response":"complete"}}`)
		os.Exit(0)
	}
	os.Exit(3)
}
