package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/sources/copilot"
)

// cmdCopilotSessions serves `sessions --agent copilot --view --session <id>`: a
// read-only view of GitHub Copilot CLI's own saved event log, read from local
// files without starting Copilot. Listing is not offered. Copilot has no
// account profiles, so the store is COPILOT_HOME or ~/.copilot.
func cmdCopilotSessions(view bool, sessionID string, n int, jsonOut bool) int {
	if !view || sessionID == "" {
		fmt.Fprintln(os.Stderr, "commandem: sessions --agent copilot requires --view and an exact --session")
		return 2
	}
	h, err := copilot.ReadHistoryAt("", sessionID)
	if err != nil {
		switch {
		case errors.Is(err, copilot.ErrUnsupported):
			fmt.Fprintln(os.Stderr, "commandem: reading Copilot session: this saved session format is not supported")
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintln(os.Stderr, "commandem: reading Copilot session: no saved session with that id")
		default:
			fmt.Fprintln(os.Stderr, "commandem: reading Copilot session: the local transcript could not be read")
		}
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
			_ = enc.Encode(map[string]string{"role": m.Role, "text": m.Text, "ts": m.Timestamp})
		} else {
			fmt.Printf("[%s] %s\n", m.Role, m.Text)
		}
	}
	return 0
}
