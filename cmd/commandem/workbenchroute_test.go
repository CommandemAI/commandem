package main

// Tests for the agent-message routing fix: an agent working inside a
// `commandem workbench` must be attributed to its BASE project, not treated
// as an independent one, when it posts to the board or stages an announce
// reply target. Diagnosed from real fleet evidence: 1725/1992 (86.6%) of
// board.jsonl messages carried a workbench project name (e.g.
// "Commandem-codex-hang-audit") as `from` instead of the base project.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// registerBaseAndWorkbench registers a base project and one workbench
// project tagged agent-worktree under a temp HOME, returning their working
// dirs.
func registerBaseAndWorkbench(t *testing.T, home, base, agent string) (baseDir, wbDir string) {
	t.Helper()
	baseDir = filepath.Join(home, base)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: base, WorkingDir: baseDir}); err != nil {
		t.Fatalf("register base: %v", err)
	}
	wbName := base + "-" + agent
	wbDir = filepath.Join(home, "worktrees", wbName)
	if err := os.MkdirAll(wbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name: wbName, WorkingDir: wbDir, Tags: []string{"agent-worktree"},
	}); err != nil {
		t.Fatalf("register workbench: %v", err)
	}
	return baseDir, wbDir
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// TestTellFromWorkbenchAttributesToBaseProject is the direct regression for
// the measured bug: `commandem tell` run from inside a workbench's cwd (no
// --from) must record the BASE project as the sender, with the workbench
// name carried separately for display -- never the workbench AS the sender,
// the "Commandem-codex-hang-audit -> Commandem" pattern from real board.jsonl.
func TestTellFromWorkbenchAttributesToBaseProject(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	_, wbDir := registerBaseAndWorkbench(t, home, "Commandem", "claude-a2aroute")
	other := filepath.Join(home, "Other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Other", WorkingDir: other}); err != nil {
		t.Fatalf("register Other: %v", err)
	}
	chdir(t, wbDir)

	if code, out := execVerb(t, "tell", "Other", "status update from the workbench"); code != 0 {
		t.Fatalf("tell failed (code %d): %s", code, out)
	}

	code, out := execVerb(t, "board", "Other", "--json")
	if code != 0 {
		t.Fatalf("board --json failed (code %d): %s", code, out)
	}
	var decoded struct {
		Messages []struct {
			From          string `json:"from"`
			FromWorkbench string `json:"from_workbench"`
			To            string `json:"to"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode board --json: %v\n%s", err, out)
	}
	if len(decoded.Messages) != 1 {
		t.Fatalf("want 1 message, got %d: %s", len(decoded.Messages), out)
	}
	m := decoded.Messages[0]
	if m.From != "Commandem" {
		t.Errorf("From = %q, want base project %q (regression: workbench attributed as its own project)", m.From, "Commandem")
	}
	if m.FromWorkbench != "Commandem-claude-a2aroute" {
		t.Errorf("FromWorkbench = %q, want %q (the workbench detail must not be lost)", m.FromWorkbench, "Commandem-claude-a2aroute")
	}
}

// TestTellFromWorkbenchShowsAsUnreadForBase is the end-to-end regression for
// the Opus audit finding on 02d4f03b, matching its hermetic repro exactly: a
// workbench's `tell` to its own base project normalizes From to the base
// (the fix above), but inbound()/UnreadCountsFor compared only the
// normalized From, so From=="Base" and To=="Base" made the message look
// like the base talking to itself -- it never showed as unread and never
// badged. That is precisely the dominant real pattern (86.6% of measured
// board traffic): agents would miss handoffs from their own lanes.
func TestTellFromWorkbenchShowsAsUnreadForBase(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	_, wbDir := registerBaseAndWorkbench(t, home, "Base", "codex")
	chdir(t, wbDir)

	if code, out := execVerb(t, "tell", "Base", "handoff: please review"); code != 0 {
		t.Fatalf("tell failed (code %d): %s", code, out)
	}

	code, out := execVerb(t, "board", "Base", "--unread", "--json")
	if code != 0 {
		t.Fatalf("board --unread --json failed (code %d): %s", code, out)
	}
	var decoded struct {
		Messages []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode board --json: %v\n%s", err, out)
	}
	if len(decoded.Messages) != 1 {
		t.Fatalf("Base's unread messages = %d, want 1 (a workbench's send to its own base must show as unread): %s", len(decoded.Messages), out)
	}
}

// TestTellExplicitFromIsNotNormalized proves the normalization only applies
// to AMBIENT cwd-inference, never to an explicit --from the caller typed --
// an explicit address is the "only when explicitly asked" exception.
func TestTellExplicitFromIsNotNormalized(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	registerBaseAndWorkbench(t, home, "Commandem", "claude-a2aroute")
	other := filepath.Join(home, "Other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Other", WorkingDir: other}); err != nil {
		t.Fatalf("register Other: %v", err)
	}
	chdir(t, other) // cwd is NOT the workbench; only --from names it

	if code, out := execVerb(t, "tell", "Other", "explicit workbench sender", "--from", "Commandem-claude-a2aroute"); code != 0 {
		t.Fatalf("tell failed (code %d): %s", code, out)
	}
	code, out := execVerb(t, "board", "Other", "--json")
	if code != 0 {
		t.Fatalf("board --json failed (code %d): %s", code, out)
	}
	if !strings.Contains(out, `"from": "Commandem-claude-a2aroute"`) {
		t.Errorf("an explicit --from naming a workbench must be honored verbatim, got: %s", out)
	}
}

// TestTellWorkbenchToOwnBaseIsAllowed proves a workbench reporting to its
// OWN base project is NOT refused as a self-post: the self-post guard must
// compare the RAW (pre-normalization) identities, because a workbench and
// its base are distinct registered projects, and "workbench reports status
// to its base's shared thread" is the dominant real-world use of `tell` from
// inside a workbench (the opposite bug would silently break the majority
// pattern while fixing the attribution one).
func TestTellWorkbenchToOwnBaseIsAllowed(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	_, wbDir := registerBaseAndWorkbench(t, home, "Commandem", "claude-a2aroute")
	chdir(t, wbDir)

	code, out := execVerb(t, "tell", "Commandem", "status: landed the routing fix")
	if code != 0 {
		t.Fatalf("a workbench posting to its own base must be allowed, got code %d: %s", code, out)
	}
}

// TestTellWorkbenchToItselfIsRefused proves the self-post guard still
// refuses a workbench literally addressing its own exact project name.
func TestTellWorkbenchToItselfIsRefused(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	_, wbDir := registerBaseAndWorkbench(t, home, "Commandem", "claude-a2aroute")
	chdir(t, wbDir)

	code, _ := execVerb(t, "tell", "Commandem-claude-a2aroute", "talking to myself")
	if code == 0 {
		t.Fatal("a project posting to its own exact identity must still be refused")
	}
}

// TestAnnounceFromProjectNormalizesToBase is the same fix applied to
// announce's reply-target addressing: when the live chat's project
// (COMMANDEM_CHAT_PROJECT, set by the app for a workbench's own chat pane)
// is a workbench, the staged record's from_project -- which AnnounceWatch's
// composed() uses to address a suggested reply -- must name the BASE
// project, so "reply to this note" opens the base project's main chat, not
// a workbench lane.
func TestAnnounceFromProjectNormalizesToBase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	registerBaseAndWorkbench(t, home, "Commandem", "claude-a2aroute")
	target := filepath.Join(home, "Target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Target", WorkingDir: target}); err != nil {
		t.Fatalf("register Target: %v", err)
	}

	t.Setenv("COMMANDEM_CHAT_AGENT", "claude")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "claude@11111111-1111-1111-1111-111111111111")
	t.Setenv("COMMANDEM_CHAT_PROJECT", "Commandem-claude-a2aroute")

	code, out := execVerb(t, "announce", "Target", "status from the workbench's chat", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("announce --dry-run --json failed (code %d): %s", code, out)
	}
	var decoded struct {
		FromProject string `json:"from_project"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode announce --json: %v\n%s", err, out)
	}
	if decoded.FromProject != "Commandem" {
		t.Errorf("from_project = %q, want base project %q (regression: reply would address the workbench lane instead of the main chat)", decoded.FromProject, "Commandem")
	}
}
