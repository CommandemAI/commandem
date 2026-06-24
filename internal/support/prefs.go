package support

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Preferences holds user-configurable global defaults for polaris.
// Stored in ~/Library/Application Support/polaris/preferences.json.
type Preferences struct {
	DefaultMode         string `json:"default_mode,omitempty"`
	WorkerMemLimitMB    int    `json:"worker_mem_limit_mb,omitempty"`
	AttentionDecayHours int    `json:"attention_decay_hours,omitempty"`
	NtfyTopic           string `json:"ntfy_topic,omitempty"`
	// Lang is the preferred UI locale (language subtag, e.g. "es"). Empty
	// means "detect from the environment". The POLARIS_LANG env var overrides
	// this for a single invocation. See internal/i18n.
	Lang string `json:"lang,omitempty"`
}

// PrefsPath returns the absolute path to preferences.json.
func PrefsPath() string {
	return Path("preferences.json")
}

// LoadPreferences reads the preferences file. A missing file returns
// a zero-value Preferences (every field empty, meaning "use the
// hardcoded default"). A parse error is returned so the caller can
// decide whether to surface it or degrade gracefully.
func LoadPreferences() (Preferences, error) {
	var p Preferences
	path := PrefsPath()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p, nil
		}
		return p, fmt.Errorf("read preferences: %w", err)
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("parse preferences: %w", err)
	}
	return p, nil
}

// ValidModeNames lists the claude --permission-mode values polaris
// recognizes, used for validation in SavePreferences and the prefs
// verb. Duplicated from internal/agents to avoid a dependency cycle
// (support is imported by agents, not the reverse).
var ValidModeNames = map[string]bool{
	"plan":              true,
	"acceptEdits":       true,
	"dontAsk":           true,
	"bypassPermissions": true,
	"default":           true,
}

// SavePreferences validates and writes the preferences file atomically.
// An empty DefaultMode means "no preference" (the hardcoded default
// applies); a non-empty value must be in ValidModeNames.
func SavePreferences(p Preferences) error {
	if p.DefaultMode != "" && !ValidModeNames[p.DefaultMode] {
		return fmt.Errorf("invalid default_mode %q", p.DefaultMode)
	}
	path := PrefsPath()
	if path == "" {
		return errors.New("could not determine preferences path")
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal preferences: %w", err)
	}
	// Inline WriteAtomic logic to avoid an import cycle (store imports
	// support). The same tmp+rename discipline applies.
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return fmt.Errorf("mkdir for preferences: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write preferences tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename preferences: %w", err)
	}
	return nil
}

// DefaultModeOr returns the preference's DefaultMode if non-empty,
// otherwise the provided fallback. This is the single call site for
// the three-tier precedence: explicit flag > preference > hardcoded.
func (p Preferences) DefaultModeOr(fallback string) string {
	if p.DefaultMode != "" {
		return p.DefaultMode
	}
	return fallback
}
