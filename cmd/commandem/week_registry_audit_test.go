package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestAuditWeekRegistryFailurePreservesCachedReviews(t *testing.T) {
	for _, failure := range []string{"directory", "invalid-entry"} {
		t.Run(failure, func(t *testing.T) {
			registerGitProjects(t, "cached-project")
			now := time.Now()
			calls := 0
			stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) { calls++; return []reviewPR{pr(name, 7, now)}, prFetchOK })
			refreshWeekPRs(context.Background(), now)
			before, err := os.ReadFile(weekPRCachePath())
			if err != nil {
				t.Fatal(err)
			}
			restore := func() {}
			if failure == "directory" {
				original := registry.Dir()
				backup := original + "-saved"
				if err := os.Rename(original, backup); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(original, []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
				restore = func() { _ = os.Remove(original); _ = os.Rename(backup, original) }
			} else {
				path := filepath.Join(registry.Dir(), "broken.toml")
				if err := os.WriteFile(path, []byte("[broken"), 0600); err != nil {
					t.Fatal(err)
				}
				restore = func() { _ = os.Remove(path) }
			}
			defer restore()
			calls = 0
			items, status := readWeekPRs(now.Add(time.Minute))
			if status.State == weekPRCurrent || !strings.Contains(strings.ToLower(status.Note), "registry") {
				t.Errorf("registry failure claims current/omits cause: %#v", status)
			}
			if len(items) != 1 || items[0].Ref != "7" {
				t.Error("registry failure erased last-good review display")
			}
			refreshWeekPRs(context.Background(), now.Add(time.Minute))
			after, err := os.ReadFile(weekPRCachePath())
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Error("incomplete registry refresh rewrote/pruned cached data")
			}
			if calls != 0 {
				t.Error("incomplete registry triggered fetches")
			}
		})
	}
}

func TestAuditWeekHealthyEmptyRegistryRemainsCurrent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	items, status := readWeekPRs(time.Now())
	if len(items) != 0 || status.State != weekPRCurrent || status.Note != "No projects to check for PR reviews" {
		t.Fatalf("healthy empty registry changed: %#v", status)
	}
}
