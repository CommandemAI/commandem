package main

import (
	"net/http"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
)

// ServeHTTP owns authentication and rate admission. This reader reuses the
// CLI's no-lock, no-quarantine inspection contract; it never retries delivery
// or resolves a conflict. InspectionPath also avoids support-dir migration.
func (s *webServer) handleCollaborationRecoveryInbox(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	store := collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil)
	inbox, err := collabsync.InspectRecoveryInbox(store)
	if err != nil {
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "recovery inbox unavailable"})
		return
	}
	webJSON(w, http.StatusOK, collaborationRecoveryInboxResponse{SchemaVersion: 1, RecoveryInbox: inbox})
}
