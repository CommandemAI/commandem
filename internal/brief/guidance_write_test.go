package brief

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

type guidanceCoreBefore struct {
	exists bool
	data   []byte
}

func guidanceCoreGit(t *testing.T, root string, args ...string) {
	t.Helper()
	_ = guidanceCoreGitOutput(t, root, args...)
}

func guidanceCoreGitOutput(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("INVALID private Git unavailable")
	}
	cmd := exec.Command(git, append([]string{"-C", root, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("INVALID private Git fixture: %v %q", err, out)
	}
	return out
}

func guidanceCoreFixture(t *testing.T, tracked bool) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_OPTIONAL_LOCKS", "0")
	for _, key := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal("INVALID Git environment isolation")
		}
	}
	root := t.TempDir()
	for _, name := range guidanceNames {
		if err := os.WriteFile(filepath.Join(root, name), []byte("# Private user prefix\n\n"+RenderBlock("old directives")+"\n"), 0644); err != nil {
			t.Fatal("INVALID private guidance fixture:", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("old source\n"), 0600); err != nil {
		t.Fatal("INVALID private source fixture:", err)
	}
	if tracked {
		guidanceCoreGit(t, root, "init", "-b", "main")
		guidanceCoreGit(t, root, "add", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md", "source.txt")
		guidanceCoreGit(t, root, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@users.noreply.github.com", "commit", "-m", "synthetic guidance fixture")
	}
	return root
}

func guidanceCoreCapture(t *testing.T, root string) map[string]guidanceCoreBefore {
	t.Helper()
	before := map[string]guidanceCoreBefore{}
	for _, name := range guidanceNames {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal("INVALID guidance capture:", err)
		}
		before[name] = guidanceCoreBefore{exists: err == nil, data: data}
	}
	return before
}

func guidanceCoreUnchanged(t *testing.T, root string, before map[string]guidanceCoreBefore) {
	t.Helper()
	for name, expected := range before {
		data, err := os.ReadFile(filepath.Join(root, name))
		if expected.exists && (err != nil || !bytes.Equal(data, expected.data)) || !expected.exists && !os.IsNotExist(err) {
			t.Errorf("guidance changed after refused apply: %s", name)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal("INVALID private directory cleanup observation")
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".commandem-guidance-") {
			t.Error("owned guidance temporary file was not cleaned")
		}
	}
}

func TestGuidancePlanCoreDirtyTrackedSet(t *testing.T) {
	for _, arm := range []string{"unstaged", "staged", "deleted", "assume_unchanged", "skip_worktree"} {
		t.Run(arm, func(t *testing.T) {
			root := guidanceCoreFixture(t, true)
			path := filepath.Join(root, "AGENTS.md")
			if arm == "deleted" {
				if err := os.Remove(path); err != nil {
					t.Fatal("INVALID tracked deletion")
				}
			} else {
				if arm == "assume_unchanged" {
					guidanceCoreGit(t, root, "update-index", "--assume-unchanged", "--", "AGENTS.md")
				}
				if arm == "skip_worktree" {
					guidanceCoreGit(t, root, "update-index", "--skip-worktree", "--", "AGENTS.md")
				}
				if err := os.WriteFile(path, []byte("# Uncommitted private text\n\n"+RenderBlock("old directives")+"\n"), 0644); err != nil {
					t.Fatal("INVALID dirty guidance")
				}
				if arm == "staged" {
					guidanceCoreGit(t, root, "add", "--", "AGENTS.md")
				}
			}
			if arm == "assume_unchanged" || arm == "skip_worktree" {
				flag := guidanceCoreGitOutput(t, root, "ls-files", "-v", "--", "AGENTS.md")
				status := guidanceCoreGitOutput(t, root, "status", "--porcelain=v1", "--untracked-files=no", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")
				wantFlag := byte('h')
				if arm == "skip_worktree" {
					wantFlag = 'S'
				}
				if len(flag) == 0 || flag[0] != wantFlag || len(status) != 0 {
					t.Fatal("INVALID hidden-index fixture lacks delivered flag and silent status")
				}
				t.Logf("HIDDEN_FLAG_DELIVERY arm=%s flag=%c status_empty=true", arm, flag[0])
			}
			before := guidanceCoreCapture(t, root)
			// false omits a deleted mirror from the requested write set, but
			// the full tracked-guidance guard must still catch it. Preview
			// now refuses this state before Apply; retain the exact reason.
			plan, err := PlanGuidance(root, "new directives", false, true)
			written := 0
			if err == nil {
				written, err = plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"})
			}
			want := "dirty_tracked_guidance"
			if arm == "assume_unchanged" || arm == "skip_worktree" {
				want = "guidance_git_state_unknown"
			}
			if written != 0 || GuidanceWriteReason(err) != want {
				t.Errorf("dirty tracked set: wrote=%d reason=%s want %s", written, GuidanceWriteReason(err), want)
			}
			guidanceCoreUnchanged(t, root, before)
		})
	}
}

func TestGuidancePlanCoreChangedPreimageRefusesEntireProject(t *testing.T) {
	root := guidanceCoreFixture(t, false)
	plan, err := PlanGuidance(root, "new directives", true, true)
	if err != nil {
		t.Fatal("INVALID plan:", err)
	}
	path := filepath.Join(root, "GEMINI.md")
	if err := os.WriteFile(path, []byte("# New foreign edit\n\n"+RenderBlock("old directives")+"\n"), 0644); err != nil {
		t.Fatal("INVALID delivered post-plan edit")
	}
	before := guidanceCoreCapture(t, root)
	written, err := plan.Apply(WriteOrigin{Writer: "health_claudemd_fix", Trigger: "health_fix"})
	if written != 0 || GuidanceWriteReason(err) != "preimage_changed" {
		t.Errorf("post-plan edit: wrote=%d reason=%s", written, GuidanceWriteReason(err))
	}
	guidanceCoreUnchanged(t, root, before)
}

func TestGuidancePlanCoreHealthyOriginsAndReceipts(t *testing.T) {
	for _, tracked := range []bool{false, true} {
		name := "plain_folder"
		if tracked {
			name = "unrelated_tracked_and_untracked_dirt"
		}
		t.Run(name, func(t *testing.T) {
			root := guidanceCoreFixture(t, tracked)
			if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("new unrelated source\n"), 0600); err != nil {
				t.Fatal("INVALID unrelated dirty source")
			}
			if err := os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("unrelated\n"), 0600); err != nil {
				t.Fatal("INVALID unrelated untracked source")
			}
			before := guidanceCoreCapture(t, root)
			plan, err := PlanGuidance(root, "new directives", true, true)
			if err != nil {
				t.Fatal("INVALID healthy plan:", err)
			}
			// Mutating display metadata cannot redirect the immutable write set.
			plan.Targets[0].Name = "untrusted-display-only"
			written, err := plan.Apply(WriteOrigin{Writer: "directive_sync_auto", Trigger: "notify_tick"})
			if err != nil || written != 3 {
				t.Fatalf("healthy plan wrote=%d: %v", written, err)
			}
			data, err := os.ReadFile(support.Path("guidance_writes.jsonl"))
			if err != nil {
				t.Fatal("healthy write receipt missing:", err)
			}
			lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
			if len(lines) != 2 {
				t.Fatal("healthy apply must have one intent and one completion")
			}
			for i, line := range lines {
				var receipt guidanceReceipt
				if json.Unmarshal(line, &receipt) != nil || len(receipt.Targets) != 3 {
					t.Fatal("invalid writer receipt")
				}
				wantPhase := "intent"
				wantReason, wantWritten := "prepared", 0
				if i == 1 {
					wantPhase = "complete"
					wantReason, wantWritten = "written", 3
				}
				if receipt.Phase != wantPhase || receipt.Reason != wantReason || receipt.Written != wantWritten || receipt.Writer != "directive_sync_auto" || receipt.Trigger != "notify_tick" {
					t.Error("receipt origin or phase differs from the actual writer")
				}
				for _, target := range receipt.Targets {
					after, err := os.ReadFile(filepath.Join(root, target.Name))
					if err != nil || target.BeforeHash != guidanceHash(before[target.Name].data) || target.AfterHash != guidanceHash(after) || target.Written != (i == 1) {
						t.Error("receipt hashes do not bind actual before and written bytes")
					}
				}
			}
			for _, canary := range []string{root, "Private user prefix", "new directives"} {
				if bytes.Contains(data, []byte(canary)) {
					t.Error("receipt included private text or a project path")
				}
			}
		})
	}
}

func TestGuidancePlanCoreNoChangeAllowsDirtyTrackedGuidance(t *testing.T) {
	root := guidanceCoreFixture(t, true)
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Dirty user prefix\n\n"+RenderBlock("old directives")+"\n"), 0644); err != nil {
		t.Fatal("INVALID unchanged managed block")
	}
	before := guidanceCoreCapture(t, root)
	plan, err := PlanGuidance(root, "old directives", true, true)
	if err != nil {
		t.Fatal("INVALID no-change plan:", err)
	}
	if written, err := plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}); err != nil || written != 0 {
		t.Errorf("no-change plan unexpectedly refused or wrote: %d %v", written, err)
	}
	guidanceCoreUnchanged(t, root, before)
	if _, err := os.Stat(support.Path("guidance_writes.jsonl")); !os.IsNotExist(err) {
		t.Error("no-change plan created a write receipt")
	}
}

