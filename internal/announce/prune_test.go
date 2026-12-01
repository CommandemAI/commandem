package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// seedFullRegistry writes MaxNames bindings: 100 allocator-pattern names for
// a dead project "Gone" (closed), 26 for live project "Live" (tab:0..25, the
// first two open), and two hand-set names on dead/closed tabs.
func seedFullRegistry(t *testing.T) {
	t.Helper()
	namedFixture(t)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var bs []NameBinding
	for i := 0; i < 100; i++ {
		bs = append(bs, NameBinding{Name: fmt.Sprintf("gone-claude-%d", i+2), Project: "Gone",
			PreferenceKey: fmt.Sprintf("Gone\x01tab:%d", i), CreatedAt: base.Add(time.Duration(i) * time.Minute)})
	}
	for i := 0; i < 26; i++ {
		bs = append(bs, NameBinding{Name: fmt.Sprintf("live-codex-%d", i+2), Project: "Live",
			PreferenceKey: fmt.Sprintf("Live\x01tab:%d", i), CreatedAt: base.Add(time.Duration(200+i) * time.Minute)})
	}
	// Hand-set names: not <project>-<provider>[-N].
	bs = append(bs, NameBinding{Name: "boss", Project: "Gone", PreferenceKey: "Gone\x01tab:500", CreatedAt: base})
	bs = append(bs, NameBinding{Name: "coord", Project: "Live", PreferenceKey: "Live\x01tab:500", CreatedAt: base})
	if len(bs) != MaxNames {
		t.Fatalf("fixture has %d bindings", len(bs))
	}
	data, _ := json.MarshalIndent(nameRegistry{NamedSchemaVersion, bs}, "", "  ")
	if err := os.WriteFile(support.Path("announce_names.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fullInput() ReclaimInput {
	return ReclaimInput{
		Registered: map[string]bool{"Live": true},
		OpenTabs:   map[string]bool{OpenTabKey("Live", "Live\x01tab:0"): true, OpenTabKey("Live", "Live\x01tab:1"): true},
		OpenKnown:  true,
	}
}

func TestEnsureRefusedAtCapThenSucceedsWithReclaim(t *testing.T) {
	seedFullRegistry(t)
	NameReclaimProbe = nil
	_, err := EnsureName("Live", "claude", "Live\x01tab:900")
	if !errors.Is(err, ErrNameLimit) {
		t.Fatalf("before reclaim: err = %v, want ErrNameLimit", err)
	}
	NameReclaimProbe = func() (ReclaimInput, bool) { return fullInput(), true }
	t.Cleanup(func() { NameReclaimProbe = nil })
	b, err := EnsureName("Live", "claude", "Live\x01tab:900")
	if err != nil || b.Name != "live-claude" || b.Origin != "auto" {
		t.Fatalf("after reclaim: %+v err=%v", b, err)
	}
	names, _ := ListNames()
	if len(names) != MaxNames {
		t.Fatalf("freed exactly one slot expected, registry has %d", len(names))
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n.Name] = true
	}
	// Dead-project group went first (oldest first); open tabs and hand-set survive.
	if have["gone-claude-2"] || !have["gone-claude-3"] || !have["live-codex-2"] || !have["live-codex-3"] || !have["boss"] || !have["coord"] {
		t.Fatalf("wrong set reclaimed: gone-2=%v gone-3=%v", have["gone-claude-2"], have["gone-claude-3"])
	}
}

func TestReclaimNeedsKnownOpenTabs(t *testing.T) {
	seedFullRegistry(t)
	in := fullInput()
	in.OpenKnown = false
	NameReclaimProbe = func() (ReclaimInput, bool) { return in, true }
	t.Cleanup(func() { NameReclaimProbe = nil })
	if _, err := EnsureName("Live", "claude", "Live\x01tab:900"); !errors.Is(err, ErrNameLimit) {
		t.Fatalf("unknown open tabs must reclaim nothing: %v", err)
	}
}

func TestPruneKeepsHandSetNamesAndAliases(t *testing.T) {
	seedFullRegistry(t)
	plan, total, err := PruneNames(fullInput(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 100 || total != 100 {
		t.Fatalf("dry run plans %d groups / %d names, want 100 (dead project, auto names only)", len(plan), total)
	}
	for _, g := range plan {
		if g.Reason != ReasonUnregisteredProject || g.Project != "Gone" {
			t.Fatalf("unexpected group %+v", g)
		}
	}
	if names, _ := ListNames(); len(names) != MaxNames {
		t.Fatalf("dry run wrote: %d", len(names))
	}
	if _, total, err = PruneNames(fullInput(), true); err != nil || total != 100 {
		t.Fatalf("apply: total=%d err=%v", total, err)
	}
	names, _ := ListNames()
	if len(names) != 28 {
		t.Fatalf("after apply %d names, want 28", len(names))
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n.Name] = true
	}
	if !have["boss"] || !have["coord"] {
		t.Fatalf("hand-set names must survive: %v", have)
	}
	// A hand-set alias protects its whole tab: renaming an auto name by hand
	// leaves the old auto name as an alias of a hand-set current name.
	if _, err := RenameName("live-codex-5", "mainline"); err != nil {
		t.Fatal(err)
	}
	in := fullInput()
	in.Registered = map[string]bool{}
	plan, _, _ = PruneNames(in, false)
	for _, g := range plan {
		for _, n := range g.Names {
			if n == "mainline" || n == "live-codex-5" {
				t.Fatalf("renamed tab must be protected: %+v", g)
			}
		}
	}
}

func TestLegacyUnstampedHandSetNameIsNotAuto(t *testing.T) {
	for name, want := range map[string]bool{"live-codex": true, "live-codex-7": true, "live-claude-x": false, "boss": false, "admiral": false} {
		if got := autoProvable(NameBinding{Name: name, Project: "Live"}); got != want {
			t.Errorf("autoProvable(%q) = %v, want %v", name, got, want)
		}
	}
}
