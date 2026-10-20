package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBriefGuidancePreviewTrackedGuard(t *testing.T) {
	for _, arm := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "clean_stale", "current_dirty_prose"} {
		t.Run(arm, func(t *testing.T) {
			f := guidanceContractNew(t)
			if arm != "current_dirty_prose" {
				guidanceContractDirectiveChange(t, f)
			}
			if arm != "clean_stale" {
				name := arm
				if arm == "current_dirty_prose" {
					name = "CLAUDE.md"
				}
				if err := os.WriteFile(filepath.Join(f.dir, name), []byte("UNCOMMITTED SYNTHETIC PREFIX\n"+f.original), 0600); err != nil {
					t.Fatal("INVALID CLI preview dirty delivery:", err)
				}
				status := guidanceContractGit(t, f.dir, "status", "--porcelain", "--", name)
				if !strings.Contains(status, name) {
					t.Fatal("INVALID CLI preview Git witness missing")
				}
			}
			before := guidanceContractFiles(t, f)
			code, out := execVerb(t, "brief", guidanceContractProject)
			if arm == "clean_stale" {
				if code != 0 || strings.Count(out, "would write") != 3 {
					t.Errorf("healthy stale preview not delivered: exit=%d output=%q", code, out)
				}
			} else if arm == "current_dirty_prose" {
				if code != 0 || strings.Contains(out, "would write") || !strings.Contains(out, "0 file(s) would change") {
					t.Errorf("current dirty prose should need no writes: exit=%d output=%q", code, out)
				}
			} else if code != 1 || !strings.Contains(out, "deferred") || !strings.Contains(out, "dirty_tracked_guidance") ||
				strings.Contains(out, "would write") || !strings.Contains(out, "0 file(s) would change") {
				t.Errorf("GUIDANCE_CLI_PREVIEW_FALSE_WRITE target=%s exit=%d output=%q", arm, code, out)
			}
			if !reflect.DeepEqual(before, guidanceContractFiles(t, f)) {
				t.Error("preview changed guidance preimages")
			}
		})
	}
}
