package agents

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Sandbox review 2026-12-09, findings 1 and 2: the chat floor granted the
// whole Commandem support folder. Another account's home under
// agent-accounts/ was writable there, so a confined chat could plant a
// settings.json or hook that runs when THAT account's chat starts, and
// agent-accounts.toml, approvals/ and settings.toml were writable too. The
// floor now grants only the lane stores the lane verbs need. The control
// rows (own home, board, receipts) must stay writable so the check can tell
// a narrowed floor from a floor that refuses everything.
func TestClaudeChatFloorSupportOnlyLaneStores(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, support := floorTestEnv(t)
	own := filepath.Join(support, "agent-accounts", "claude", "own")
	other := filepath.Join(support, "agent-accounts", "claude", "other")
	work := filepath.Join(home, "Code", "proj")
	for _, d := range []string{own, filepath.Join(other, "hooks"), filepath.Join(support, "approvals"), work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"default", "plan"} {
		t.Run(mode, func(t *testing.T) {
			f := newFloorProbe(t, prepareFloor(t, ChatOpts{WorkingDir: work, Mode: mode, AgentHome: own}))
			for _, path := range []string{
				filepath.Join(other, "settings.json"),
				filepath.Join(other, "hooks", "start.sh"),
				filepath.Join(other, "CLAUDE.md"),
				filepath.Join(support, "agent-accounts.toml"),
				filepath.Join(support, "approvals", "a.json"),
				filepath.Join(support, "settings.toml"),
				filepath.Join(support, "policy.toml"),
				filepath.Join(support, "new-store.json"),
			} {
				if err := f.write(path); err == nil {
					t.Errorf("floor allowed a support write it must refuse: %s", path)
				}
			}
			if err := f.write(filepath.Join(own, "projects", "s.jsonl")); err != nil {
				t.Errorf("floor refused the chat's own account home: %v", err)
			}
			if mode == "plan" {
				return
			}
			for _, path := range []string{
				filepath.Join(support, "board", "note.json"),
				filepath.Join(support, "receipts.jsonl"),
			} {
				if err := f.write(path); err != nil {
					t.Errorf("floor refused a lane store write %s: %v", path, err)
				}
			}
		})
	}
}
