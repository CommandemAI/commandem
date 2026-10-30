package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func TestCLIAutoUpdatePriorFailureSurvivesIdentityRefusal(t *testing.T) {
	support := filepath.Join(t.TempDir(), "support")
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	root, err := cliupdate.PrepareMaintenanceRoot(support)
	if err != nil {
		t.Fatal(err)
	}
	prior := cliUpdateReceipt{Plan: cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4"}, State: "failed", Reason: "update_process_group_unknown", StartedAt: time.Now().UTC(), EndedAt: time.Now().UTC()}
	before, err := json.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	if err := cliupdate.WriteMaintenanceRecord(root, "codex", before); err != nil {
		t.Fatal(err)
	}
	plan := cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4", Command: []string{"/fake/npm"}, AutoEligible: true, installation: cliInstall{Fingerprint: "original"}}
	deps := defaultCLIUpdateDependencies(true)
	deps.Identity = func(cliUpdatePlan) (string, error) { return "", errors.New("fixture replacement") }
	deps.Notify = func(cliUpdateReceipt) error { return nil }
	deps.Run = func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
		t.Fatal("identity-refused automatic update wrote")
		return cliUpdateProcessResult{ClosureVerified: true}
	}
	_ = applyCLIUpdate(context.Background(), plan, true, deps)
	after, err := cliupdate.ReadMaintenanceRecord(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("unresolved failed update was overwritten before prior-history admission")
	}
}

func TestCLIUpdateStalePriorVersionCannotWrite(t *testing.T) {
	plan, deps, calls := updateEngineFake(t)
	deps.Before = func(context.Context, cliUpdatePlan) (string, error) { return "1.2.5", nil }
	got := applyCLIUpdate(context.Background(), plan, true, deps)
	if *calls != 0 || got.State == "updated" {
		t.Fatal("stale pre-update version was accepted as pinned rollback")
	}
}

func TestCLIUpdatePostCheckCannotSwitchInstallation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	original := filepath.Join(home, "original")
	other := filepath.Join(home, "other")
	script := []byte("#!/bin/sh\ncase \"$1\" in --version) echo 'codex-cli 1.2.4';; --help) echo 'Usage: codex [OPTIONS]';; login) echo 'Logged in using ChatGPT';; esac\n")
	for _, path := range []string{original, other} {
		if err := os.WriteFile(path, script, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_CODEX_BIN", other)
	plan := cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4", installation: cliInstall{Entry: original, Path: original, Method: "native"}}
	_, _, reason := postCLIUpdateChecks(context.Background(), plan)
	if reason == "" {
		t.Fatal("post-check certified an unrelated selected installation")
	}
}

func TestCLIUpdateOtherAgentUnfinishedWriterBlocksGlobalUpdate(t *testing.T) {
	for _, which := range []string{"updating", "unresolved", "unknown", "failed_but_closed"} {
		t.Run(which, func(t *testing.T) {
			base := filepath.Join(t.TempDir(), "support")
			t.Setenv("COMMANDEM_HOME", base)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			root, err := cliupdate.PrepareMaintenanceRoot(base)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			prior := cliUpdateReceipt{Plan: cliUpdatePlan{Name: "claude", Before: "1.2.3", Target: "1.2.4"}, State: "failed", Reason: "manager_failed", StartedAt: now, EndedAt: now, ClosureVerified: true}
			switch which {
			case "updating":
				prior.State = "updating"
				prior.EndedAt = time.Time{}
				prior.ClosureVerified = false
			case "unresolved":
				prior.Reason = "update_process_group_unresolved"
				prior.ClosureVerified = false
			}
			data, _ := json.Marshal(prior)
			if which == "unknown" {
				data = []byte(`{}`)
			}
			if err := cliupdate.WriteMaintenanceRecord(root, "claude", data); err != nil {
				t.Fatal(err)
			}
			deps := defaultCLIUpdateDependencies(false)
			release, err := deps.Acquire(cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4"})
			if release != nil {
				if closeErr := release(); closeErr != nil {
					t.Fatal(closeErr)
				}
			}
			if which == "failed_but_closed" {
				if err != nil {
					t.Fatalf("unrelated closed failure blocked safe updater: %v", err)
				}
			} else if err == nil {
				t.Fatal("GLOBAL_SERIALIZATION_HISTORY_GAP: different agent updater admitted while prior writer closure is unknown")
			}
			after, readErr := cliupdate.ReadMaintenanceRecord(root, "claude")
			if readErr != nil || !bytes.Equal(data, after) {
				t.Fatal("admission changed other-agent history")
			}
		})
	}
}
