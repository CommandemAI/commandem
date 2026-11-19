package agents

import (
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// ClaudeHistoryPageForDisplay is shared by initial replay and the actual local
// endpoint, with the same bounded source-record identities and seed projection.
func ClaudeHistoryPageForDisplay(home, workingDir, session, account, before string, limit int) (ChatHistoryPage, error) {
	if account == "" {
		account = "default"
	}
	page, err := claude.ReadDisplayHistoryPageAt(home, workingDir, session, claude.HistoryPageRequest{Before: before, Rows: limit, Account: account, ProjectUserText: reseed.StripLeadingGeneratedSeed})
	if err != nil {
		return page, err
	}
	if account == "" {
		account = "default"
	}
	page.Account = account
	return page, nil
}
func replayClaudeDisplay(opts ChatOpts) ([]ChatEvent, *ChatHistoryPage, error) {
	// The display opt-in cannot grant retention. Suppress every saved-source
	// read for ephemeral/strict or otherwise nonstandard privacy modes.
	if opts.Incognito || (opts.PrivacyMode != "" && opts.PrivacyMode != "standard") {
		return nil, nil, nil
	}
	if !opts.PagedHistoryDisplay {
		return replayHistory(opts.AgentHome, opts.WorkingDir, opts.ResumeID), nil, nil
	}
	page, err := ClaudeHistoryPageForDisplay(opts.AgentHome, opts.WorkingDir, opts.ResumeID, opts.Account, "", 0)
	if err != nil {
		return nil, nil, err
	}
	events := make([]ChatEvent, 0, len(page.Rows))
	for _, row := range page.Rows {
		events = append(events, historyReplayEvent(row))
	}
	page.Rows = []chathistorywire.HistoryRow{}
	return events, &page, nil
}
