package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestAdmiralLaneControlAuthority(t *testing.T) {
	project, namespace := "Example", "Example\x01tab:47"
	pid, birth := int64(77), "Mon Nov 30 10:45:21 2026"
	owner := admiralLaneControlEvidence{interactive: true, complete: true}
	lane := chatlanes.Entry{Project: &project, PreferenceKey: &namespace, PID: &pid, Lstart: &birth}
	admiral := admiralLaneControlEvidence{
		complete: true, caller: &lane, currentAdmiral: &lane, appParentVerified: true,
		binding: announce.NameBinding{Name: admiralRegisteredName, Project: project, PreferenceKey: namespace},
	}
	for _, tc := range []struct {
		name    string
		base    admiralLaneControlEvidence
		change  func(*admiralLaneControlEvidence)
		want    admiralLaneControlOrigin
		refusal string
	}{
		{name: "owner terminal", base: owner, want: admiralLaneOwner},
		{name: "current Admiral including a migrated namespace", base: admiral, want: admiralLaneAdmiral},
		{name: "agent run denies even current Admiral", base: admiral, change: func(e *admiralLaneControlEvidence) { e.agentRun = true }, refusal: "agent run"},
		{name: "plugin denies even current Admiral", base: admiral, change: func(e *admiralLaneControlEvidence) { e.plugin = true }, refusal: "plugin"},
		{name: "no fallback on incomplete ancestry", base: owner, change: func(e *admiralLaneControlEvidence) { e.complete = false }, refusal: "ancestry"},
		{name: "foreground TTY cannot elevate foreign chat", base: admiral, change: func(e *admiralLaneControlEvidence) {
			e.interactive = true
			other := *e.caller
			key := "Example\x01tab:48"
			other.PreferenceKey = &key
			e.caller = &other
		}, refusal: "Admiral"},
		{name: "copied environment cannot stand in for chat evidence", base: owner, change: func(e *admiralLaneControlEvidence) { e.chatHint = true }, refusal: "owner"},
		{name: "untracked Commandem ancestor refuses owner fallback", base: owner, change: func(e *admiralLaneControlEvidence) { e.untrackedCommandem = true }, refusal: "ancestry"},
		{name: "noninteractive caller cannot be owner", base: owner, change: func(e *admiralLaneControlEvidence) { e.interactive = false }, refusal: "owner"},
		{name: "alias does not confer Admiral authority", base: admiral, change: func(e *admiralLaneControlEvidence) { e.binding.AliasFor = "side" }, refusal: "Admiral"},
		{name: "lane process changed", base: admiral, change: func(e *admiralLaneControlEvidence) {
			newLane := *e.currentAdmiral
			newBirth := "Mon Nov 30 11:05:21 2026"
			newLane.Lstart = &newBirth
			e.currentAdmiral = &newLane
		}, refusal: "Admiral"},
		{name: "app is not the actual lane parent", base: admiral, change: func(e *admiralLaneControlEvidence) { e.appParentVerified = false }, refusal: "Admiral"},
		{name: "no unique live registered lane", base: admiral, change: func(e *admiralLaneControlEvidence) { e.currentAdmiral = nil }, refusal: "Admiral"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.change != nil {
				tc.change(&tc.base)
			}
			got, err := admitAdmiralLaneControl(tc.base)
			if tc.refusal == "" {
				if err != nil || got != tc.want {
					t.Fatalf("authority = %q, %v; want %q", got, err, tc.want)
				}
				return
			}
			if err == nil || got != "" || !strings.Contains(err.Error(), tc.refusal) {
				t.Fatalf("authority = %q, %v; want refusal mentioning %q", got, err, tc.refusal)
			}
		})
	}
}

func TestAdmiralLaneControlEnvironmentOnlyDenies(t *testing.T) {
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_PLUGIN", "POLARIS_PLUGIN"} {
		t.Run(key, func(t *testing.T) {
			e := admiralLaneControlEnvironment(func(name string) (string, bool) { return "", name == key })
			if e.contextRefusal() == nil {
				t.Fatal("defined marker did not refuse lane control")
			}
		})
	}
	e := admiralLaneControlEnvironment(func(name string) (string, bool) {
		if name == "COMMANDEM_CHAT_PREFERENCE_KEY" {
			return "Example\x01admiral", true
		}
		return "", false
	})
	e.complete = true
	e.interactive = true
	if got, err := admitAdmiralLaneControl(e); err == nil || got != "" {
		t.Fatalf("copied lane hint provided authority: %q, %v", got, err)
	}
}
