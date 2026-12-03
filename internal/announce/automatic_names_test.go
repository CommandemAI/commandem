package announce

import (
	"fmt"
	"sync"
	"testing"
)

func TestAutomaticNamesPreserveBindingsAndNumberCollisions(t *testing.T) {
	namedFixture(t)
	a, e := EnsureName("Harbor Desk", "codex", "Harbor Desk")
	if e != nil || a.Name != "harbor-desk-codex" {
		t.Fatalf("first: %+v %v", a, e)
	}
	b, e := EnsureName("Harbor Desk", "codex", "Harbor Desk\x01second")
	if e != nil || b.Name != "harbor-desk-codex-2" {
		t.Fatalf("collision: %+v %v", b, e)
	}
	again, e := EnsureName("Harbor Desk", "claude", "Harbor Desk")
	if e != nil || again.Name != a.Name {
		t.Fatalf("identity rebound: %+v %v", again, e)
	}
	bindFixture(t, "commandem-main")
	before, _ := ListNames()
	got, e := EnsureName("Fixture", "codex", "Fixture\x01tab:work")
	after, _ := ListNames()
	if e != nil || got.Name != "commandem-main" || len(before) != len(after) {
		t.Fatalf("manual binding changed: %+v %v", got, e)
	}
}
func TestRenameKeepsOldRoutingAndRefusesCollision(t *testing.T) {
	namedFixture(t)
	a := bindFixture(t, "old")
	bindFixture(t, "occupied")
	if _, e := RenameName("old", "occupied"); e == nil {
		t.Fatal("collision admitted")
	}
	if _, e := RenameName("old", "Bad Name"); e == nil {
		t.Fatal("invalid admitted")
	}
	b, e := RenameName("old", "new")
	if e != nil || b.Name != "new" || b.PreferenceKey != a.PreferenceKey {
		t.Fatalf("rename: %+v %v", b, e)
	}
	old, e := LookupName("old")
	if e != nil || old.PreferenceKey != a.PreferenceKey {
		t.Fatal("old queued routing lost")
	}
	got, e := EnsureName(a.Project, "codex", a.PreferenceKey)
	if e != nil || got.Name != "new" {
		t.Fatalf("display reverted: %+v %v", got, e)
	}
	if _, e := SetName(NameBinding{Name: "old", Project: "Elsewhere", PreferenceKey: "Elsewhere"}); e == nil {
		t.Fatal("old alias rebound")
	}
}
func TestAutomaticNamesConcurrentAllocation(t *testing.T) {
	namedFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := EnsureName("Harbor", "codex", fmt.Sprintf("Harbor\x01%d", i))
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	bindings, e := ListNames()
	if e != nil || len(bindings) != 8 {
		t.Fatalf("lost allocation %d %v", len(bindings), e)
	}
}

func workbenchProbeFixture(t *testing.T, on bool) {
	t.Helper()
	old := WorkbenchProbe
	t.Cleanup(func() { WorkbenchProbe = old })
	WorkbenchProbe = func(project string) (WorkbenchIdentity, bool) {
		if on && project == "Commandem-claude-4" {
			return WorkbenchIdentity{Base: "Commandem", Slot: "claude-4"}, true
		}
		return WorkbenchIdentity{}, false
	}
}

func TestWorkbenchLaneGetsWbName(t *testing.T) {
	namedFixture(t)
	workbenchProbeFixture(t, true)
	b, e := EnsureName("Commandem-claude-4", "claude", "Commandem-claude-4")
	if e != nil || b.Name != "commandem-wb-claude-4" {
		t.Fatalf("workbench lane name: %+v %v", b, e)
	}
}

func TestWorkbenchRenameKeepsOldAliasDelivering(t *testing.T) {
	namedFixture(t)
	workbenchProbeFixture(t, false)
	old, e := EnsureName("Commandem-claude-4", "claude", "Commandem-claude-4")
	if e != nil || old.Name != "commandem-claude-4-claude" {
		t.Fatalf("pre-change name: %+v %v", old, e)
	}
	workbenchProbeFixture(t, true)
	got, e := EnsureName("Commandem-claude-4", "claude", "Commandem-claude-4")
	if e != nil || got.Name != "commandem-wb-claude-4" {
		t.Fatalf("renamed: %+v %v", got, e)
	}
	alias, e := LookupName("commandem-claude-4-claude")
	if e != nil || alias.AliasFor != "commandem-wb-claude-4" || alias.PreferenceKey != old.PreferenceKey || alias.Project != old.Project {
		t.Fatalf("old alias no longer routes to the same tab: %+v %v", alias, e)
	}
	again, e := EnsureName("Commandem-claude-4", "claude", "Commandem-claude-4")
	if e != nil || again.Name != got.Name {
		t.Fatalf("not idempotent: %+v %v", again, e)
	}
}

func TestMainCheckoutLaneNameUnchanged(t *testing.T) {
	namedFixture(t)
	workbenchProbeFixture(t, true)
	b, e := EnsureName("Commandem", "claude", "Commandem")
	if e != nil || b.Name != "commandem-claude" {
		t.Fatalf("main checkout name changed: %+v %v", b, e)
	}
}
