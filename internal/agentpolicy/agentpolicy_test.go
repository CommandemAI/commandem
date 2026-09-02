package agentpolicy

import (
	"strings"
	"testing"
)

// TestHardFloorIsSubsetOfDenylist pins the partition invariant IN this package
// (the phase-298 goal: the floor is independently auditable here, not only via
// the agents re-export). Every hard-floor entry must be a real denylist entry.
func TestHardFloorIsSubsetOfDenylist(t *testing.T) {
	set := map[string]bool{}
	for _, e := range RiskyToolDenylist {
		set[e] = true
	}
	for entry := range HardFloor {
		if !set[entry] {
			t.Errorf("hard-floor entry %q is not in RiskyToolDenylist (partition broken)", entry)
		}
	}
	if len(HardFloor) == 0 || len(RiskyToolDenylist) <= len(HardFloor) {
		t.Errorf("expected a non-empty liftable remainder: %d floor entries, %d hard", len(RiskyToolDenylist), len(HardFloor))
	}
}

// TestEffectiveDenylistWith covers the three escape-hatch outcomes: a liftable
// entry is lifted, a hard-floor entry is refused (never lifted), and a typo is
// reported unknown.
func TestEffectiveDenylistWith(t *testing.T) {
	// --allow-web lifts only the web-fetch subset.
	dl := EffectiveDenylist(true)
	for _, w := range []string{"WebFetch", "Bash(curl:*)", "Bash(wget:*)"} {
		if contains(dl, w) {
			t.Errorf("--allow-web should lift %q", w)
		}
	}
	// A liftable entry named via --allow is lifted; a hard-floor one is refused.
	_, lifted, refused, unknown := EffectiveDenylistWith(false, []string{"git push", "ssh", "not-a-tool"})
	if !contains(lifted, "Bash(git push:*)") {
		t.Errorf("git push should be liftable, lifted=%v", lifted)
	}
	if !contains(refused, "Bash(ssh:*)") {
		t.Errorf("ssh is hard floor, must be refused not lifted (refused=%v)", refused)
	}
	if !contains(unknown, "not-a-tool") {
		t.Errorf("a typo must be reported unknown, unknown=%v", unknown)
	}
	// The default floor never lifts anything.
	full := EffectiveDenylist(false)
	if len(full) != len(RiskyToolDenylist) {
		t.Errorf("default floor must equal the full denylist: %d vs %d", len(full), len(RiskyToolDenylist))
	}
}

// TestMatchers checks that elevated vs floor matching are disjoint and
// word-boundary aware.
func TestMatchers(t *testing.T) {
	if _, ok := MatchElevatedTool("Bash", "git push origin main"); !ok {
		t.Error("git push must match as elevated (liftable)")
	}
	if _, ok := MatchElevatedTool("Bash", "ssh host"); ok {
		t.Error("ssh is hard floor, must NOT match elevated")
	}
	if _, ok := MatchFloorTool("Bash", "ssh host"); !ok {
		t.Error("ssh must match as a floor tool")
	}
	if _, ok := MatchElevatedTool("Bash", "git pushup"); ok {
		t.Error("word-boundary: git pushup must not match git push")
	}
}

func contains(s []string, v string) bool {
	for _, e := range s {
		if e == v || strings.EqualFold(e, v) {
			return true
		}
	}
	return false
}
