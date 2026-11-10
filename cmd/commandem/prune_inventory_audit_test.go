package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestAuditPruneNeedsKnownProcessInventory(t *testing.T) {
	for _, inventory := range []string{"missing", "failed", "empty"} {
		t.Run(inventory, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			repo := t.TempDir()
			for _, args := range [][]string{{"init", "--quiet", "-b", "main", repo}, {"-C", repo, "-c", "user.name=audit-fixture", "-c", "user.email=audit-fixture@users.noreply.github.com", "commit", "--quiet", "--allow-empty", "-m", "fixture"}} {
				if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
					t.Fatalf("fixture: %v %s", err, out)
				}
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: "prune-fixture", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			lane := filepath.Join(t.TempDir(), "lane")
			if err := workbench.Create(repo, lane, workbench.BranchFor("audit")); err != nil {
				t.Fatal(err)
			}
			gitBin, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			binDir := t.TempDir()
			if err := os.Symlink(gitBin, filepath.Join(binDir, "git")); err != nil {
				t.Fatal(err)
			}
			if inventory != "missing" {
				body := "#!/bin/sh\nexit 1\n"
				if inventory == "empty" {
					body = "#!/bin/sh\nprintf 'COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\\n'\n"
				}
				if err := os.WriteFile(filepath.Join(binDir, "lsof"), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", binDir)
			// PATH alone no longer hides lsof: the inventory falls back to
			// /usr/sbin/lsof. Clear the fallbacks so "missing" stays missing.
			saved := workbench.LsofFallbacks
			workbench.LsofFallbacks = nil
			t.Cleanup(func() { workbench.LsofFallbacks = saved })
			_, out, diag := roleVerb(t, "workbench", "prune", "prune-fixture", "--older-than", "0s", "--json")
			var data struct {
				Workbenches []struct {
					Eligible bool   `json:"eligible"`
					Reason   string `json:"reason"`
				} `json:"workbenches"`
			}
			if err := json.Unmarshal([]byte(out), &data); err != nil {
				t.Fatalf("prune JSON: %v %s %s", err, out, diag)
			}
			if len(data.Workbenches) != 1 {
				t.Fatalf("lane fixture not listed: %s %s", out, diag)
			}
			row := data.Workbenches[0]
			if inventory == "empty" {
				if !row.Eligible {
					t.Fatalf("known empty inventory refused: %s", row.Reason)
				}
			} else {
				if row.Eligible {
					t.Error("unknown process inventory admits automatic removal")
				}
				if !strings.Contains(strings.ToLower(row.Reason), "process") {
					t.Error("unknown inventory cause not disclosed")
				}
			}
			if _, err := os.Stat(lane); err != nil {
				t.Error("dry run changed the owned lane")
			}
		})
	}
}
