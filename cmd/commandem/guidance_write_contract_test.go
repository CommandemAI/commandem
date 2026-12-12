package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

const guidanceContractProject = "guidance-contract-fixture"
const guidanceContractPrivate = "SYNTHETIC_GUIDANCE_PRIVATE_PAYLOAD_20261020"

var guidanceContractNames = []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"}

type guidanceContractFixture struct {
	dir, directives, original string
}

type guidanceContractFile struct {
	Bytes    string
	Mode     os.FileMode
	Modified int64
}

func guidanceContractGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com"}
	cmd := exec.Command("/usr/bin/git", append(base, args...)...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal("INVALID_GUIDANCE_GIT", args, err, string(data))
	}
	return string(data)
}

func guidanceContractMemory(t *testing.T, era string) {
	t.Helper()
	for i := 0; i < 3; i++ {
		hour := i
		if era == "new" {
			hour += 10
		}
		_, err := memory.Add(memory.Entry{ID: fmt.Sprintf("mem-guidance-contract-%s-%d", era, i), Project: guidanceContractProject,
			Text: fmt.Sprintf("%s synthetic causal lesson %d %s", era, i, guidanceContractPrivate), Source: "commit:fixture",
			CreatedAt: time.Date(2026, 10, 19, hour, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal("INVALID_GUIDANCE_MEMORY", err)
		}
	}
}

func guidanceContractNew(t *testing.T) guidanceContractFixture {
	t.Helper()
	home, root := t.TempDir(), t.TempDir()
	for key, value := range map[string]string{"HOME": home, "USERPROFILE": home, "CFFIXED_USER_HOME": home,
		"COMMANDEM_HOME": root, "COMMANDEM_SUPPORT_DIR": root, "POLARIS_HOME": "", "COMMANDEM_EMBED_MODEL": "",
		"COMMANDEM_EMBED_URL": "", "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_NO_ROADMAP_AUTOSYNC": "1"} {
		t.Setenv(key, value)
	}
	if memory.EmbedAvailable() {
		t.Fatal("INVALID_GUIDANCE_EMBED_BACKEND")
	}
	tools := t.TempDir()
	for _, name := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "open", "osascript"} {
		body := "#!/bin/sh\nprintf 'called\\n' >> \"$HOME/guidance-provider-called\"\nexit 97\n"
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0700); err != nil {
			t.Fatal("INVALID_GUIDANCE_SENTINEL", err)
		}
	}
	t.Setenv("PATH", tools+":/usr/bin:/bin:/usr/sbin:/sbin")
	if err := os.WriteFile(filepath.Join(tools, "gh"), []byte(`#!/bin/sh
if [ "$*" = "repo view example/guidance --json visibility" ]; then
    printf '{"visibility":"PRIVATE"}\n'
else
    printf 'called\n' >> "$HOME/guidance-provider-called"
    exit 97
fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	dir := seedDirectiveSyncProject(t, guidanceContractProject)
	guidanceContractGit(t, dir, "config", "remote.origin.url", "https://github.com/example/guidance.git")
	directives := "## Always applies\n\nKeep the synthetic contract local.\n"
	if err := os.WriteFile(brief.DirectivesPath(), []byte(directives), 0600); err != nil {
		t.Fatal("INVALID_GUIDANCE_DIRECTIVES", err)
	}
	guidanceContractMemory(t, "old")
	original := "# Synthetic guidance\n\nUser prefix, preserved.\n\n" + brief.RenderBlock(brief.ComposeForProject(guidanceContractProject, dir, "", directives)) + "\n\nUser suffix, preserved.\n"
	for _, name := range guidanceContractNames {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(original), 0600); err != nil {
			t.Fatal("INVALID_GUIDANCE_TARGET", err)
		}
	}
	guidanceContractGit(t, dir, "init", "-b", "main")
	guidanceContractGit(t, dir, "add", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")
	guidanceContractGit(t, dir, "commit", "-qm", "synthetic guidance baseline")
	if strings.TrimSpace(guidanceContractGit(t, dir, "status", "--porcelain", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")) != "" {
		t.Fatal("INVALID_GUIDANCE_BASE_NOT_CLEAN")
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal("INVALID_GUIDANCE_PREFERENCES", err)
	}
	prefs.DirectiveSync = "auto"
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal("INVALID_GUIDANCE_PREFERENCES", err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(home, "guidance-provider-called")); !os.IsNotExist(err) {
			t.Error("INVALID_GUIDANCE_PROVIDER_CALLED")
		}
	})
	return guidanceContractFixture{dir: dir, directives: directives, original: original}
}

func guidanceContractFiles(t *testing.T, f guidanceContractFixture) map[string]guidanceContractFile {
	t.Helper()
	result := map[string]guidanceContractFile{}
	for _, name := range guidanceContractNames {
		path := filepath.Join(f.dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			t.Fatal("INVALID_GUIDANCE_TARGET_TYPE", name, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal("INVALID_GUIDANCE_TARGET_READ", name, err)
		}
		result[name] = guidanceContractFile{string(data), info.Mode(), info.ModTime().UnixNano()}
	}
	return result
}

func guidanceContractDirectiveChange(t *testing.T, f guidanceContractFixture) {
	t.Helper()
	if err := os.WriteFile(brief.DirectivesPath(), []byte(f.directives+"\n## Contract treatment\n\nDeliver the exact synthetic directive.\n"), 0600); err != nil {
		t.Fatal("INVALID_GUIDANCE_DIRECTIVE_CHANGE", err)
	}
}

func guidanceContractDirty(t *testing.T, f guidanceContractFixture) {
	t.Helper()
	path := filepath.Join(f.dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("DIRTY USER PREFIX\n"+f.original), 0600); err != nil {
		t.Fatal("INVALID_GUIDANCE_DIRTY_DELIVERY", err)
	}
	status := guidanceContractGit(t, f.dir, "status", "--porcelain", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")
	if status != " M CLAUDE.md\n" {
		t.Fatal("INVALID_GUIDANCE_DIRTY_IDENTITY", status)
	}
}

// A refusal is a legitimate candidate outcome. Only a parser/usage error is an
// invalid delivery; safe refusal must not be mistaken for fixture failure.
func guidanceContractInvoke(t *testing.T, f guidanceContractFixture, writer string) {
	t.Helper()
	switch writer {
	case "brief_apply":
		code, out := execVerb(t, "brief", guidanceContractProject, "--apply")
		if code != 0 && code != 1 {
			t.Fatal("INVALID_GUIDANCE_BRIEF_DELIVERY", code, out)
		}
	case "health_claudemd_fix":
		result := health.Result{Name: "claudemd_brief", Status: health.StatusFail, Fixable: true}
		_ = health.ApplyFix(guidanceContractProject, f.dir, &result)
	case "directive_sync_auto":
		if err := checkDirectiveSync((&captureSender{}).send); err != nil {
			// Prospective guarded writers may return an honest refusal error.
			t.Log("GUIDANCE_WRITER_RETURNED_ERROR directive_sync_auto")
		}
	default:
		t.Fatal("INVALID_GUIDANCE_WRITER", writer)
	}
}

// FIRST baseline: exactly three writer leaves and exactly nine preservation
// assertions. All entrypoints receive one actually dirty tracked target and a
// genuine source change. No new product API is referenced by this instrument.
func TestGuidanceWriteDirtyProjectContract(t *testing.T) {
	for _, writer := range []string{"brief_apply", "health_claudemd_fix", "directive_sync_auto"} {
		t.Run(writer, func(t *testing.T) {
			f := guidanceContractNew(t)
			guidanceContractMemory(t, "new")
			guidanceContractDirectiveChange(t, f)
			guidanceContractDirty(t, f)
			before := guidanceContractFiles(t, f)
			guidanceContractInvoke(t, f, writer)
			after := guidanceContractFiles(t, f)
			for _, name := range guidanceContractNames {
				if after[name] != before[name] {
					t.Errorf("GUIDANCE_DIRTY_PROJECT_REWRITE writer=%s target=%s", writer, name)
				}
			}
		})
	}
}

func TestGuidanceWriteCleanSourceOpposites(t *testing.T) {
	for _, writer := range []string{"brief_apply", "health_claudemd_fix", "directive_sync_auto"} {
		t.Run(writer, func(t *testing.T) {
			f := guidanceContractNew(t)
			guidanceContractDirectiveChange(t, f)
			before := guidanceContractFiles(t, f)
			guidanceContractInvoke(t, f, writer)
			for name, got := range guidanceContractFiles(t, f) {
				if got.Bytes == before[name].Bytes || !strings.Contains(got.Bytes, "Deliver the exact synthetic directive.") ||
					!strings.Contains(got.Bytes, "User prefix, preserved.") || !strings.Contains(got.Bytes, "User suffix, preserved.") {
					t.Errorf("GUIDANCE_CLEAN_WRITER_NOT_DELIVERED writer=%s target=%s", writer, name)
				}
			}
		})
	}
}

func TestGuidanceWriteReadOnlyOpposites(t *testing.T) {
	for _, arm := range []string{"brief_dry_run", "health_read", "notify_ask", "notify_off", "notify_auto_handled"} {
		t.Run(arm, func(t *testing.T) {
			f := guidanceContractNew(t)
			if arm == "notify_auto_handled" {
				if err := checkDirectiveSync((&captureSender{}).send); err != nil {
					t.Fatal("INVALID_GUIDANCE_PRIME", err)
				}
			}
			guidanceContractMemory(t, "new")
			if arm != "notify_auto_handled" {
				guidanceContractDirectiveChange(t, f)
			}
			before := guidanceContractFiles(t, f)
			switch arm {
			case "brief_dry_run":
				if code, _ := execVerb(t, "brief", guidanceContractProject); code != 0 {
					t.Fatal("INVALID_GUIDANCE_DRYRUN", code)
				}
			case "health_read":
				_ = health.RunProjectChecks(registry.ProjectConfig{Name: guidanceContractProject, WorkingDir: f.dir})
			default:
				if arm != "notify_auto_handled" {
					prefs, err := support.LoadPreferences()
					if err != nil {
						t.Fatal(err)
					}
					prefs.DirectiveSync = strings.TrimPrefix(arm, "notify_")
					if err := support.SavePreferences(prefs); err != nil {
						t.Fatal(err)
					}
				}
				if err := checkDirectiveSync((&captureSender{}).send); err != nil {
					t.Fatal("INVALID_GUIDANCE_NOTIFY_READ", err)
				}
			}
			if !reflect.DeepEqual(before, guidanceContractFiles(t, f)) {
				t.Error("GUIDANCE_READONLY_TARGET_WRITE", arm)
			}
		})
	}
}

func TestGuidanceWriteLessonsPolicy(t *testing.T) {
	for _, arm := range []string{"health_freshness", "health_forced_fix", "notify_unhandled_lessons", "health_directive_change", "notify_directive_change", "explicit_refresh"} {
		t.Run(arm, func(t *testing.T) {
			f := guidanceContractNew(t)
			before := guidanceContractFiles(t, f)
			oldHash := brief.ContentHash(f.directives, brief.LoadModuleConfig())
			guidanceContractMemory(t, "new")
			if oldHash != brief.ContentHash(f.directives, brief.LoadModuleConfig()) {
				t.Fatal("INVALID_GUIDANCE_LESSON_HASH_CHANGED")
			}
			if strings.HasSuffix(arm, "directive_change") {
				guidanceContractDirectiveChange(t, f)
			}
			switch arm {
			case "health_freshness":
				project := health.RunProjectChecks(registry.ProjectConfig{Name: guidanceContractProject, WorkingDir: f.dir})
				found := false
				for _, c := range project.Checks {
					if c.Name == "claudemd_brief" {
						found = true
						if c.Status != health.StatusPass || c.Fixable {
							t.Error("GUIDANCE_LESSON_ONLY_HEALTH_STALE")
						}
					}
				}
				if !found {
					t.Fatal("INVALID_GUIDANCE_HEALTH_CHECK_ABSENT")
				}
			case "health_forced_fix", "health_directive_change":
				guidanceContractInvoke(t, f, "health_claudemd_fix")
			case "notify_unhandled_lessons", "notify_directive_change":
				guidanceContractInvoke(t, f, "directive_sync_auto")
			case "explicit_refresh":
				guidanceContractInvoke(t, f, "brief_apply")
			}
			after := guidanceContractFiles(t, f)
			for _, name := range guidanceContractNames {
				got := after[name]
				if arm == "explicit_refresh" {
					if !strings.Contains(got.Bytes, "new synthetic causal lesson 2") || strings.Contains(got.Bytes, "old synthetic causal lesson") {
						t.Errorf("GUIDANCE_EXPLICIT_REFRESH_MISSING target=%s", name)
					}
				} else if strings.HasSuffix(arm, "directive_change") {
					if !strings.Contains(got.Bytes, "Deliver the exact synthetic directive.") || !strings.Contains(got.Bytes, "old synthetic causal lesson 2") || strings.Contains(got.Bytes, "new synthetic causal lesson") {
						t.Errorf("GUIDANCE_AUTOMATIC_LESSONS_REFRESH target=%s", name)
					}
				} else if got != before[name] {
					t.Errorf("GUIDANCE_LESSONS_ONLY_REWRITE target=%s", name)
				}
			}
		})
	}
}

// Parse-only receipt contract: no new production identifier is needed to see
// absence/privacy/schema RED on current source. Run separately from the first
// exactly-nine dirty-target assertions.
func TestGuidanceWriteReceipts(t *testing.T) {
	for _, writer := range []string{"brief_apply", "health_claudemd_fix", "directive_sync_auto"} {
		t.Run(writer, func(t *testing.T) {
			f := guidanceContractNew(t)
			guidanceContractDirectiveChange(t, f)
			before := guidanceContractFiles(t, f)
			guidanceContractInvoke(t, f, writer)
			after := guidanceContractFiles(t, f)
			path := support.Path("guidance_writes.jsonl")
			data, err := os.ReadFile(path)
			if os.IsNotExist(err) {
				t.Error("GUIDANCE_WRITE_RECEIPT_ABSENT", writer)
				return
			}
			if err != nil {
				t.Fatal("INVALID_GUIDANCE_RECEIPT_READ", err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Error("GUIDANCE_RECEIPT_MODE_NOT_PRIVATE")
			}
			for _, value := range []string{f.dir, guidanceContractProject, guidanceContractPrivate, "old synthetic causal lesson", "Keep the synthetic contract local.", "User prefix, preserved."} {
				if bytes.Contains(data, []byte(value)) {
					t.Error("GUIDANCE_RECEIPT_PRIVATE_CONTENT")
				}
			}
			// The product hashes the Git-resolved root; macOS TMPDIR sits under
			// the /var -> /private/var symlink, so resolve before hashing.
			scopeDir := filepath.Clean(f.dir)
			if resolved, rerr := filepath.EvalSymlinks(scopeDir); rerr == nil {
				scopeDir = resolved
			}
			hash := sha256.Sum256([]byte(scopeDir))
			wantScope := hex.EncodeToString(hash[:])
			phases := map[string]int{}
			operationID := ""
			scanner := bufio.NewScanner(bytes.NewReader(data))
			for scanner.Scan() {
				var row struct {
					Schema      int    `json:"schema_version"`
					TS          string `json:"ts"`
					OperationID string `json:"operation_id"`
					Writer      string `json:"writer"`
					Trigger     string `json:"trigger"`
					Scope       string `json:"scope_sha256"`
					Phase       string `json:"phase"`
					Reason      string `json:"reason"`
					Written     int    `json:"written"`
					Targets     []struct {
						Name         string `json:"name"`
						Action       string `json:"action"`
						BeforeExists bool   `json:"before_exists"`
						Before       string `json:"before_sha256"`
						After        string `json:"intended_after_sha256"`
						Written      bool   `json:"written"`
					} `json:"targets"`
				}
				decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(&row); err != nil {
					t.Error("GUIDANCE_RECEIPT_SCHEMA", err)
					continue
				}
				if row.Schema != 1 || row.Writer != writer || row.Scope != wantScope || len(row.Targets) != 3 {
					t.Error("GUIDANCE_RECEIPT_IDENTITY")
				}
				if _, err := time.Parse(time.RFC3339Nano, row.TS); err != nil {
					t.Error("GUIDANCE_RECEIPT_TIMESTAMP")
				}
				id, err := hex.DecodeString(row.OperationID)
				if err != nil || len(id) != 16 {
					t.Error("GUIDANCE_RECEIPT_OPERATION_ID")
				}
				if operationID == "" {
					operationID = row.OperationID
				} else if row.OperationID != operationID {
					t.Error("GUIDANCE_RECEIPT_CHANGED_OPERATION")
				}
				wantTrigger := map[string]string{"brief_apply": "explicit", "health_claudemd_fix": "health_fix", "directive_sync_auto": "notify_tick"}[writer]
				if row.Trigger != wantTrigger || row.Reason == "" {
					t.Error("GUIDANCE_RECEIPT_ORIGIN_REASON")
				}
				phases[row.Phase]++
				if row.Phase == "complete" && row.Written != 3 {
					t.Error("GUIDANCE_RECEIPT_WRITTEN_COUNT")
				}
				seen := map[string]bool{}
				for _, target := range row.Targets {
					if !strings.HasSuffix(target.Name, ".md") || (target.Name != "CLAUDE.md" && target.Name != "AGENTS.md" && target.Name != "GEMINI.md") || seen[target.Name] {
						t.Error("GUIDANCE_RECEIPT_TARGET_NAME")
					}
					seen[target.Name] = true
					if !target.BeforeExists || len(target.Before) != 64 || len(target.After) != 64 || target.Action != "update" {
						t.Error("GUIDANCE_RECEIPT_TARGET_PROJECTION")
					}
					old, oldFound := before[target.Name]
					final, finalFound := after[target.Name]
					oldHash := sha256.Sum256([]byte(old.Bytes))
					finalHash := sha256.Sum256([]byte(final.Bytes))
					if !oldFound || !finalFound || target.Before != hex.EncodeToString(oldHash[:]) || target.After != hex.EncodeToString(finalHash[:]) {
						t.Error("GUIDANCE_RECEIPT_TARGET_HASH_NOT_ACTUAL")
					}
					if target.Written != (row.Phase == "complete") {
						t.Error("GUIDANCE_RECEIPT_TARGET_WRITTEN")
					}
				}
			}
			if err := scanner.Err(); err != nil {
				t.Fatal("INVALID_GUIDANCE_RECEIPT_SCAN", err)
			}
			if phases["intent"] != 1 || phases["complete"] != 1 || len(phases) != 2 {
				t.Error("GUIDANCE_RECEIPT_PHASE_SEQUENCE")
			}
		})
	}
}

// A separately frozen candidate regression: preview must retain the established
// malformed-marker refusal even though it does not call the mutating Apply.
func TestGuidanceWriteDryRunMalformedMarkers(t *testing.T) {
	for _, arm := range []string{"valid_stale", "malformed_last"} {
		t.Run(arm, func(t *testing.T) {
			f := guidanceContractNew(t)
			guidanceContractDirectiveChange(t, f)
			if arm == "malformed_last" {
				data := "User prefix before malformed managed boundary.\n" + brief.StartMarker + "\nUnclosed synthetic managed block.\n"
				if err := os.WriteFile(filepath.Join(f.dir, "GEMINI.md"), []byte(data), 0600); err != nil {
					t.Fatal("INVALID_GUIDANCE_DRYRUN_MARKER_DELIVERY", err)
				}
			}
			before := guidanceContractFiles(t, f)
			code, out := execVerb(t, "brief", guidanceContractProject)
			if !reflect.DeepEqual(before, guidanceContractFiles(t, f)) {
				t.Error("GUIDANCE_DRYRUN_REWROTE_PREIMAGE", arm)
			}
			if arm == "valid_stale" {
				if code != 0 || !strings.Contains(out, "would write") {
					t.Errorf("GUIDANCE_VALID_DRYRUN_NOT_DELIVERED exit=%d output=%q", code, out)
				}
			} else {
				lower := strings.ToLower(out)
				namedRefusal := strings.Contains(out, "GEMINI.md") && (strings.Contains(lower, "skip") || strings.Contains(lower, "marker"))
				if code != 1 || !namedRefusal {
					t.Errorf("GUIDANCE_MALFORMED_DRYRUN_FALSE_SUCCESS exit=%d output=%q", code, out)
				}
			}
		})
	}
}
