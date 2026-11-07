package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditSyncSetupPreservesExistingSharedCopy(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing_local", true: "conflicting_local"}[local], func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			orig := syncableFiles
			syncableFiles = []string{"agents.json"}
			defer func() { syncableFiles = orig }()
			src, dst := t.TempDir(), t.TempDir()
			shared := filepath.Join(dst, "agents.json")
			os.WriteFile(shared, []byte("shared run history"), 0600)
			if local {
				os.WriteFile(filepath.Join(src, "agents.json"), []byte("local run history"), 0600)
			}
			code := syncSetup(src, dst)
			got, err := os.ReadFile(shared)
			if err != nil || string(got) != "shared run history" {
				t.Fatalf("shared history overwritten/truncated: %q %v", got, err)
			}
			if local {
				if code == 0 {
					t.Fatal("conflicting copies silently accepted")
				}
				got, _ := os.ReadFile(filepath.Join(src, "agents.json"))
				if string(got) != "local run history" {
					t.Fatal("local conflict lost")
				}
			} else {
				if code != 0 {
					t.Fatalf("adopt existing shared copy: %d", code)
				}
				target, err := os.Readlink(filepath.Join(src, "agents.json"))
				if err != nil || target != shared {
					t.Fatalf("not linked: %s %v", target, err)
				}
			}
		})
	}
}
