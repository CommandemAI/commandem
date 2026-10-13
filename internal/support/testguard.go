package support

import (
	"errors"
	"os"
	"testing"
)

// startupHome is $HOME as the process saw it at package init, before any
// test's t.Setenv("HOME", ...) could replace it. For a `go test` binary that
// is the real user's home (inherited from the shell that ran `go test`).
var startupHome = os.Getenv("HOME")

// ErrTestWritesRealSettings is returned when a test binary tries to write the
// settings file of the home it was launched from, i.e. the owner's real
// settings.toml.
var ErrTestWritesRealSettings = errors.New("refusing to write the real settings.toml from a test binary: isolate the test with t.Setenv(\"COMMANDEM_HOME\", t.TempDir()) or t.Setenv(\"HOME\", t.TempDir())")

// guardTestSettingsWrite refuses a settings write from a test binary that has
// isolated neither COMMANDEM_HOME nor HOME.
//
// Why it exists (2026-10-13): TestSavePreferences_ValidModes called
// SavePreferences(Preferences{DefaultMode: mode}) with no isolation, so every
// `go test ./...` (including the pre-push hook, which parallel agents run all
// day) rewrote the owner's REAL settings.toml with a near-zero struct. The
// comment-preserving writer then deleted every key whose new value was zero:
// [roles] (super_floor=off, demotion_mode=never), a2a_enabled, and the rest.
// The owner's "stop demoting Opus" setting silently reverted to the built-in
// defaults several times a day. A watcher on the file convicted it (the write
// landed 2s after support.test started), and a fake-HOME run plus a per-test
// bisect named the test. Fixing that one test does not stop the next one, so
// the write path itself refuses: a test that forgets to isolate now fails
// loudly instead of clobbering real state.
//
// The production binary is unaffected: testing.Testing() is false outside a
// test binary.
func guardTestSettingsWrite() error {
	if !testing.Testing() {
		return nil
	}
	if homeOverride() != "" {
		return nil
	}
	if startupHome != "" && os.Getenv("HOME") == startupHome {
		return ErrTestWritesRealSettings
	}
	return nil
}
