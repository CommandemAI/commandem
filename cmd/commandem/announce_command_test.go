package main

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestAnnounceCommandAllowlistIsExactlyCompact(t *testing.T) {
	if !announce.ValidCommand("compact") {
		t.Fatal("compact must be valid")
	}
	for _, c := range []string{"", "Compact", "clear", "/compact", "compact ", "fork", "rm -rf"} {
		if announce.ValidCommand(c) {
			t.Fatalf("%q must be refused", c)
		}
	}
}

func TestAnnounceCommandRecordIsAdditiveAndBare(t *testing.T) {
	rec := announceCommandRecord("a1", "proj", "compact", "claude@11111111-1111-4111-8111-111111111111", "claude@22222222-2222-4222-8222-222222222222", admiralLaneAdmiral, "", false)
	if rec.Command != "compact" || rec.Message != "/compact" || rec.From == "" {
		t.Fatalf("admiral record: %+v", rec)
	}
	owner := announceCommandRecord("a2", "proj", "compact", "claude@11111111-1111-4111-8111-111111111111", "ignored", admiralLaneOwner, "", false)
	if owner.From != "" {
		t.Fatalf("an owner command carries no sender: %+v", owner)
	}
	// An ordinary note's JSON must not gain a command key (frozen shapes).
	b, _ := json.Marshal(announce.Record{ID: "n", Project: "p", Message: "hi"})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, has := m["command"]; has {
		t.Fatalf("a plain note must omit command: %s", b)
	}
}

func TestAnnounceCommandAllowlistIncludesReloadAndNothingElse(t *testing.T) {
	for _, c := range []string{"compact", "reload"} {
		if !announce.ValidCommand(c) {
			t.Fatalf("%q must be valid", c)
		}
	}
	for _, c := range []string{"", "Reload", "/reload", "restart", "reload "} {
		if announce.ValidCommand(c) {
			t.Fatalf("%q must be refused", c)
		}
	}
}

func TestReloadRecordCarriesTheReasonAndForceAndACoordinatorIsStamped(t *testing.T) {
	lane := "claude@11111111-1111-4111-8111-111111111111"
	from := "claude@22222222-2222-4222-8222-222222222222"
	rec := announceCommandRecord("r1", "proj", "reload", lane, from, admiralLaneCoordinator, "owner lifted the floor", true)
	if rec.Command != "reload" || rec.Reason != "owner lifted the floor" || !rec.Force || rec.From != from || rec.Message != "/reload" {
		t.Fatalf("coordinator reload record: %+v", rec)
	}
	owner := announceCommandRecord("r2", "proj", "reload", lane, from, admiralLaneOwner, "why", false)
	if owner.From != "" || owner.Force {
		t.Fatalf("an owner reload carries no sender and no force: %+v", owner)
	}
	b, _ := json.Marshal(announce.Record{ID: "n", Project: "p", Message: "hi", Command: "compact"})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, has := m["reason"]; has {
		t.Fatalf("a compact command must omit reason: %s", b)
	}
}

// The coordinator is admitted by its verified squadron binding (the lane key a
// board records for its current coordinator), never by a lane name: any lane
// can hold the name "commandem-coord" (a builder lane did).
func TestAdmissionAdmitsTheCoordinatorOnlyByVerifiedBinding(t *testing.T) {
	mk := func(key string) admiralLaneControlEvidence {
		pid, birth, project := int64(100), "Mon Jan  1 00:00:00 2026", "Commandem"
		lane := chatlanes.Entry{Project: &project, PreferenceKey: &key, PID: &pid, Lstart: &birth}
		return admiralLaneControlEvidence{
			complete: true, appParentVerified: true, caller: &lane, currentAdmiral: &lane,
			binding:     announce.NameBinding{Name: coordinatorRegisteredName, Project: "Commandem", PreferenceKey: key},
			allowedName: coordinatorRegisteredName,
		}
	}
	// A builder lane holding the name, with no verified coordinator binding.
	if origin, err := admitAdmiralLaneControl(mk("builder-key")); err == nil {
		t.Fatalf("a lane holding the name %q but no verified coordinator binding was admitted as %q", coordinatorRegisteredName, origin)
	}
	// The registered coordinator: its lane key is the board's verified binding.
	good := mk("coord-key")
	good.binding = announce.NameBinding{}
	good.coordinatorKey = "coord-key"
	if origin, err := admitAdmiralLaneControl(good); err != nil || origin != admiralLaneCoordinator {
		t.Fatalf("the verified coordinator is admitted as the coordinator: %q %v", origin, err)
	}
	// A different lane than the bound one is refused, even with a matching name.
	other := mk("builder-key")
	other.coordinatorKey = "coord-key"
	if _, err := admitAdmiralLaneControl(other); err == nil {
		t.Fatal("a lane other than the bound coordinator was admitted")
	}
	// The binding's live lane must be the very caller process.
	forged := good
	otherPID, birth := int64(999), "Mon Jan  1 00:00:00 2026"
	live := *good.caller
	live.PID, live.Lstart = &otherPID, &birth
	forged.currentAdmiral = &live
	if _, err := admitAdmiralLaneControl(forged); err == nil {
		t.Fatal("a caller that is not the binding's live process was admitted")
	}
	noParent := good
	noParent.appParentVerified = false
	if _, err := admitAdmiralLaneControl(noParent); err == nil {
		t.Fatal("an unverifiable caller was admitted")
	}
	// Existing callers (compact and every Admiral-only verb) admit only the Admiral.
	adm := good
	adm.allowedName = ""
	if _, err := admitAdmiralLaneControl(adm); err == nil {
		t.Fatal("the coordinator's binding passed an Admiral-only check")
	}
	// The Admiral is still admitted.
	a := mk("admiral-key")
	a.binding.Name, a.allowedName = admiralRegisteredName, admiralRegisteredName
	if origin, err := admitAdmiralLaneControl(a); err != nil || origin != admiralLaneAdmiral {
		t.Fatalf("the Admiral is admitted: %q %v", origin, err)
	}
}
