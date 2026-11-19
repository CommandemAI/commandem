package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestAuditSyncSetupLinkSurvivesAtomicStateWrite(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	old := syncableFiles
	syncableFiles = []string{"state.json"}
	t.Cleanup(func() { syncableFiles = old })
	local := support.Path("state.json")
	shared := filepath.Join(iCloudSyncDir(), "state.json")
	if err := os.WriteFile(local, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := syncSetup(support.Dir(), iCloudSyncDir()); code != 0 {
		t.Fatalf("setup exit=%d", code)
	}
	if err := store.WriteAtomic(local, []byte("updated"), 0600); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(local); err != nil || link != shared {
		t.Errorf("configured sync link was replaced: %v", err)
	}
	if b, err := os.ReadFile(shared); err != nil || string(b) != "updated" {
		t.Errorf("shared state did not receive update: %v", err)
	}
}

func TestAuditAtomicStateWriteDoesNotFollowUnapprovedLinks(t *testing.T) {
	for _, tc := range []string{"other-target", "non-sync-file", "nested-target-link"} {
		t.Run(tc, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			if err := os.MkdirAll(iCloudSyncDir(), 0700); err != nil {
				t.Fatal(err)
			}
			victim := filepath.Join(t.TempDir(), "owner-file")
			if err := os.WriteFile(victim, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			local := support.Path("state.json")
			target := victim
			if tc == "non-sync-file" {
				local = support.Path("devices.json")
			}
			if tc == "nested-target-link" {
				target = filepath.Join(iCloudSyncDir(), "state.json")
				if err := os.Symlink(victim, target); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, local); err != nil {
				t.Fatal(err)
			}
			err := store.WriteAtomic(local, []byte("new"), 0600)
			if tc == "nested-target-link" && err == nil {
				t.Error("nested redirect accepted")
			}
			if tc != "nested-target-link" && err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(victim); err != nil || string(b) != "untouched" {
				t.Error("unapproved target changed")
			}
		})
	}
}
