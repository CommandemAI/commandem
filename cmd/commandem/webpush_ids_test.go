package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

// Mission m-5ff993a5: an owner-step push carries {kind, id} and nothing else,
// so no step title, note or project text transits the push relay.
func TestOwnerStepPushPayloadIsIdsOnly(t *testing.T) {
	step := inboxItem{Kind: kindOwnerStep, Project: "SecretProject", Ref: "t-22966361",
		Title: "Approve the unreleased-codename spend", Detail: "private note text"}
	poller := &ownerStepPushPoller{}
	poller.Next(nil) // prime
	refs := poller.Next([]inboxItem{step})
	if len(refs) != 1 {
		t.Fatalf("refs = %v", refs)
	}
	b, ok := buildIDPayload(pushKindOwnerStep, refs[0])
	if !ok {
		t.Fatal("payload refused")
	}
	if len(b) > pushPayloadByteBudget {
		t.Errorf("payload %d bytes, budget %d", len(b), pushPayloadByteBudget)
	}
	for _, leak := range []string{step.Title, step.Detail, step.Project, "unreleased", "private", "SecretProject"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("payload leaks %q: %s", leak, b)
		}
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["kind"] != "owner_step" || m["id"] != "t-22966361" {
		t.Errorf("payload = %v, want exactly kind and id", m)
	}
	var typed contract.PushIDPayload
	if json.Unmarshal(b, &typed) != nil || typed.Kind != pushKindOwnerStep {
		t.Errorf("payload does not match the contract type: %s", b)
	}
}

func TestIDPayloadRefusesTextAndUnknownKinds(t *testing.T) {
	for name, c := range map[string][2]string{
		"unknown kind":   {"attention", "t-1"},
		"text as id":     {pushKindOwnerStep, "Approve the spend now"},
		"empty id":       {pushKindAdmiral, ""},
		"overlong id":    {pushKindOwnerStep, strings.Repeat("a", 65)},
		"json in the id": {pushKindOwnerStep, `x","title":"y`},
	} {
		if b, ok := buildIDPayload(c[0], c[1]); ok {
			t.Errorf("%s: payload accepted: %s", name, b)
		}
	}
	if _, ok := buildIDPayload(pushKindAdmiral, "m-5ff993a5"); !ok {
		t.Error("an admiral id payload must be accepted")
	}
}

func TestOwnerStepPollerPushesEachStepOnceAndNeverReplaysOldOnes(t *testing.T) {
	p := &ownerStepPushPoller{}
	old := inboxItem{Kind: kindOwnerStep, Ref: "t-old"}
	if got := p.Next([]inboxItem{old}); len(got) != 0 {
		t.Fatalf("first poll must only record existing steps: %v", got)
	}
	fresh := inboxItem{Kind: kindOwnerStep, Ref: "t-new"}
	if got := p.Next([]inboxItem{old, fresh, {Kind: "approval", Ref: "x"}}); len(got) != 1 || got[0] != "t-new" {
		t.Fatalf("second poll = %v, want only the new step", got)
	}
	if got := p.Next([]inboxItem{old, fresh}); len(got) != 0 {
		t.Fatalf("a step must push once: %v", got)
	}
}
