package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/support"
)

// announceLaneKeyFailure says why a named send found no unique live tab:
// offline (nothing carries the key), ambiguous (the colliding tabs are named
// with their address and state), or live but not yet addressable.
func announceLaneKeyFailure(name, key string, r laneid.Resolution, open []chatlanes.OpenTab) string {
	shown := laneid.NormalizeKey(laneid.CanonicalKey(key))
	switch r.Reason {
	case laneid.ReasonAmbiguous:
		var parts []string
		for _, lane := range r.Candidates {
			parts = append(parts, announceDescribeLane(lane))
		}
		project := ""
		if len(r.Candidates) > 0 && r.Candidates[0].Project != nil {
			project = *r.Candidates[0].Project
		}
		for _, tab := range open {
			if tab.State == chatlanes.OpenTabStateNotStarted && tab.Project == project &&
				announce.SameLaneKey(laneid.NormalizeKey(tab.PreferenceKey), shown) {
				parts = append(parts, tab.Agent+" not started")
			}
		}
		return fmt.Sprintf("commandem: @%s lane key %q is ambiguous: matches %d tabs (%s); no note was stored.", name, shown, len(parts), strings.Join(parts, ", "))
	case laneid.ReasonUnaddressed:
		return fmt.Sprintf("commandem: @%s lane key %q is live but has no usable address yet; no note was stored.", name, shown)
	}
	return fmt.Sprintf("commandem: @%s lane key %q is offline: no live tab carries it; no note was stored.", name, shown)
}

func announceDescribeLane(lane chatlanes.Entry) string {
	agent := "chat"
	if lane.Agent != nil && *lane.Agent != "" {
		agent = *lane.Agent
	}
	if lane.Address != nil && *lane.Address != "" {
		agent = *lane.Address
	}
	state := lane.State
	if state == "" {
		state = "unknown"
	}
	return agent + " " + state
}

func announceOpenTabsForFailure() []chatlanes.OpenTab {
	return chatlanes.ReadOpenTabs(support.InspectionPath("chat_open_tabs"), time.Now()).Tabs
}
