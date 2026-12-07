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

func TestAdmissionNamesTheCoordinatorOnlyForItsOwnBinding(t *testing.T) {
	mk := func(name string) admiralLaneControlEvidence {
		pid, birth, project, key := int64(100), "Mon Jan  1 00:00:00 2026", "Commandem", "k"
		lane := chatlanes.Entry{Project: &project, PreferenceKey: &key, PID: &pid, Lstart: &birth}
		return admiralLaneControlEvidence{
			complete: true, appParentVerified: true, caller: &lane, currentAdmiral: &lane,
			binding:     announce.NameBinding{Name: name, Project: "Commandem", PreferenceKey: "k"},
			allowedName: name,
		}
	}
	if _, err := admitAdmiralLaneControl(mk(admiralRegisteredName)); err != nil {
		t.Fatalf("the Admiral binding is admitted: %v", err)
	}
	origin, err := admitAdmiralLaneControl(mk(coordinatorRegisteredName))
	if err != nil || origin != admiralLaneCoordinator {
		t.Fatalf("the coordinator binding is admitted as the coordinator: %q %v", origin, err)
	}
	wrong := mk(coordinatorRegisteredName)
	wrong.allowedName = admiralRegisteredName // an Admiral-only verb must not accept the coordinator's binding
	if _, err := admitAdmiralLaneControl(wrong); err == nil {
		t.Fatal("a coordinator binding must not pass an Admiral-only check")
	}
}
