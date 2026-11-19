package main

// This file is the provider-neutral, Profile-qualified transcript inventory
// shared by cross-agent search, Memory import, and prompt suggestions. Vendor
// readers own decoding; this layer owns bounded selection and identity.

import (
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

type conversationCandidate struct {
	provider, profile, id, title, path string
	lastActivity                       time.Time
}

// gatherConversationInventory returns newest-first conversations from every
// readable provider/Profile archive. maxSessions and maxTurns <= 0 mean no
// additional inventory-layer cap; vendor readers retain their own safety caps.
func gatherConversationInventory(workingDir string, maxSessions, maxTurns int) []sessiongraph.ConvSession {
	candidates := boundConversationCandidates(gatherConversationCandidates(workingDir), maxSessions)
	out := make([]sessiongraph.ConvSession, 0, len(candidates))
	for _, candidate := range candidates {
		if conversation, ok := readConversationCandidate(workingDir, candidate, maxTurns); ok {
			out = append(out, conversation)
		}
	}
	return out
}

// gatherConversationCandidates keeps archive identity separate from full-turn
// decoding so an exact-session search need not decode unrelated conversations.
// Provider metadata readers retain their existing bounds and cache behavior.
func gatherConversationCandidates(workingDir string) []conversationCandidate {
	var candidates []conversationCandidate
	for _, profile := range sessionProfiles("claude") {
		rows, err := claude.SessionsAt(profile.Home, workingDir)
		if err != nil {
			continue
		}
		for _, row := range rows {
			candidates = append(candidates, conversationCandidate{
				provider: "claude", profile: profile.Name, id: row.ID,
				title: row.Title, path: row.Path, lastActivity: row.LastActivity,
			})
		}
	}
	for _, profile := range sessionProfiles("codex") {
		rows, err := codex.ListSessionsAt(profile.Home, workingDir)
		if err != nil {
			continue
		}
		for _, row := range rows {
			candidates = append(candidates, conversationCandidate{
				provider: "codex", profile: profile.Name, id: row.ID,
				title: row.Title, path: row.Path, lastActivity: row.LastActivity,
			})
		}
	}
	for _, profile := range sessionProfiles("gemini") {
		rows, err := gemini.ListSessionsAt(profile.Home, workingDir)
		if err != nil {
			continue
		}
		for _, row := range rows {
			when, _ := time.Parse(time.RFC3339Nano, row.LastActivity)
			candidates = append(candidates, conversationCandidate{
				provider: "gemini", profile: profile.Name, id: row.ID,
				title: row.Title, path: row.Path, lastActivity: when,
			})
		}
	}
	if rows, err := localchat.ListSessionInfo(workingDir); err == nil {
		for _, row := range rows {
			candidates = append(candidates, conversationCandidate{
				provider: "local", profile: agentaccount.DefaultName, id: row.ID,
				title: row.Title, path: row.Path, lastActivity: row.LastActivity,
			})
		}
	}

	// The same physical root can be registered more than once. Identity is the
	// explicit tuple; exact duplicates inside that tuple are one conversation.
	seen := map[string]bool{}
	unique := candidates[:0]
	for _, candidate := range candidates {
		key := candidate.provider + "\x00" + candidate.profile + "\x00" + candidate.id
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, candidate)
	}
	candidates = unique
	sort.SliceStable(candidates, func(i, j int) bool {
		if !candidates[i].lastActivity.Equal(candidates[j].lastActivity) {
			return candidates[i].lastActivity.After(candidates[j].lastActivity)
		}
		left := candidates[i].provider + "\x00" + candidates[i].profile + "\x00" + candidates[i].id
		right := candidates[j].provider + "\x00" + candidates[j].profile + "\x00" + candidates[j].id
		return left < right
	})
	return candidates
}

// boundConversationCandidates preserves provider/Profile reachability under a
// bounded interactive read. Without the first pass, a large recent Claude
// archive can consume every slot before Codex or Gemini is considered. Each
// readable owner contributes its newest candidate first; remaining capacity is
// filled by the already-sorted global recency order.
func boundConversationCandidates(candidates []conversationCandidate, limit int) []conversationCandidate {
	if limit <= 0 || len(candidates) <= limit {
		return candidates
	}
	selected := make([]conversationCandidate, 0, limit)
	selectedIDs := map[string]bool{}
	seenOwners := map[string]bool{}
	for _, candidate := range candidates {
		owner := candidate.provider + "\x00" + candidate.profile
		if seenOwners[owner] {
			continue
		}
		seenOwners[owner] = true
		identity := owner + "\x00" + candidate.id
		selected = append(selected, candidate)
		selectedIDs[identity] = true
		if len(selected) == limit {
			return selected
		}
	}
	for _, candidate := range candidates {
		identity := candidate.provider + "\x00" + candidate.profile + "\x00" + candidate.id
		if selectedIDs[identity] {
			continue
		}
		selected = append(selected, candidate)
		if len(selected) == limit {
			break
		}
	}
	return selected
}

func readConversationCandidate(workingDir string, candidate conversationCandidate, maxTurns int) (sessiongraph.ConvSession, bool) {
	conversation := sessiongraph.ConvSession{
		ID: candidate.id, Source: candidate.provider, Profile: candidate.profile,
		Title: candidate.title, LastActivity: candidate.lastActivity,
	}
	switch candidate.provider {
	case "claude":
		var turns []claude.Turn
		if maxTurns > 0 {
			turns = claude.TailTurns(candidate.path, maxTurns)
		} else {
			turns, _ = claude.Transcript(candidate.path, 0)
		}
		for _, turn := range turns {
			conversation.Turns = append(conversation.Turns, sessiongraph.ConvTurn{
				Role: turn.Role, Text: turn.Text, TS: turn.TS, Model: turn.Model,
			})
		}
	case "codex":
		parsed, ok := codex.ReadConversation(candidate.path)
		if !ok {
			return sessiongraph.ConvSession{}, false
		}
		conversation.Turns = tailConvTurns(parsed.Turns, maxTurns)
	case "gemini":
		parsed, ok := gemini.ReadConversation(candidate.path)
		if !ok {
			return sessiongraph.ConvSession{}, false
		}
		conversation.Turns = tailConvTurns(parsed.Turns, maxTurns)
	case "local":
		history, err := localchat.ReadHistory(workingDir, candidate.id)
		if err != nil {
			return sessiongraph.ConvSession{}, false
		}
		messages := history.Messages
		if maxTurns > 0 && len(messages) > maxTurns {
			messages = messages[len(messages)-maxTurns:]
		}
		for _, message := range messages {
			when, _ := time.Parse(time.RFC3339Nano, message.TS)
			conversation.Turns = append(conversation.Turns, sessiongraph.ConvTurn{
				Role: message.Role, Text: message.Text, TS: when,
			})
		}
	default:
		return sessiongraph.ConvSession{}, false
	}
	if len(conversation.Turns) == 0 {
		return sessiongraph.ConvSession{}, false
	}
	return conversation, true
}

func tailConvTurns(turns []sessiongraph.ConvTurn, limit int) []sessiongraph.ConvTurn {
	if limit > 0 && len(turns) > limit {
		turns = turns[len(turns)-limit:]
	}
	return append([]sessiongraph.ConvTurn(nil), turns...)
}
