package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fable LAND-WITH-CONDITIONS on bc4e0faa8 (67.75).

// (1) The session approve-all exit must not skip a named or publishing hit.
func TestFullApproveAllKeepsNamedEntries(t *testing.T) {
	for _, cmd := range []string{
		"vercel deploy --prod",
		"find ~ -delete",
		"mv ~ /tmp/gone",
		"gh api -X PATCH repos/o/r -f visibility=public",
	} {
		t.Run(cmd, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, true, "")
			f.g.approveAll = true
			if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision == "allow" {
				t.Fatalf("FULL_APPROVE_ALL_SKIPPED_NAMED: %q -> %+v", cmd, d)
			}
		})
	}
}

// (2) A file tool writing a protected path stops like the shell form does.
func TestFullFileToolProtectedPathsStop(t *testing.T) {
	home, _ := os.UserHomeDir()
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	for _, p := range []string{
		filepath.Join(f.root, ".git", "hooks", "pre-commit"),
		filepath.Join(f.root, ".git", "config"),
		filepath.Join(f.root, ".claude", "settings.json"),
		filepath.Join(home, ".gitconfig"),
		filepath.Join(home, ".zshrc"),
	} {
		for _, tool := range []string{"Write", "Edit"} {
			if d := f.ask(t, tool, map[string]string{"file_path": p, "content": "x", "old_string": "a", "new_string": "b"}); d.Decision == "allow" {
				t.Errorf("FULL_FILE_TOOL_PROTECTED_ALLOWED: %s %s -> %+v", tool, p, d)
			}
		}
	}
}

// No owner can answer in an agent run: a named hit is refused and named.
func TestFullNamedEntryRefusedNamedInAgentRun(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	d := f.ask(t, "Bash", map[string]string{"command": "rm -rf ~"})
	if d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") || !strings.Contains(d.Reason, "approval:wipe") {
		t.Fatalf("FULL_NAMED_AGENT_RUN: %+v", d)
	}
}

// A prefix lift of `git reset` does not lift the named entry critical-rm.
func TestFullGitResetPrefixLiftDoesNotCoverResetHard(t *testing.T) {
	got := fullFloorObserve(t, mcClaude, "git -C /tmp/r reset --hard", "unsafe_allow = [\"git reset\"]", "")
	if got.Outcome == mcAllow {
		t.Fatalf("FULL_PREFIX_LIFT_COVERED_NAMED: %+v", got)
	}
}

// Fable re-review (A): approve-all outside Custom auto keeps named entries.
func TestApproveAllGuardedKeepsNamedEntries(t *testing.T) {
	for _, cmd := range []string{"vercel deploy --prod", "find ~ -delete", "gh api -X PATCH repos/o/r -f visibility=public"} {
		t.Run(cmd, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyGuarded, false, "")
			f.g.approveAll = true
			if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision == "allow" {
				t.Fatalf("APPROVE_ALL_GUARDED_SKIPPED_NAMED: %q -> %+v", cmd, d)
			}
		})
	}
}

// (B) The engine approve-all block names the same entries.
func TestApproveAllEngineBlockNamesProtected(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range []string{"vercel deploy --prod", "find ~ -delete", "gh api -X PATCH repos/o/r -f visibility=public", "mv ~ /tmp/gone"} {
		if why := approveAllEngineBlock(cmd, nil, dir); why == "" {
			t.Errorf("ENGINE_APPROVE_ALL_MISSED: %q", cmd)
		}
	}
	home, _ := os.UserHomeDir()
	if why := approveAllEngineBlock("", []string{filepath.Join(home, ".zshrc")}, dir); why == "" {
		t.Error("ENGINE_APPROVE_ALL_MISSED_PATH: ~/.zshrc")
	}
	if why := approveAllEngineBlock("go test ./...", nil, dir); why != "" {
		t.Errorf("ENGINE_APPROVE_ALL_OVERBLOCKED: %q", why)
	}
}

// (E) No owner can answer: unattended and plugin refuse, naming the entry.
func TestFullNamedEntryRefusedNamedUnattendedAndPlugin(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.approvalPosture.unattended = true
	if d := f.ask(t, "Bash", map[string]string{"command": "rm -rf ~"}); d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") || !strings.Contains(d.Reason, "approval:wipe") {
		t.Fatalf("FULL_NAMED_UNATTENDED: %+v", d)
	}
	f2 := newFullAccessFixture(t, AutonomyFull, true, "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if d := f2.ask(t, "Bash", map[string]string{"command": "rm -rf ~"}); d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") || !strings.Contains(d.Reason, "approval:wipe") {
		t.Fatalf("FULL_NAMED_PLUGIN: %+v", d)
	}
}

// The same glued forms through the Claude gate and the engine block.
func TestApproveAllGluedFieldFlagsStop(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range []string{
		"gh api -X PATCH repos/o/r --field=visibility=$V",
		"gh api -X PATCH repos/o/r -fvisibility=$V",
		"gh api -X PATCH repos/o/r -Fvisibility=@v.txt",
		"gh api -X PATCH repos/o/r --raw-field=private=$P",
	} {
		if why := approveAllEngineBlock(cmd, nil, dir); why == "" {
			t.Errorf("ENGINE_GLUED_FIELD_MISSED: %q", cmd)
		}
		f := newFullAccessFixture(t, AutonomyGuarded, false, "")
		f.g.approveAll = true
		if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision == "allow" {
			t.Errorf("GATE_GLUED_FIELD_ALLOWED: %q -> %+v", cmd, d)
		}
	}
}
