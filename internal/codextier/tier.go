package codextier

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Codex service tier, per account. Unset leaves the vendor config alone.
// A stored value is an override: default or priority, passed to the Codex
// launch as service_tier. The two names are the only ones this setting accepts.

const (
	TierDefault   = "default"
	TierPriority  = "priority"
	fileName      = "codex-service-tier.json"
	schemaVersion = 1
)

// ErrTier says the value is not default or priority.
var ErrTier = errors.New("codex service tier must be default or priority")

// ErrAccount says the account name is not a profile name.
var ErrAccount = errors.New("codex service tier account name is not a profile name")

// ErrNewerSchema refuses a write over a file this build does not understand.
var ErrNewerSchema = errors.New("codex service tier file is newer than this build")

type file struct {
	SchemaVersion int               `json:"schema_version"`
	Tiers         map[string]string `json:"tiers,omitempty"`
}

func accountKey(account string) (string, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		account = "default"
	}
	if len(account) > 48 || account[0] == '.' || strings.Contains(account, "/") || strings.Contains(account, "\\") {
		return "", ErrAccount
	}
	for _, r := range account {
		ok := r == '-' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
		if !ok {
			return "", ErrAccount
		}
	}
	return account, nil
}

func path() string { return support.Path(fileName) }

func load() (file, error) {
	p := path()
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return file{SchemaVersion: schemaVersion}, nil
		}
		return file{}, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		_, _ = store.QuarantineCorrupt(p)
		return file{SchemaVersion: schemaVersion}, nil
	}
	if f.SchemaVersion > schemaVersion {
		return f, ErrNewerSchema
	}
	if f.SchemaVersion == 0 {
		f.SchemaVersion = schemaVersion
	}
	return f, nil
}

// Get returns the account override, else the codex_service_tier preference.
// ok is false when neither is set.
// A newer or unreadable file is treated as no override so a launch still starts.
func Get(account string) (string, bool) {
	key, err := accountKey(account)
	if err != nil {
		return "", false
	}
	f, err := load()
	if err == nil && f.Tiers != nil {
		if tier, ok := f.Tiers[key]; ok && (tier == TierDefault || tier == TierPriority) {
			return tier, true
		}
	}
	// No per-account override: fall back to the codex_service_tier preference.
	prefs, perr := support.LoadPreferencesReadOnly()
	if perr != nil || (prefs.CodexServiceTier != TierDefault && prefs.CodexServiceTier != TierPriority) {
		return "", false
	}
	return prefs.CodexServiceTier, true
}

// Set records the override for one account. default and priority are both
// overrides; clearing is not this call. A newer file is left untouched.
func Set(account, tier string) error {
	if tier != TierDefault && tier != TierPriority {
		return ErrTier
	}
	key, err := accountKey(account)
	if err != nil {
		return err
	}
	f, err := load()
	if err != nil {
		return err
	}
	if f.Tiers == nil {
		f.Tiers = map[string]string{}
	}
	f.SchemaVersion = schemaVersion
	f.Tiers[key] = tier
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return store.WriteAtomic(path(), raw, 0o600)
}

// Clear removes the override for one account so it falls back to the
// codex_service_tier preference. Clearing an account with no override is a
// no-op. A newer file is left untouched.
func Clear(account string) error {
	key, err := accountKey(account)
	if err != nil {
		return err
	}
	f, err := load()
	if err != nil {
		return err
	}
	if _, ok := f.Tiers[key]; !ok {
		return nil
	}
	delete(f.Tiers, key)
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return store.WriteAtomic(path(), raw, 0o600)
}

// ExecArgs is the Codex CLI override for one exec launch. Nil when unset.
func ExecArgs(account string) []string {
	tier, ok := Get(account)
	if !ok {
		return nil
	}
	return []string{"-c", `service_tier="` + tier + `"`}
}

// ApplyExecArgs inserts ExecArgs ahead of the prompt marker.
func ApplyExecArgs(args []string, account string) []string {
	extra := ExecArgs(account)
	if len(extra) == 0 {
		return args
	}
	for i, a := range args {
		if a == "--" {
			out := make([]string, 0, len(args)+len(extra))
			out = append(out, args[:i]...)
			out = append(out, extra...)
			out = append(out, args[i:]...)
			return out
		}
	}
	return append(append([]string{}, args...), extra...)
}

// MergeConfig copies config and sets service_tier when this account has an
// override. The input map is not modified. A nil result means no config.
func MergeConfig(config map[string]any, account string) map[string]any {
	tier, ok := Get(account)
	if !ok {
		return config
	}
	out := make(map[string]any, len(config)+1)
	for k, v := range config {
		out[k] = v
	}
	out["service_tier"] = tier
	return out
}
