package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditRoadmapSyncDoesNotPushAnAlreadyStaleLocalSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(noAutoSyncEnv, "1")
	wd := t.TempDir()
	manifest := filepath.Join(wd, "commandem.toml")
	original := `name = "fixture"
[[mission]]
id = "m-12345678"
title = "Old title"
status = "now"
issue = 42
`
	updated := `name = "fixture"
[[mission]]
id = "m-12345678"
title = "New owner edit"
status = "now"
issue = 42
`
	os.WriteFile(manifest, []byte(original), 0600)
	payload := filepath.Join(t.TempDir(), "new-manifest")
	os.WriteFile(payload, []byte(updated), 0600)
	bin := t.TempDir()
	marker := filepath.Join(bin, "edit-called")
	script := "#!/bin/sh\ncase \"$2\" in\nview) /bin/cat '" + payload + "' > '" + manifest + "'; printf '%s\\n' '{\"state\":\"OPEN\",\"title\":\"Old title\",\"body\":\"\"}';;\nedit) printf edit > '" + marker + "';;\n*) exit 2;;\nesac\n"
	os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, summary := runRoadmapSyncSummary(wd, "fixture", roadmapSyncFull)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("sync pushed the old title after a newer owner edit was already present")
	}
	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].Title != "New owner edit" || cfg.Missions[0].SyncHash != "" {
		t.Fatalf("newer edit or pending sync lost: %+v", cfg.Missions[0])
	}
	if summary.Synced != 0 {
		t.Errorf("stale outcome reported as synced: %+v", summary)
	}
}
