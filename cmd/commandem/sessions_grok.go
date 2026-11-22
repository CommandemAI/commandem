package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/grok"
)

// cmdGrokSessions serves `sessions --agent grok --view --session <id>`: a
// read-only view of Grok Build's own saved transcript, read from local files
// without starting Grok. Listing is not offered.
func cmdGrokSessions(cfg registry.ProjectConfig, view bool, sessionID string, n int, jsonOut bool, home string) int {
	if !view || sessionID == "" {
		fmt.Fprintln(os.Stderr, "commandem: sessions --agent grok requires --view and an exact --session")
		return 2
	}
	h, err := grok.ReadHistoryAt(home, cfg.WorkingDir, sessionID)
	if err != nil {
		switch {
		case errors.Is(err, grok.ErrUnsupported):
			fmt.Fprintln(os.Stderr, "commandem: reading Grok session: this saved session format is not supported")
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintln(os.Stderr, "commandem: reading Grok session: no saved session with that id")
		default:
			fmt.Fprintln(os.Stderr, "commandem: reading Grok session: the local transcript could not be read")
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
