// Package pluginrun contains plugin invocation containment: a per-invocation
// timeout, process-group kill, and a persisted consecutive-failure counter
// that disables a plugin after repeated failures. Logic lives here so the
// plugin verb file stays thin (CLAUDE.md).
package pluginrun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// SchemaVersion is this binary's plugin-health schema. Reads tolerate a newer
// stamp; a write refuses to rewrite a file stamped newer than it knows.
const SchemaVersion = 1

const (
	// DefaultTimeout bounds one plugin invocation when nothing overrides it.
	DefaultTimeout = 10 * time.Minute
	// DefaultMaxFailures is the consecutive-failure count that disables a plugin.
	DefaultMaxFailures = 5
)

// Entry is one plugin's health. Fields are additive; never rename.
type Entry struct {
	ConsecutiveFailures int    `json:"consecutive_failures"`
	TotalFailures       int    `json:"total_failures,omitempty"`
	LastFailure         string `json:"last_failure,omitempty"` // RFC3339
	LastReason          string `json:"last_reason,omitempty"`
	Disabled            bool   `json:"disabled,omitempty"`
	DisabledReason      string `json:"disabled_reason,omitempty"`
	DisabledAt          string `json:"disabled_at,omitempty"`
}

// File is plugin-health.json.
type File struct {
	SchemaVersion  int              `json:"schema_version"`
	TimeoutSeconds int              `json:"timeout_seconds,omitempty"` // saved default timeout; 0 = DefaultTimeout
	Plugins        map[string]Entry `json:"plugins"`
}

// Load reads the health file. A corrupt file is quarantined and read as empty.
func Load(path string) File {
	var f File
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &f) != nil {
			_, _ = store.QuarantineCorrupt(path)
			f = File{}
		}
	}
	if f.SchemaVersion == 0 {
		f.SchemaVersion = SchemaVersion
	}
	if f.Plugins == nil {
		f.Plugins = map[string]Entry{}
	}
	return f
}

func save(path string, f File) error {
	if f.SchemaVersion > SchemaVersion {
		return fmt.Errorf("plugin-health.json written by a newer commandem (v%d > v%d); refusing to rewrite", f.SchemaVersion, SchemaVersion)
	}
	f.SchemaVersion = SchemaVersion
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

// Mutate runs fn on the freshly loaded file under an exclusive lock.
func Mutate(path string, fn func(f *File)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.WithLock(path, func() error {
		f := Load(path)
		fn(&f)
		return save(path, f)
	})
}

// MaxFailures honors COMMANDEM_PLUGIN_MAX_FAILURES, else the default.
func MaxFailures() int {
	if n, err := strconv.Atoi(os.Getenv("COMMANDEM_PLUGIN_MAX_FAILURES")); err == nil && n > 0 {
		return n
	}
	return DefaultMaxFailures
}

// ResolveTimeout picks flag > COMMANDEM_PLUGIN_TIMEOUT > saved > default.
// A zero or negative flag value means "use the lower layers".
func ResolveTimeout(flag time.Duration, saved File) time.Duration {
	if flag > 0 {
		return flag
	}
	if d, err := time.ParseDuration(os.Getenv("COMMANDEM_PLUGIN_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	if saved.TimeoutSeconds > 0 {
		return time.Duration(saved.TimeoutSeconds) * time.Second
	}
	return DefaultTimeout
}

// DisabledReason reports whether name is disabled and why.
func DisabledReason(path, name string) (string, bool) {
	e := Load(path).Plugins[name]
	if !e.Disabled {
		return "", false
	}
	return e.DisabledReason, true
}

// Record notes one invocation outcome. Success resets the streak; a failure
// increments it and disables the plugin at MaxFailures.
func Record(path, name string, failed bool, reason string) error {
	return Mutate(path, func(f *File) {
		e := f.Plugins[name]
		if !failed {
			if e.ConsecutiveFailures == 0 {
				return
			}
			e.ConsecutiveFailures = 0
			f.Plugins[name] = e
			return
		}
		e.ConsecutiveFailures++
		e.TotalFailures++
		e.LastFailure = time.Now().UTC().Format(time.RFC3339)
		e.LastReason = reason
		if n := MaxFailures(); e.ConsecutiveFailures >= n && !e.Disabled {
			e.Disabled = true
			e.DisabledAt = e.LastFailure
			e.DisabledReason = fmt.Sprintf("disabled after %d consecutive failures (last: %s); re-enable with `commandem plugins enable %s`", e.ConsecutiveFailures, reason, name)
		}
		f.Plugins[name] = e
	})
}

// Enable clears the disabled state and streak. Reports whether anything changed.
func Enable(path, name string) (bool, error) {
	changed := false
	err := Mutate(path, func(f *File) {
		e, ok := f.Plugins[name]
		if !ok || (!e.Disabled && e.ConsecutiveFailures == 0) {
			return
		}
		changed = true
		e.Disabled, e.DisabledReason, e.DisabledAt, e.ConsecutiveFailures = false, "", "", 0
		f.Plugins[name] = e
	})
	return changed, err
}

// SetTimeout saves the default timeout (0 clears it).
func SetTimeout(path string, d time.Duration) error {
	return Mutate(path, func(f *File) { f.TimeoutSeconds = int(d / time.Second) })
}
