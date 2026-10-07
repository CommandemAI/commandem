package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

// authAlertCooldown bounds repeat alerts: a queue of runs failing on the same
// dead sign-in should page once, not once per run.
const authAlertCooldown = 30 * time.Minute

// alertAuthFailure notifies the owner that agent's sign-in is dead and names
// the in-product fix. The marker file's mtime is the cross-process dedupe.
func alertAuthFailure(agent, _ string) {
	marker := filepath.Join(support.Dir(), "auth_alert_"+agent)
	if st, err := os.Stat(marker); err == nil && time.Since(st.ModTime()) < authAlertCooldown {
		return
	}
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	_ = os.WriteFile(marker, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	err := sendNotification(agent+" sign-in expired", "Agent runs are failing. Fix: "+agents.SignInFix(agent))
	interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "auth", notificationSurface(), err)
}
