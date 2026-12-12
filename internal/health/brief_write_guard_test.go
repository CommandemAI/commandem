package health

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

var briefGuardNames = []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"}

const briefGuardProject = "guidance-write-fixture"
const briefGuardOld = "## Fixture directive\n\nKeep the old synthetic rule.\n"
const briefGuardNew = "## Fixture directive\n\nUse the new synthetic rule.\n"

type briefGuardFixture struct {
	repo, project string
	git           bool
}
type briefGuardFile struct {
	Exists   bool
	Mode     os.FileMode
	Modified int64
	Data     string
}
type briefGuardState struct {
	Files         map[string]briefGuardFile
	Index, Status string
}

func briefGuardWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal("INVALID guidance fixture parent:", err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal("INVALID guidance fixture write:", err)
	}
}
func briefGuardGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	flags := []string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com"}
	cmd := exec.Command("/usr/bin/git", append(flags, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "LANG=C", "LC_ALL=C"}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("INVALID private Git fixture %v: %v %s", args, err, raw)
	}
	return string(raw)
}
func briefGuardNewFixture(t *testing.T, nested, gitRepo, tracked bool) briefGuardFixture {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	t.Setenv("COMMANDEM_EMBED_URL", "")
	if support.Dir() != state {
		t.Fatal("INVALID support root escaped private fixture")
	}
	if memory.EmbedAvailable() {
		t.Fatal("INVALID fixture embedding backend must be disabled")
	}
	f := briefGuardFixture{repo: filepath.Join(home, "repo"), git: gitRepo}
	f.project = f.repo
	if nested {
		f.project = filepath.Join(f.repo, "nested", "project")
	}
	if err := os.MkdirAll(f.project, 0700); err != nil {
		t.Fatal(err)
	}
	briefGuardWrite(t, brief.DirectivesPath(), briefGuardOld)
	briefGuardWrite(t, filepath.Join(registry.Dir(), "guidance-fixture.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", briefGuardProject, f.project))
	block := brief.RenderBlock(brief.ComposeForProject(briefGuardProject, f.project, "", briefGuardOld))
	for _, name := range briefGuardNames {
		briefGuardWrite(t, filepath.Join(f.project, name), "# User-owned fixture prose\n\n"+block+"\n")
	}
	briefGuardWrite(t, filepath.Join(f.repo, "ordinary.txt"), "ordinary fixture\n")
	if gitRepo {
		briefGuardGit(t, f.repo, "init", "-b", "main")
		briefGuardGit(t, f.repo, "add", "--", "ordinary.txt")
		if tracked {
			for _, name := range briefGuardNames {
				briefGuardGit(t, f.repo, "add", "--", filepath.Join(f.project, name))
			}
		}
		briefGuardGit(t, f.repo, "commit", "-qm", "fixture baseline")
	}
	return f
}
func briefGuardSnapshot(t *testing.T, f briefGuardFixture) briefGuardState {
	t.Helper()
	s := briefGuardState{Files: map[string]briefGuardFile{}}
	for _, name := range briefGuardNames {
		path := filepath.Join(f.project, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			s.Files[name] = briefGuardFile{}
			continue
		}
		if err != nil {
			t.Fatal("INVALID fixture stat:", err)
		}
		if !info.Mode().IsRegular() {
			t.Fatal("INVALID unexpected guidance fixture type")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s.Files[name] = briefGuardFile{true, info.Mode(), info.ModTime().UnixNano(), string(raw)}
	}
	if f.git {
		s.Index = briefGuardGit(t, f.repo, "ls-files", "--stage", "-z")
		s.Status = briefGuardGit(t, f.repo, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	}
	return s
}
func briefGuardDirty(t *testing.T, f briefGuardFixture, name, kind string) {
	t.Helper()
	path := filepath.Join(f.project, name)
	if strings.Contains(kind, "deleted") {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	} else {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		briefGuardWrite(t, path, "LOCAL UNCOMMITTED GUIDANCE PROSE\n"+string(raw))
	}
	if strings.HasPrefix(kind, "staged") {
		briefGuardGit(t, f.project, "add", "--", path)
	}
	status := briefGuardGit(t, f.project, "status", "--porcelain=v1", "--", path)
	if strings.TrimSpace(status) == "" || !strings.Contains(status, name) {
		t.Fatal("INVALID dirty target was not delivered", status)
	}
	t.Logf("GUIDANCE_DIRTY_DELIVERY target=%s kind=%s nested=%t", name, kind, f.project != f.repo)
}
func briefGuardAssertPreserved(t *testing.T, f briefGuardFixture, before briefGuardState) {
	t.Helper()
	after := briefGuardSnapshot(t, f)
	for _, name := range briefGuardNames {
		if !reflect.DeepEqual(before.Files[name], after.Files[name]) {
			t.Errorf("GUIDANCE_DIRTY_WRITE: %s changed despite a dirty tracked guidance target", name)
		}
	}
	if before.Index != after.Index || before.Status != after.Status {
		t.Error("GUIDANCE_DIRTY_WRITE: fixture index/status changed")
	}
}
func briefGuardAssertRefreshed(t *testing.T, f briefGuardFixture) {
	t.Helper()
	for _, name := range briefGuardNames {
		raw, err := os.ReadFile(filepath.Join(f.project, name))
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		if !strings.Contains(s, "Use the new synthetic rule.") || strings.Contains(s, "Keep the old synthetic rule.") || !strings.Contains(s, "# User-owned fixture prose") {
			t.Errorf("GUIDANCE_HEALTHY_REFRESH: %s did not preserve prose and deliver new rule", name)
		}
	}
}
func briefGuardAddLesson(t *testing.T, label string, hour int) {
	t.Helper()
	_, err := memory.Add(memory.Entry{ID: "mem-guidance-" + label, Project: briefGuardProject, Text: label + " synthetic causal lesson", Source: "commit:fixture", CreatedAt: time.Date(2026, 10, 20, hour, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal("INVALID private memory fixture:", err)
	}
}
func briefGuardReseedLessonSnapshot(t *testing.T, f briefGuardFixture) {
	t.Helper()
	briefGuardAddLesson(t, "old", 1)
	block := brief.RenderBlock(brief.ComposeForProject(briefGuardProject, f.project, "", briefGuardOld))
	for _, name := range briefGuardNames {
		briefGuardWrite(t, filepath.Join(f.project, name), "# User-owned fixture prose\n\n"+block+"\n")
		briefGuardGit(t, f.repo, "add", "--", filepath.Join(f.project, name))
	}
	briefGuardGit(t, f.repo, "commit", "-qm", "fixture recorded lesson snapshot")
	briefGuardAddLesson(t, "new", 2)
	fresh := brief.RenderBlock(brief.ComposeForProject(briefGuardProject, f.project, "", briefGuardOld))
	if !strings.Contains(fresh, "new synthetic causal lesson") {
		t.Fatal("INVALID fresh lesson was not delivered")
	}
}

var briefGuardDirtyCases = []struct {
	name, target, kind string
	nested             bool
}{
	{"claude_unstaged", "CLAUDE.md", "unstaged", false},
	{"claude_staged", "CLAUDE.md", "staged", false},
	{"agents_unstaged", "AGENTS.md", "unstaged", false},
	{"agents_staged", "AGENTS.md", "staged", false},
	{"gemini_unstaged_last", "GEMINI.md", "unstaged", false},
	{"gemini_staged_last", "GEMINI.md", "staged", false},
	{"nested_gemini", "GEMINI.md", "unstaged", true},
	{"nested_claude_staged", "CLAUDE.md", "staged", true},
	{"nested_agents_deleted", "AGENTS.md", "deleted", true},
	{"nested_gemini_staged_deleted", "GEMINI.md", "staged-deleted", true},
}

func TestHealthBriefDirtyGuidanceRefusesAllWrites(t *testing.T) {
	for _, tc := range briefGuardDirtyCases {
		t.Run(tc.name, func(t *testing.T) {
			f := briefGuardNewFixture(t, tc.nested, true, true)
			briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
			briefGuardDirty(t, f, tc.target, tc.kind)
			before := briefGuardSnapshot(t, f)
			r := checkCLAUDEMDBrief(briefGuardProject, f.project)
			applied := applyFixBrief(briefGuardProject, f.project, &r)
			t.Logf("GUIDANCE_HEALTH_RESULT applied=%t status=%s fixable=%t message=%q", applied, r.Status, r.Fixable, r.Message)
			briefGuardAssertPreserved(t, f, before)
			if applied || r.Status != StatusFail || r.Fixable || !strings.Contains(strings.ToLower(r.Message), "dirty") {
				t.Errorf("GUIDANCE_DIRTY_HEALTH_NOT_DISCLOSED: applied=%t result=%+v", applied, r)
			}
		})
	}
}
func TestHealthBriefWriteGuardHealthyOpposites(t *testing.T) {
	for _, kind := range []string{"clean_tracked", "unrelated_dirty", "untracked_guidance", "nongit", "in_sync_dirty_prose"} {
		t.Run(kind, func(t *testing.T) {
			f := briefGuardNewFixture(t, false, kind != "nongit", kind != "untracked_guidance")
			if kind != "in_sync_dirty_prose" {
				briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
			}
			if kind == "unrelated_dirty" {
				briefGuardWrite(t, filepath.Join(f.repo, "ordinary.txt"), "unrelated uncommitted fixture\n")
			}
			if kind == "in_sync_dirty_prose" {
				briefGuardDirty(t, f, "CLAUDE.md", "unstaged")
			}
			before := briefGuardSnapshot(t, f)
			r := checkCLAUDEMDBrief(briefGuardProject, f.project)
			applied := applyFixBrief(briefGuardProject, f.project, &r)
			if r.Status != StatusPass || r.Fixable {
				t.Fatalf("GUIDANCE_HEALTHY_HEALTH_REFUSAL: applied=%t result=%+v", applied, r)
			}
			if kind == "in_sync_dirty_prose" {
				if applied {
					t.Error("in-sync plan reported writes")
				}
				briefGuardAssertPreserved(t, f, before)
			} else {
				if !applied {
					t.Error("healthy update did not apply")
				}
				briefGuardAssertRefreshed(t, f)
			}
		})
	}
}
func TestHealthBriefLessonsOnlyAreReadOnlyFreshness(t *testing.T) {
	for _, kind := range []string{"all_mirrors_old_lessons", "first_mirror_only_old_lessons"} {
		t.Run(kind, func(t *testing.T) {
			f := briefGuardNewFixture(t, false, true, true)
			briefGuardReseedLessonSnapshot(t, f)
			if kind == "first_mirror_only_old_lessons" {
				fresh := brief.RenderBlock(brief.ComposeForProject(briefGuardProject, f.project, "", briefGuardOld))
				for _, name := range []string{"AGENTS.md", "GEMINI.md"} {
					briefGuardWrite(t, filepath.Join(f.project, name), "# User-owned fixture prose\n\n"+fresh+"\n")
					briefGuardGit(t, f.repo, "add", "--", filepath.Join(f.project, name))
				}
				briefGuardGit(t, f.repo, "commit", "-qm", "fixture mixed recorded lesson snapshots")
			}
			before := briefGuardSnapshot(t, f)
			r := checkCLAUDEMDBrief(briefGuardProject, f.project)
			if r.Status != StatusPass || r.Fixable || !strings.Contains(strings.ToLower(r.Message), "lesson") {
				t.Errorf("GUIDANCE_LESSONS_ONLY_STALE: %+v", r)
			}
			if applyFixBrief(briefGuardProject, f.project, &r) {
				t.Error("GUIDANCE_LESSONS_ONLY_WRITE: health refreshed history without directive changes")
			}
			if r.Status != StatusPass || r.Fixable || !strings.Contains(strings.ToLower(r.Message), "lesson") {
				t.Errorf("GUIDANCE_LESSON_NOTE_LOST: %+v", r)
			}
			briefGuardAssertPreserved(t, f, before)
			// The same fixture must still expose genuine directive drift.
			briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
			r = checkCLAUDEMDBrief(briefGuardProject, f.project)
			if r.Status != StatusSkip || r.StatusReason != ReasonStale || !r.Fixable {
				t.Errorf("GUIDANCE_DIRECTIVE_DRIFT_HIDDEN: %+v", r)
			}
		})
	}
}
