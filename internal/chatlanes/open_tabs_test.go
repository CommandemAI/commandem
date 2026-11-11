//go:build darwin || linux

package chatlanes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openFixture(t *testing.T, when time.Time, started bool) (string, string) {
	t.Helper()
	// testing.TempDir's numbered directory uses 0777 masked by the caller.
	// Build the actual publisher directory explicitly; parent privacy alone
	// does not meet the product's exact 0700 boundary.
	dir := filepath.Join(t.TempDir(), "presence")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("FIXTURE_INVALID: publisher directory is not private: %v %v", info, err)
	}
	name := filepath.Join(dir, "4201.fixture.json")
	p := map[string]any{"schema_version": 1, "owner_pid": 4201, "owner_lstart": "fixture-birth", "observed_at": when.UTC().Format(time.RFC3339Nano), "tabs": []map[string]any{{"project": "Harbor", "preference_key": "Harbor\x01tab:4", "agent": "codex", "chat_started": started}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, name
}

func TestOpenTabPresenceIsObservationNotAChildProcess(t *testing.T) {
	now := time.Now()
	dir, _ := openFixture(t, now, false)
	got := ReadOpenTabs(dir, now)
	if got.SourceStatus != SourceAvailable || len(got.Tabs) != 1 || len(got.Warnings) != 0 {
		t.Fatalf("healthy report: %+v", got)
	}
	tab := got.Tabs[0]
	if tab.Project != "Harbor" || tab.PreferenceKey != "Harbor\x01tab:4" || tab.State != OpenTabStateNotStarted || tab.OwnerPID != 4201 {
		t.Fatalf("identity: %+v", tab)
	}
	raw, _ := json.Marshal(tab)
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(raw, &keys)
	for _, k := range []string{"pid", "address", "session_id"} {
		if _, exists := keys[k]; exists {
			t.Fatalf("presence invented live metadata: %s", raw)
		}
	}
}
func TestOpenTabPresenceOpposesStartedStaleAndFuture(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name    string
		at      time.Time
		started bool
	}{{"started", now, true}, {"stale", now.Add(-OpenPresenceMaxAge - time.Second), false}, {"future", now.Add(time.Second), false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := openFixture(t, tc.at, tc.started)
			got := ReadOpenTabs(dir, now)
			if got.SourceStatus != SourceAvailable || len(got.Tabs) != 0 {
				t.Fatalf("ineligible tab reported or directory not reached: %+v", got)
			}
			if tc.started {
				if len(got.Warnings) != 0 {
					t.Fatalf("healthy started publisher did not reach its row: %+v", got)
				}
			} else if len(got.Warnings) != 1 || got.Warnings[0] != "stale_or_future_presence" {
				t.Fatalf("age discriminator not reached: %+v", got)
			}
		})
	}
}
func TestOpenTabPresenceRefusesUnsafeAndAmbiguousSources(t *testing.T) {
	now := time.Now()
	t.Run("directory-mode", func(t *testing.T) {
		dir, _ := openFixture(t, now, false)
		if err := os.Chmod(dir, 0755); err != nil {
			t.Fatal(err)
		}
		got := ReadOpenTabs(dir, now)
		if got.SourceStatus != SourceInvalid || len(got.Tabs) != 0 || len(got.Warnings) != 1 || got.Warnings[0] != "unsafe_presence_directory" {
			t.Fatalf("directory-mode boundary not reached: %+v", got)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir, name := openFixture(t, now, false)
		raw, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		target := filepath.Join(t.TempDir(), "target")
		if e = os.WriteFile(target, raw, 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(name); e != nil {
			t.Fatal(e)
		}
		if e = os.Symlink(target, name); e != nil {
			t.Fatal(e)
		}
		got := ReadOpenTabs(dir, now)
		if got.SourceStatus != SourceAvailable || len(got.Tabs) != 0 || len(got.Warnings) != 1 || got.Warnings[0] != "invalid_presence_publisher" {
			t.Fatalf("symlink boundary not reached: %+v", got)
		}
	})
	t.Run("permissions", func(t *testing.T) {
		dir, name := openFixture(t, now, false)
		if e := os.Chmod(name, 0644); e != nil {
			t.Fatal(e)
		}
		got := ReadOpenTabs(dir, now)
		if got.SourceStatus != SourceAvailable || len(got.Tabs) != 0 || len(got.Warnings) != 1 || got.Warnings[0] != "invalid_presence_publisher" {
			t.Fatalf("file-mode boundary not reached: %+v", got)
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		dir, name := openFixture(t, now, false)
		raw, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "4201.second.json"), raw, 0600); e != nil {
			t.Fatal(e)
		}
		got := ReadOpenTabs(dir, now)
		if got.SourceStatus != SourceAvailable || len(got.Tabs) != 0 || len(got.Warnings) != 1 || got.Warnings[0] != "ambiguous_presence_tab" {
			t.Fatalf("ambiguous namespace selected: %+v", got)
		}
	})
}
