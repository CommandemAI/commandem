package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// Plan is the actual write preview API, not an Apply substitute. A dirty
// tracked mirror must refuse the complete pending write set during preview.
func TestGuidancePreviewTrackedDirty(t *testing.T) {
	for _, name := range guidanceNames {
		t.Run(name, func(t *testing.T) {
			root := guidanceCoreFixture(t, true)
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			path := filepath.Join(root, name)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal("INVALID preview fixture read:", err)
			}
			if err := os.WriteFile(path, append([]byte("UNCOMMITTED SYNTHETIC PREFIX\n"), raw...), 0600); err != nil {
				t.Fatal("INVALID dirty preview delivery:", err)
			}
			status := guidanceCoreGitOutput(t, root, "status", "--porcelain=v1", "--", name)
			if !strings.Contains(string(status), name) {
				t.Fatal("INVALID dirty preview missing Git witness")
			}
			before := guidanceCoreCapture(t, root)
			plan, err := PlanGuidance(root, "new directives", true, true)
			if plan != nil || GuidanceWriteReason(err) != "dirty_tracked_guidance" {
				t.Errorf("GUIDANCE_PREVIEW_FALSE_WRITE target=%s plan_returned=%t reason=%q", name, plan != nil, GuidanceWriteReason(err))
			}
			guidanceCoreUnchanged(t, root, before)
			if _, err := os.Stat(support.Path("guidance_writes.jsonl")); !os.IsNotExist(err) {
				t.Error("preview created a write receipt")
			}
		})
	}
}

func TestGuidancePreviewHealthyOpposites(t *testing.T) {
	for _, arm := range []string{"clean_tracked", "unrelated_dirty", "untracked_guidance", "nongit", "current_dirty_prose"} {
		t.Run(arm, func(t *testing.T) {
			root := guidanceCoreFixture(t, arm != "nongit" && arm != "untracked_guidance")
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			if arm == "untracked_guidance" {
				guidanceCoreGit(t, root, "init", "-b", "main")
				guidanceCoreGit(t, root, "add", "--", "source.txt")
				guidanceCoreGit(t, root, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@users.noreply.github.com", "commit", "-m", "synthetic source baseline")
			}
			if arm == "unrelated_dirty" {
				if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("uncommitted source\n"), 0600); err != nil {
					t.Fatal("INVALID source opposite:", err)
				}
			}
			composed := "new directives"
			if arm == "current_dirty_prose" {
				composed = "old directives"
				path := filepath.Join(root, "AGENTS.md")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal("INVALID current opposite read:", err)
				}
				if err := os.WriteFile(path, append([]byte("UNCOMMITTED SYNTHETIC PREFIX\n"), raw...), 0600); err != nil {
					t.Fatal("INVALID current opposite:", err)
				}
			}
			before := guidanceCoreCapture(t, root)
			plan, err := PlanGuidance(root, composed, true, true)
			if err != nil || plan == nil {
				t.Fatalf("healthy preview refused: %v", err)
			}
			changed := 0
			for _, target := range plan.Targets {
				if target.Changed {
					changed++
				}
			}
			want := 3
			if arm == "current_dirty_prose" {
				want = 0
			}
			if changed != want {
				t.Errorf("healthy preview changed=%d want=%d", changed, want)
			}
			guidanceCoreUnchanged(t, root, before)
			if _, err := os.Stat(support.Path("guidance_writes.jsonl")); !os.IsNotExist(err) {
				t.Error("preview created a write receipt")
			}
		})
	}
}

// A successful preview is not permission to bypass the mutating boundary.
// Deliver each conflict only after the actual clean Plan call has returned.
func TestGuidancePreviewApplyRechecks(t *testing.T) {
	for _, arm := range []string{"edited_preimage", "hidden_index_flag", "newly_applied_filter"} {
		t.Run(arm, func(t *testing.T) {
			root := guidanceCoreFixture(t, true)
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			plan, err := PlanGuidance(root, "new directives", true, true)
			if err != nil || plan == nil {
				t.Fatal("INVALID clean preview:", err)
			}
			want := "guidance_git_state_unknown"
			switch arm {
			case "edited_preimage":
				want = "preimage_changed"
				path := filepath.Join(root, "AGENTS.md")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal("INVALID late edit read:", err)
				}
				if err := os.WriteFile(path, append([]byte("LATE SYNTHETIC EDIT\n"), raw...), 0600); err != nil {
					t.Fatal("INVALID late edit delivery:", err)
				}
			case "hidden_index_flag":
				guidanceCoreGit(t, root, "update-index", "--assume-unchanged", "--", "AGENTS.md")
				flags := guidanceCoreGitOutput(t, root, "ls-files", "-v", "--", "AGENTS.md")
				if len(flags) == 0 || flags[0] != 'h' {
					t.Fatal("INVALID late hidden flag delivery")
				}
			case "newly_applied_filter":
				marker := filepath.Join(root, "filter-executed")
				t.Setenv("GUIDANCE_FILTER_MARKER", marker)
				script := filepath.Join(root, "fake-filter.sh")
				if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf executed > \"$GUIDANCE_FILTER_MARKER\"\nexit 1\n"), 0700); err != nil {
					t.Fatal("INVALID late filter script:", err)
				}
				guidanceCoreGit(t, root, "config", "filter.synthetic.clean", script)
				if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("CLAUDE.md filter=synthetic\n"), 0600); err != nil {
					t.Fatal("INVALID late filter attributes:", err)
				}
			}
			before := guidanceCoreCapture(t, root)
			written, err := plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"})
			if written != 0 || GuidanceWriteReason(err) != want {
				t.Errorf("Apply did not recheck preview: arm=%s written=%d reason=%q want=%q", arm, written, GuidanceWriteReason(err), want)
			}
			guidanceCoreUnchanged(t, root, before)
			if _, err := os.Stat(filepath.Join(root, "filter-executed")); !os.IsNotExist(err) {
				t.Error("Apply preflight executed configured filter")
			}
		})
	}
}
