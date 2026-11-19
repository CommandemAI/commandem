package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditSyncRefusesMalformedTaskMarkersWithoutWriting(t *testing.T) {
	end := "<!-- <<< commandem tasks <<< -->"
	valid := roadmap.UpsertTaskBlock("Owner prose", []registry.MissionTask{{Title: "task"}})
	for _, body := range []string{strings.Replace(valid, end, "", 1), end + "\n" + valid, end + "\n" + strings.Replace(valid, end, "", 1)} {
		t.Run(body, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv(noAutoSyncEnv, "1")
			wd := t.TempDir()
			os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Fixture\"\nstatus = \"now\"\nissue = 42\n"), 0600)
			bin := t.TempDir()
			payload := filepath.Join(bin, "issue.json")
			raw, _ := json.Marshal(map[string]string{"state": "OPEN", "title": "Fixture", "body": body})
			os.WriteFile(payload, raw, 0600)
			marker := filepath.Join(bin, "edited")
			script := "#!/bin/sh\ncase \"$2\" in\nview) /bin/cat '" + payload + "';;\nedit) printf edit > '" + marker + "';;\n*) exit 2;;\nesac\n"
			os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, summary := runRoadmapSyncSummary(wd, "fixture", roadmapSyncFull)
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Error("malformed task markers were rewritten on GitHub")
			}
			cfg, err := registry.LoadManifest(wd)
			if err != nil {
				t.Fatal(err)
			}
			if summary.Failed == 0 || summary.Synced != 0 || cfg.Missions[0].SyncHash != "" {
				t.Fatalf("malformed block falsely accepted: %+v", summary)
			}
		})
	}
}
