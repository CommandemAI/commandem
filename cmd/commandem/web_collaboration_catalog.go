package main

import (
	"net/http"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// Auth/rate handling stays in ServeHTTP. This adapter exposes the existing
// content-free CLI read contract, never a provider call or mutation route.
func (s *webServer) handleCollaborationCatalog(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	snapshot, err := collabsync.LoadCollaborationSurfaceWithWatchHealth(
		collabsync.DefaultOperationsStore(), collabsync.DefaultLocalMarkdownWatchHealthStore(), time.Now().UTC())
	if err == nil {
		err = collabsync.ValidateCollaborationSurface(snapshot)
	}
	if err != nil {
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "collaboration catalog unavailable"})
		return
	}
	webJSON(w, http.StatusOK, collaborationSyncResponse{
		SchemaVersion:     collabsync.CollaborationSurfaceSchemaVersion,
		Action:            collabsync.SurfaceContract,
		CollaborationSync: &snapshot,
	})
}