func TestGuidancePlanCoreInvalidOriginAndUnavailableReceipt(t *testing.T) {
	for _, arm := range []string{"origin", "receipt"} {
		t.Run(arm, func(t *testing.T) {
			root := guidanceCoreFixture(t, false)
			plan, err := PlanGuidance(root, "new directives", true, true)
			if err != nil {
				t.Fatal("INVALID plan:", err)
			}
			origin := WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}
			want := "origin_invalid"
			if arm == "origin" {
				origin.Writer = "PRIVATE_ORIGIN_CANARY"
			} else {
				want = "receipt_unavailable"
				if err := os.MkdirAll(support.Path("guidance_writes.jsonl"), 0700); err != nil {
					t.Fatal("INVALID unavailable receipt fixture")
				}
			}
			before := guidanceCoreCapture(t, root)
			written, err := plan.Apply(origin)
			if written != 0 || GuidanceWriteReason(err) != want || strings.Contains(err.Error(), "PRIVATE_ORIGIN_CANARY") {
				t.Errorf("invalid input wrote=%d reason=%s", written, GuidanceWriteReason(err))
			}
			guidanceCoreUnchanged(t, root, before)
		})
	}
}

func TestGuidancePlanCoreFiltersNeverExecute(t *testing.T) {
	for _, applied := range []bool{false, true} {
		name := "configured_unapplied"
		if applied {
			name = "applied_to_guidance"
		}
		t.Run(name, func(t *testing.T) {
			root := guidanceCoreFixture(t, true)
			marker := filepath.Join(root, "filter-executed")
			t.Setenv("GUIDANCE_FILTER_MARKER", marker)
			script := filepath.Join(root, "fake-filter.sh")
			if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'executed' > \"$GUIDANCE_FILTER_MARKER\"\nexit 1\n"), 0700); err != nil {
				t.Fatal("INVALID private filter fixture")
			}
			guidanceCoreGit(t, root, "config", "filter.synthetic.clean", script)
			guidanceCoreGit(t, root, "config", "filter.synthetic.process", script)
			if applied {
				if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("CLAUDE.md filter=synthetic\n"), 0600); err != nil {
					t.Fatal("INVALID applied filter fixture")
				}
			}
			before := guidanceCoreCapture(t, root)
			plan, err := PlanGuidance(root, "new directives", true, true)
			written := 0
			if err == nil {
				written, err = plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"})
			}
			if applied {
				if written != 0 || GuidanceWriteReason(err) != "guidance_git_state_unknown" {
					t.Errorf("applied filter wrote=%d reason=%s", written, GuidanceWriteReason(err))
				}
				guidanceCoreUnchanged(t, root, before)
			} else if err != nil || written != 3 {
				t.Errorf("unapplied filter should not block healthy writes: %d %v", written, err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Error("Git inspection executed the private configured filter")
			}
		})
	}
}
