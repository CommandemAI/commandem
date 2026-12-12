package health

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

// The existing checker Result is the shared human Message / health JSON wire.
// This does not run the unrelated engineering checks or apply a fix.
func TestHealthGuidancePreviewTrackedGuard(t *testing.T) {
	for _, arm := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "clean_stale", "current_dirty_prose"} {
		t.Run(arm, func(t *testing.T) {
			f := briefGuardNewFixture(t, false, true, true)
			if arm != "current_dirty_prose" {
				briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
			}
			if arm != "clean_stale" {
				name := arm
				if arm == "current_dirty_prose" {
					name = "CLAUDE.md"
				}
				briefGuardDirty(t, f, name, "unstaged")
			}
			before := briefGuardSnapshot(t, f)
			r := checkCLAUDEMDBrief(briefGuardProject, f.project)
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal("INVALID health wire marshal:", err)
			}
			if arm == "clean_stale" {
				if r.Status != StatusSkip || r.StatusReason != ReasonStale || !r.Fixable || !strings.Contains(r.Message, "would update") {
					t.Errorf("healthy stale update not offered: %+v", r)
				}
			} else if arm == "current_dirty_prose" {
				if r.Status != StatusPass || r.Fixable {
					t.Errorf("current dirty prose should need no write: %+v", r)
				}
			} else if r.Status != StatusFail || r.Fixable || !strings.Contains(r.Message, "deferred") ||
				!strings.Contains(r.Message, "dirty_tracked_guidance") || strings.Contains(r.Message, "would ") ||
				strings.Contains(string(raw), `"fixable":true`) || strings.Contains(string(raw), `"fix_hint"`) {
				t.Errorf("GUIDANCE_HEALTH_PREVIEW_FALSE_FIX target=%s result=%s", arm, raw)
			}
			briefGuardAssertPreserved(t, f, before)
		})
	}
}
