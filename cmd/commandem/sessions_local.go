package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdLocalSessions exposes commandem-owned local-model conversations through
// the same listing/view contract the desktop History pane already consumes.
func cmdLocalSessions(cfg registry.ProjectConfig, view bool, sessionID string, n int, jsonOut bool) int {
	sessions, err := localchat.ListSessionInfo(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading local sessions: %v\n", err)
		return 1
	}
	if view {
		if sessionID == "" && len(sessions) > 0 {
			sessionID = sessions[0].ID
		}
		if sessionID == "" {
			fmt.Fprintf(os.Stderr, "commandem: no local sessions for %s.\n", cfg.Name)
			return 1
		}
		h, err := localchat.ReadHistory(cfg.WorkingDir, sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading local session: %v\n", err)
			return 1
		}
		turns := h.Messages
		if n == 0 {
			n = 20
		}
		if n > 0 && len(turns) > n {
			turns = turns[len(turns)-n:]
		}
		enc := json.NewEncoder(os.Stdout)
		for _, m := range turns {
			if jsonOut {
				_ = enc.Encode(m)
			} else {
				fmt.Printf("[%s] %s\n", m.Role, m.Text)
			}
		}
		return 0
	}
	if n > 0 && len(sessions) > n {
		sessions = sessions[:n]
	}
	if jsonOut {
		return emitJSON(map[string]any{"provider": "local", "sessions": sessions})
	}
	fmt.Printf("Local sessions for %s (%d shown):\n", cfg.Name, len(sessions))
	for _, s := range sessions {
		fmt.Printf("  %s  %s\n", shortID(s.ID), s.Title)
	}
	return 0
}
