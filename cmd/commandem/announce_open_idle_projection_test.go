package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestAnnounceWaitingExplanationDoesNotReclassifyTerminalReceipts(t *testing.T) {
	for _, outcome := range []announce.Outcome{announce.OutcomeDelivered, announce.OutcomeUncertain, announce.OutcomeExpired, announce.OutcomeSkipped} {
		r := announce.Receipt{ID: "fixture", Project: "Harbor", LaneName: "harbor", Outcome: outcome, Reason: announce.ReasonNamedMailboxStored}
		if got := announceWaitingTabs([]announce.Receipt{r}, nil, chatlanes.OpenTabsSnapshot{}); len(got) != 0 {
			t.Fatalf("terminal outcome received a waiting explanation: %s %+v", outcome, got)
		}
	}
}
func TestAnnounceWaitingExplanationRequiresExactTrustedBinding(t *testing.T) {
	r := announce.Receipt{ID: "fixture", Project: "Harbor", LaneName: "old-name", Outcome: announce.OutcomeStored, Reason: announce.ReasonNamedMailboxStored}
	bindings := []announce.NameBinding{{Name: "old-name", Project: "Harbor", PreferenceKey: "Harbor\x01tab:2", AliasFor: "new-name"}}
	open := chatlanes.OpenTabsSnapshot{SourceStatus: chatlanes.SourceAvailable, Tabs: []chatlanes.OpenTab{{Project: "Harbor", PreferenceKey: "Harbor\x01tab:3", State: chatlanes.OpenTabStateNotStarted}}}
	got := announceWaitingTabs([]announce.Receipt{r}, bindings, open)
	if len(got) != 1 || got[0].State != "waiting-for-tab" {
		t.Fatalf("another tab substituted: %+v", got)
	}
	open.Tabs[0].PreferenceKey = "Harbor\x01tab:2"
	got = announceWaitingTabs([]announce.Receipt{r}, bindings, open)
	if len(got) != 1 || got[0].State != "waiting-for-tab-start" {
		t.Fatalf("retained alias lost exact target: %+v", got)
	}
	got = announceWaitingTabs([]announce.Receipt{r}, nil, open)
	if len(got) != 1 || got[0].State != "waiting-for-tab-identity" {
		t.Fatalf("untrusted name inferred a target: %+v", got)
	}
}
func TestAnnounceWaitingExplanationDoesNotTrustUnavailablePresence(t *testing.T) {
	r := announce.Receipt{ID: "fixture", Project: "Harbor", LaneName: "harbor", Outcome: announce.OutcomeStored, Reason: announce.ReasonNamedMailboxStored}
	bindings := []announce.NameBinding{{Name: "harbor", Project: "Harbor", PreferenceKey: "Harbor"}}
	for _, status := range []string{chatlanes.SourceMissing, chatlanes.SourceInvalid} {
		open := chatlanes.OpenTabsSnapshot{SourceStatus: status, Tabs: []chatlanes.OpenTab{{Project: "Harbor", PreferenceKey: "Harbor", State: chatlanes.OpenTabStateNotStarted}}}
		got := announceWaitingTabs([]announce.Receipt{r}, bindings, open)
		if len(got) != 1 || got[0].State != "waiting-for-tab" {
			t.Fatalf("unavailable presence described as open: %s %+v", status, got)
		}
	}
}
