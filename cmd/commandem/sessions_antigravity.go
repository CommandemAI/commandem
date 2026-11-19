package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/sources/antigravity"
)

// cmdAntigravitySessions serves `sessions --agent antigravity --view
// --session <id>`: a read-only view of agy's own display transcript. Listing is
// not offered; Commandem records the conversation id itself.
func cmdAntigravitySessions(view bool, sessionID string, n int, jsonOut bool, home string) int {
	if !view || sessionID == "" {
		fmt.Fprintln(os.Stderr, "commandem: sessions --agent antigravity requires --view and an exact --session")
		return 2
	}
	h, err := antigravity.ReadHistoryAt(home, sessionID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: reading Antigravity session: the local transcript could not be read")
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
