package main

import (
	"errors"
	"fmt"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Page mode is additive; legacy --view --json remains its NDJSON surface.
func validateSessionsHistoryPageFlags(cmd *cobra.Command) error {
	page, _ := cmd.Flags().GetBool("page")
	if !page {
		if cmd.Flags().Changed("before") {
			return fmt.Errorf("--before requires --page")
		}
		return nil
	}
	view, _ := cmd.Flags().GetBool("view")
	jsonOut, _ := cmd.Flags().GetBool("json")
	agent, _ := cmd.Flags().GetString("agent")
	session, _ := cmd.Flags().GetString("session")
	if !view || !jsonOut || (agent != "codex" && agent != "claude") || session == "" {
		return fmt.Errorf("--page requires --view --json --agent claude or codex and an exact --session")
	}
	allowed := map[string]bool{"page": true, "before": true, "view": true, "json": true, "agent": true, "account": true, "session": true, "limit": true, "workbench": true}
	var unsupported string
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if !allowed[flag.Name] {
			unsupported = flag.Name
		}
	})
	if unsupported != "" {
		return fmt.Errorf("--page does not accept --%s", unsupported)
	}
	return nil
}

func cmdCodexHistoryPage(cfg registry.ProjectConfig, session string, limit int, home, account, before string) int {
	page, err := codex.ReadHistoryPageAt(home, cfg.WorkingDir, session, codex.HistoryPageRequest{Before: before, Rows: limit})
	if err != nil {
		code, reason := "source_unavailable", "The exact local transcript could not be read."
		var refusal *codex.HistoryPageError
		if errors.As(err, &refusal) {
			code, reason = refusal.Code, refusal.Reason
		}
		return emitSessionsHistoryPageError(code, reason)
	}
	return emitJSON(map[string]any{"schema_version": 1, "history_page": agents.CodexHistoryPageForDisplay(page, account, session)})
}

func emitSessionsHistoryPageError(code, reason string) int {
	_ = emitJSON(map[string]any{"schema_version": 1, "history_page_error": map[string]string{"code": code, "reason": reason}})
	return 1
}

func cmdClaudeHistoryPage(cfg registry.ProjectConfig, session string, limit int, home, account, before string) int {
	page, err := agents.ClaudeHistoryPageForDisplay(home, cfg.WorkingDir, session, account, before, limit)
	if err != nil {
		code, reason := "source_unavailable", "The exact local transcript could not be read."
		var refusal *claude.HistoryPageError
		if errors.As(err, &refusal) {
			code, reason = refusal.Code, refusal.Reason
		}
		return emitSessionsHistoryPageError(code, reason)
	}
	return emitJSON(map[string]any{"schema_version": 1, "history_page": page})
}
