package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditFailedIssueCloseDoesNotAdvanceSyncStamp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(noAutoSyncEnv, "1")
	wd := t.TempDir()
	manifest := filepath.Join(wd, "commandem.toml")
	if err := os.WriteFile(manifest, []byte("name = \"fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Fixture\"\nstatus = \"done\"\nissue = 42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	calls := filepath.Join(bin, "closes")
	script := "#!/bin/sh\ncase \"$2\" in\nview) printf '%s\\n' '{\"state\":\"OPEN\",\"title\":\"Fixture\",\"body\":\"\"}';;\nedit) exit 0;;\nclose) printf close >> '" + calls + "'; exit 1;;\n*) exit 2;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, summary := runRoadmapSyncSummary(wd, "fixture", roadmapSyncFull)
	if summary.Failed != 1 {
		t.Fatalf("failure not delivered: %+v", summary)
	}
	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].SyncHash != "" || cfg.Missions[0].SyncBaseline != nil || summary.Synced != 0 {
		t.Errorf("failed close falsely advanced synchronization: hash=%q baseline=%+v summary=%+v", cfg.Missions[0].SyncHash, cfg.Missions[0].SyncBaseline, summary)
	}
	runRoadmapSyncSummary(wd, "fixture", roadmapSyncFull)
	got, err := os.ReadFile(calls)
	if err != nil || strings.Count(string(got), "close") != 2 {
		t.Fatalf("failed close never retried: %q %v", got, err)
	}
}
