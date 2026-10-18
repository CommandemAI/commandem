package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

// authAlertCooldown bounds repeat alerts: a queue of runs failing on the same
// dead sign-in should page once, not once per run.
const authAlertCooldown = 30 * time.Minute

var authAlertProfile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)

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

// alertAuthFailureNotice deliberately ignores native detail. Its durable marker
// key separates admitted profiles and the explicit unknown bucket.
func alertAuthFailureNotice(n agents.AuthFailureNotice) {
	alertAuthFailureNoticeAt(n, support.Dir(), time.Now(), sendNotification)
}

func alertAuthFailureNoticeAt(n agents.AuthFailureNotice, dir string, now time.Time, send func(string, string) error) {
	if n.Agent != "claude" && n.Agent != "codex" && n.Agent != "gemini" {
		return
	}
	if n.Binding != "registry_home" && n.Binding != "native_default" {
		n.Profile = ""
	}
	// The runtime admits only registry profile slugs. Defense at this exported
	// notice boundary keeps a forged label from becoming notification content.
	if !authAlertProfile.MatchString(n.Profile) {
		n.Profile = ""
		n.Source = "unknown"
	}
	hash := sha256.Sum256([]byte(n.Agent + "\x00" + n.Profile))
	marker := filepath.Join(dir, fmt.Sprintf("auth_alert_%x", hash[:16]))
	if st, err := os.Stat(marker); err == nil && now.Sub(st.ModTime()) < authAlertCooldown {
		return
	}
	// As in the legacy adapter, the marker is best-effort. Concurrent
	// processes can both admit an alert; this is not an exactly-once store.
	_ = os.MkdirAll(dir, 0700)
	_ = os.WriteFile(marker, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0600)
	_ = os.Chtimes(marker, now, now)

	title := n.Agent + " authentication failed (account unknown)"
	if n.Profile != "" {
		title = n.Agent + " authentication failed (profile " + n.Profile + ")"
	}
	err := send(title, "Agent runs are failing. Fix: "+n.Remedy())
	interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "auth", notificationSurface(), err)
}
