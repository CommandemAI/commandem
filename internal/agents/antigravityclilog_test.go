package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAntigravityFailedTurnUsesOnlyItsOwnCLILogQuota(t *testing.T) {
	for _, outcome := range []string{"quota", "child profile", "warnings", "another process", "old quota", "other profile", "successful turn"} {
		t.Run(outcome, func(t *testing.T) {
			agyLimitsEnv(t)
			ctx := context.Background()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAntigravityCLILogChild$")
			cmd.Dir = t.TempDir()
			home := os.Getenv("HOME")
			if outcome == "child profile" {
				home = t.TempDir()
			}
			logHome := home
			if outcome == "other profile" {
				logHome = t.TempDir()
			}
			// Re-executing this test binary runs TestMain, which gives it
			// another private HOME. Preserve the intended fixture destination
			// separately so it writes where the provider command would.
			cmd.Env = append(os.Environ(),
				"HOME="+home,
				"COMMANDEM_AGY_CLI_LOG_FIXTURE="+outcome,
				"COMMANDEM_AGY_CLI_LOG_FIXTURE_HOME="+logHome,
			)
			before := time.Now()
			sid, err := runAntigravityTurnCmd(ctx, ChatOpts{Account: "fixture-profile"},
				&antigravityAgent{}, cmd, "", func(ChatEvent) {})
			if cmd.Process == nil || cmd.ProcessState == nil {
				t.Fatalf("provider fixture did not run to completion: %v", err)
			}
			if outcome == "successful turn" {
				if err != nil || sid != "fixture-id" {
					t.Fatalf("expected successful fixture turn, got session %q, error %v", sid, err)
				}
			} else if err == nil {
				t.Fatal("failed fixture turn returned no error")
			}
			var quota *QuotaExhaustedError
			got := errors.As(err, &quota)
			wantQuota := outcome == "quota" || outcome == "child profile"
			if got != wantQuota {
				home := ""
				for _, entry := range cmd.Environ() {
					if value, ok := strings.CutPrefix(entry, "HOME="); ok {
						home = value
					}
				}
				filename := filepath.Join(home, ".gemini", "antigravity-cli", "log", "cli-20000101_000000.log")
				raw, readErr := antigravityReadCLILogTail(filename)
				parsed, _ := parseAntigravityCLILogQuota(raw, "fixture-profile", cmd.Process.Pid, before, time.Now())
				t.Fatalf("observed quota = %v, want %v; exit %d, error type %T; fixture log readable = %v, bytes = %d, parser matched outer interval = %v",
					got, wantQuota, cmd.ProcessState.ExitCode(), err, readErr == nil, len(raw), parsed != nil)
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
	home := os.Getenv("COMMANDEM_AGY_CLI_LOG_FIXTURE_HOME")
	if !filepath.IsAbs(home) {
		t.Fatal("missing private fixture home")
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
