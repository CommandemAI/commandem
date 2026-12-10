package agents

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Mission m-6b207f98 gap 5: the Codex chat floor gets the same lane-store
// grants as the Claude chat floor, and no broader.

// slotRepo makes a primary checkout on main and a linked worktree
// <repo>-claude-9 on agent/claude-9, the shape of a workbench slot.
func slotRepo(t *testing.T) (primary, slot, common string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	primary = filepath.Join(base, "proj")
	if err := os.MkdirAll(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, primary, "init", "-q", "-b", "main")
	gitRun(t, primary, "commit", "-q", "--allow-empty", "-m", "init")
	slot = filepath.Join(base, "proj-claude-9")
	gitRun(t, primary, "worktree", "add", "-q", "-b", "agent/claude-9", slot)
	return primary, slot, filepath.Join(primary, ".git")
}

func TestCodexSlotGetsOwnBranchNotTrunkOrAllRefs(t *testing.T) {
	_, slot, common := slotRepo(t)
	roots, note := codexSlotGitRoots(slot)
	has := map[string]bool{}
	for _, r := range roots {
		has[r] = true
	}
	for _, want := range []string{
		filepath.Join(common, "worktrees", "proj-claude-9"), filepath.Join(common, "objects"),
		filepath.Join(common, "refs", "heads", "agent", "claude-9"), filepath.Join(common, "refs", "heads", "agent", "claude-9.lock"),
		filepath.Join(common, "logs", "refs", "heads", "agent", "claude-9"),
		filepath.Join(common, "packed-refs"), filepath.Join(common, "packed-refs.lock"), filepath.Join(common, "packed-refs.new"),
	} {
		if !has[want] {
			t.Errorf("missing grant %s\nroots: %v", want, roots)
		}
	}
	for _, never := range []string{
		filepath.Join(common, "refs", "heads"), filepath.Join(common, "refs", "heads", "main"),
		filepath.Join(common, "config"), filepath.Join(common, "hooks"), common,
	} {
		if has[never] {
			t.Errorf("granted %s, broader than the Claude floor", never)
		}
	}
	if !strings.Contains(note, "agent/claude-9 is writable") || !strings.Contains(note, "config.worktree") {
		t.Errorf("disclosure does not name the grant and its gaps: %q", note)
	}
}

func TestCodexPackedTrunkWithholdsPackedRefs(t *testing.T) {
	primary, slot, common := slotRepo(t)
	gitRun(t, primary, "pack-refs", "--all")
	roots, note := codexSlotGitRoots(slot)
	for _, r := range roots {
		if r == filepath.Join(common, "packed-refs") || r == filepath.Join(common, "packed-refs.new") {
			t.Fatalf("packed-refs granted while the trunk is packed: %v", roots)
		}
	}
	if !strings.Contains(note, "packed-refs stays unwritable") {
		t.Fatalf("note: %q", note)
	}
}

func TestCodexPrimaryCheckoutGetsNoGitRoots(t *testing.T) {
	primary, _, _ := slotRepo(t)
	if roots, note := codexSlotGitRoots(primary); len(roots) != 0 || note != "" {
		t.Fatalf("primary checkout got %v %q", roots, note)
	}
}

// Parity: the Codex git grants equal what Claude's addSlotGit grants as
// roots and files, for the same slot. Claude's regex allow (other
// agent/<slot>-* branches) is the one thing Codex cannot express.
func TestCodexSlotGitMatchesClaudeSlotGit(t *testing.T) {
	_, slot, common := slotRepo(t)
	codex, _ := codexSlotGitRoots(slot)
	var claude claudeChatSandbox
	gitDir := filepath.Join(common, "worktrees", "proj-claude-9")
	if err := claude.addSlotGit(slot, gitDir, common); err != nil {
		t.Fatal(err)
	}
	want := append(append([]string{}, claude.roots...), claude.files...)
	sort.Strings(codex)
	sort.Strings(want)
	if strings.Join(codex, "\n") != strings.Join(want, "\n") {
		t.Fatalf("Codex and Claude slot git grants differ\ncodex:\n%s\nclaude:\n%s", strings.Join(codex, "\n"), strings.Join(want, "\n"))
	}
}

func TestCodexLaneRootsIncludeTheLaneStores(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	_, slot, _ := slotRepo(t)
	roots, note := codexLaneWritableRoots(slot)
	stores, err := laneStoreGrantList()
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, r := range roots {
		has[r] = true
	}
	for _, want := range append(append([]string{}, stores.Dirs...), stores.Files...) {
		if !has[want] {
			t.Errorf("lane store %s not granted", want)
		}
	}
	if has[support] || has[canonicalOr(support)] {
		t.Error("the whole support directory was granted")
	}
	if !strings.Contains(note, "lane stores") {
		t.Errorf("note does not disclose the lane stores: %q", note)
	}
}

// The app-server turn actually carries the grants, and only while sandboxed.
func TestCodexTurnSandboxCarriesTheLaneGrants(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	_, slot, common := slotRepo(t)
	policy, note := codexTurnSandbox(slot, false)
	roots, _ := policy["writableRoots"].([]string)
	if policy["type"] != "workspaceWrite" || len(roots) < 2 || roots[0] != slot {
		t.Fatalf("policy %v", policy)
	}
	joined := strings.Join(roots, "\n")
	if !strings.Contains(joined, filepath.Join(common, "objects")) || !strings.Contains(joined, "squadrons") {
		t.Fatalf("turn sandbox lacks the git and lane grants:\n%s", joined)
	}
	if policy["networkAccess"] != false || note == "" {
		t.Fatalf("network %v note %q", policy["networkAccess"], note)
	}
	if lifted, n := codexTurnSandbox(slot, true); lifted["type"] != "dangerFullAccess" || n != "" {
		t.Fatalf("lifted %v %q", lifted, n)
	}
}
