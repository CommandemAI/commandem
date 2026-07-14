package support

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// Preferences holds user-configurable global defaults for commandem.
// Stored as TOML in ~/Library/Application Support/commandem/settings.toml --
// a hand-editable settings file (comments allowed, `commandem prefs --edit`),
// with `commandem prefs --json` as the machine-readable wire form the app reads.
// The json tags drive `--json`; the toml tags drive the on-disk file.
// BurntSushi's toml tags need care to keep the file minimal (only keys you
// actually set): `omitempty` omits empty strings but NOT numeric 0, while
// `omitzero` omits 0 but NOT empty strings. So strings use omitempty and ints
// use omitzero -- each with the option that actually drops its zero value.
type Preferences struct {
	DefaultMode         string `json:"default_mode,omitempty" toml:"default_mode,omitempty"`
	WorkerMemLimitMB    int    `json:"worker_mem_limit_mb,omitempty" toml:"worker_mem_limit_mb,omitzero"`
	AttentionDecayHours int    `json:"attention_decay_hours,omitempty" toml:"attention_decay_hours,omitzero"`
	NtfyTopic           string `json:"ntfy_topic,omitempty" toml:"ntfy_topic,omitempty"`
	// Lang is the preferred UI locale (language subtag, e.g. "es"). Empty
	// means "detect from the environment". The COMMANDEM_LANG env var overrides
	// this for a single invocation. See internal/i18n.
	Lang string `json:"lang,omitempty" toml:"lang,omitempty"`

	// Local-model selection. These live in settings.toml rather than only in the
	// environment for a load-bearing reason: the menubar app is a GUI process, so
	// it inherits launchd's environment, NOT your shell's. A COMMANDEM_LOCAL_LLM_MODEL
	// exported in ~/.zshrc therefore works in the terminal and is SILENTLY INVISIBLE
	// to the app. A pref is seen by both. Env still wins when set (the escape hatch);
	// prefs are the persistent default. See ApplyEnv.
	LocalLLMURL   string `json:"local_llm_url,omitempty" toml:"local_llm_url,omitempty"`
	LocalLLMModel string `json:"local_llm_model,omitempty" toml:"local_llm_model,omitempty"`
	LocalLLMTier  string `json:"local_llm_tier,omitempty" toml:"local_llm_tier,omitempty"`
}

// SettingsPath returns the absolute path to settings.toml.
func SettingsPath() string {
	return Path("settings.toml")
}

// legacyPrefsPath is the pre-TOML JSON file. Read once for migration.
func legacyPrefsPath() string {
	return Path("preferences.json")
}

// settingsHeader is prepended to every programmatic write so the file always
// points the reader at how to edit it. Hand-edits (via `--edit` or the in-app
// editor) write the literal buffer and keep any comments the user added; only
// `commandem prefs <key> <value>` re-encodes canonically.
const settingsHeader = "# commandem settings -- edit by hand or via `commandem prefs <key> <value>`.\n" +
	"# Run `commandem prefs` to list keys, `commandem prefs --edit` to open this file.\n\n"

// LoadPreferences reads settings.toml. A missing file returns a zero-value
// Preferences (every field empty, meaning "use the hardcoded default"). If
// settings.toml is absent but the legacy preferences.json exists, it is
// migrated once (read, re-written as TOML) and returned. A parse error is
// returned so the caller can decide whether to surface it or degrade.
func LoadPreferences() (Preferences, error) {
	var p Preferences
	path := SettingsPath()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// One-time migration from the legacy JSON file, if present.
			if mp, ok := loadLegacyJSON(); ok {
				_ = SavePreferences(mp) // best-effort; the values still return
				return mp, nil
			}
			return p, nil
		}
		return p, fmt.Errorf("read settings: %w", err)
	}
	if err := toml.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("parse settings: %w", err)
	}
	return p, nil
}

// loadLegacyJSON reads the pre-TOML preferences.json for a one-time migration.
// Returns ok=false if the file is missing or unparseable (migration is skipped,
// not fatal).
func loadLegacyJSON() (Preferences, bool) {
	var p Preferences
	path := legacyPrefsPath()
	if path == "" {
		return p, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p, false
	}
	if json.Unmarshal(data, &p) != nil {
		return p, false
	}
	return p, true
}

// ValidModeNames lists the claude --permission-mode values commandem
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

// SavePreferences validates and writes settings.toml atomically (canonical
// re-encode; comments are not preserved -- hand-edit the file to keep them).
// An empty DefaultMode means "no preference" (the hardcoded default applies);
// a non-empty value must be in ValidModeNames.
func SavePreferences(p Preferences) error {
	if p.DefaultMode != "" && !ValidModeNames[p.DefaultMode] {
		return fmt.Errorf("invalid default_mode %q", p.DefaultMode)
	}
	path := SettingsPath()
	if path == "" {
		return errors.New("could not determine settings path")
	}
	var buf bytes.Buffer
	buf.WriteString(settingsHeader)
	if err := toml.NewEncoder(&buf).Encode(p); err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	// Inline WriteAtomic logic to avoid an import cycle (store imports
	// support). The same tmp+rename discipline applies.
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return fmt.Errorf("mkdir for settings: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write settings tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename settings: %w", err)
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

// ApplyEnv seeds the local-model environment from the saved preferences, WITHOUT
// overriding anything already set. Order of authority: explicit env (a shell
// export or a trusted .env) > settings.toml > unset.
//
// This one function is what makes `commandem model <name>` stick everywhere: every
// existing os.Getenv("COMMANDEM_LOCAL_LLM_*") read site in internal/llm keeps
// working unchanged, and the GUI app -- which never sees your shell env -- now
// picks up the same model the CLI uses.
func (p Preferences) ApplyEnv() {
	setIfUnset := func(k, v string) {
		if strings.TrimSpace(v) == "" {
			return
		}
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return // explicit env wins
		}
		_ = os.Setenv(k, v)
	}
	setIfUnset("COMMANDEM_LOCAL_LLM_URL", p.LocalLLMURL)
	setIfUnset("COMMANDEM_LOCAL_LLM_MODEL", p.LocalLLMModel)
	setIfUnset("COMMANDEM_LOCAL_LLM_TIER", p.LocalLLMTier)
}
