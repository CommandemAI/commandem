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

// ReadOwnerMessagesRule resolves the effective rule for the owner's own chat
// messages in a project from the owner's settings.toml: a per-project entry
// beats the global key, which beats the built-in default (label). Sources are
// default, global_setting, project_setting. A missing file is the default; an
// unreadable or unparsable file fails to "ask" (never silently looser than an
// unreadable "block" could have been). It never writes and never uses the
// migrating loader.
func ReadOwnerMessagesRule(project string) (rule, source string) {
	return readMessagesRule(project, "privacy_owner_messages")
}

// ReadOtherMessagesRule is the same resolution for text the owner did not
// write (relayed, automatic, agent and unknown authorship) and for every
// unattended request: keys privacy_other_messages and
// privacy_other_messages_projects, default label (log only). Under "ask" an
// unattended request is refused, because no one is there to answer.
func ReadOtherMessagesRule(project string) (rule, source string) {
	return readMessagesRule(project, "privacy_other_messages")
}

func readMessagesRule(project, key string) (rule, source string) {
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
	var s map[string]any
	if _, err := toml.Decode(string(data), &s); err != nil {
		return "ask", "default"
	}
	if projects, ok := s[key+"_projects"].(map[string]any); ok && project != "" {
		if v, _ := projects[project].(string); ValidPrivacyOwnerMessages[strings.TrimSpace(v)] {
			return strings.TrimSpace(v), "project_setting"
		}
	}
	if v, _ := s[key].(string); ValidPrivacyOwnerMessages[strings.TrimSpace(v)] {
		return strings.TrimSpace(v), "global_setting"
	}
	return "label", "default"
}
