package workbench

import "testing"

// A slot such as claude-10-1 (a second slot under the claude-10 account) must
// be recognized by its folder, whatever branch it sits on. Before the fix the
// name was read as a branch, so its lease (keyed claude-10-1) was never found
// and the list said "owner: unknown".
func TestSlotForDirAcceptsMultiSegmentSlots(t *testing.T) {
	repo := "/tmp/code/Commandem"
	cases := map[string]string{
		"claude-7":    "claude-7",
		"claude-10-1": "claude-10-1",
		"codex-4-1":   "codex-4-1",
	}
	for slot, want := range cases {
		dir := DirFor(repo, "Commandem", slot)
		if got := SlotForDir(repo, "Commandem", dir); got != want {
			t.Errorf("SlotForDir(%q) = %q, want %q", dir, got, want)
		}
	}
	// A non-slot folder name stays outside the pool.
	if got := SlotForDir(repo, "Commandem", DirFor(repo, "Commandem", "claude-store-listing-draft")); got != "" {
		t.Errorf("non-slot folder read as slot %q", got)
	}
}
