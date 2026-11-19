package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

func cmdGeminiSessions(cfg registry.ProjectConfig, view bool, sessionID string, n int, jsonOut bool, home, account string, allAccounts bool) int {
	sessions := []gemini.ListedSession{}
	var err error
	if allAccounts {
		for _, profile := range sessionProfiles("gemini") {
			more, readErr := gemini.ListSessionsAt(profile.Home, cfg.WorkingDir)
			if readErr != nil {
				err = readErr
				break
			}
			for i := range more {
				more[i].Account = profile.Name
			}
			sessions = append(sessions, more...)
		}
		sort.Slice(sessions, func(i, j int) bool {
			if sessions[i].LastActivity == sessions[j].LastActivity {
				return sessions[i].ID < sessions[j].ID
			}
			return sessions[i].LastActivity > sessions[j].LastActivity
		})
	} else {
		sessions, err = gemini.ListSessionsAt(home, cfg.WorkingDir)
		for i := range sessions {
			sessions[i].Account = account
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading Gemini sessions: %v\n", err)
		return 1
	}
	if view {
		if sessionID == "" && len(sessions) > 0 {
			sessionID = sessions[0].ID
		}
		h, err := gemini.ReadHistoryAt(home, cfg.WorkingDir, sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading Gemini session: %v\n", err)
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
				_ = enc.Encode(map[string]string{"role": m.Role, "text": m.Text, "ts": ""})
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
		return emitJSON(map[string]any{"provider": "gemini", "sessions": sessions})
	}
	fmt.Printf("Gemini sessions for %s (%d shown):\n", cfg.Name, len(sessions))
	for _, s := range sessions {
		fmt.Printf("  %s  %s\n", shortID(s.ID), s.Title)
	}
	return 0
}
