package announce

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/support"
)

// NamedNotAccepted is the closed, content-free reason a stored named note was
// not delivered to a live lane yet. The app records it (one small file per
// note) when it evaluates the note and cannot hand it to a tab; the receipt
// projection only reads it. It never gates delivery. Mirrored in
// contract/vocab.json as announce_not_accepted_reasons (both sides tested).
var NamedNotAccepted = []string{
	"no_matching_lane", "ambiguous_lanes", "quota_hold", "restored_quota_binding",
	"not_connected", "loading", "generation_mismatch", "process_not_running",
	"pending_confirmation", "pending_plan", "private_chat", "tier_routing_pending",
	"demotion_pending", "matrix_bridge_armed",
}

// NamedWhyDir holds <id>.json sidecars, separate from the note mailbox so the
// mailbox's own validators and file caps are unaffected.
func NamedWhyDir() string { return support.Path("announce_named_why") }

// ReadNamedWhy returns the recorded reason for one note, or "" when none is
// recorded or the value is outside the closed vocabulary.
func ReadNamedWhy(id string) string {
	dir := NamedWhyDir()
	if dir == "" || sanitizeReceiptID(id) != id {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil || len(b) > 1024 {
		return ""
	}
	var v struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	for _, ok := range NamedNotAccepted {
		if v.Reason == ok {
			return v.Reason
		}
	}
	return ""
}
