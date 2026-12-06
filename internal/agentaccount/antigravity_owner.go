package agentaccount

import (
	"os"
	"path/filepath"
	"regexp"
)

var antigravityConversationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// AntigravityConversationOwner finds the Antigravity profile whose runtime
// HOME holds .gemini/antigravity-cli/brain/<id>. A restarted tab can resume
// without --account (the app omits it for the default), and agy then looks
// under the wrong HOME and reports "conversation not found" although the
// history is intact in a named profile (beta bug, 2026-12-06). ok is false
// when no profile, or more than one, holds the id.
func AntigravityConversationOwner(id string) (Profile, bool, error) {
	if !antigravityConversationID.MatchString(id) {
		return Profile{}, false, nil
	}
	profiles, err := List("antigravity")
	if err != nil {
		return Profile{}, false, err
	}
	var owner Profile
	found := 0
	for _, p := range profiles {
		home := p.RuntimeHome("antigravity")
		if home == "" {
			if home, err = os.UserHomeDir(); err != nil {
				continue
			}
		}
		if st, err := os.Stat(filepath.Join(home, ".gemini", "antigravity-cli", "brain", id)); err == nil && st.IsDir() {
			owner = p
			found++
		}
	}
	if found != 1 {
		return Profile{}, false, nil
	}
	return owner, true, nil
}
