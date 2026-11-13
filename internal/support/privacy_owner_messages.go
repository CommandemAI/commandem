package support

import (
	"errors"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// Owner-message privacy rule values (contract/vocab.json
// privacy_owner_messages_rules). Kept here so the settings layer needs no
// import of the gate.
var ValidPrivacyOwnerMessages = map[string]bool{"label": true, "ask": true, "block": true}

// ReadOwnerMessagesRule resolves the effective rule for a project from the
// owner's settings.toml: a per-project entry beats the global key, which beats
// the built-in default (label). Sources are default, global_setting,
// project_setting. A missing file is the default; an unreadable or unparsable
// file fails to "ask" (never silently looser than an unreadable "block" could
// have been). It never writes and never uses the migrating loader.
func ReadOwnerMessagesRule(project string) (rule, source string) {
	path := InspectionPath("settings.toml")
	if path == "" {
		return "label", "default"
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "label", "default"
	}
	if err != nil {
		return "ask", "default"
	}
	var s struct {
		Global   string            `toml:"privacy_owner_messages"`
		Projects map[string]string `toml:"privacy_owner_messages_projects"`
	}
	if _, err := toml.Decode(string(data), &s); err != nil {
		return "ask", "default"
	}
	if v := strings.TrimSpace(s.Projects[project]); project != "" && ValidPrivacyOwnerMessages[v] {
		return v, "project_setting"
	}
	if v := strings.TrimSpace(s.Global); ValidPrivacyOwnerMessages[v] {
		return v, "global_setting"
	}
	return "label", "default"
}
