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
