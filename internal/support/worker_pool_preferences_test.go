package support

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The wire spelling deliberately avoids a compile-time dependency on a new
// field: these controls also run against the original, unchanged production.
func workerPoolSupportValue(t *testing.T, p Preferences) (int, bool) {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(b, &values); err != nil {
		t.Fatal(err)
	}
	raw, ok := values["max_fanout"]
	if !ok {
		return 0, false
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("max_fanout must be an integer: %v", err)
	}
	return value, true
}

func workerPoolSupportAssign(t *testing.T, p *Preferences, n int) {
	t.Helper()
	if err := json.Unmarshal([]byte(fmt.Sprintf(`{"max_fanout":%d}`, n)), p); err != nil {
		t.Fatal(err)
	}
}

const workerPoolSupportFixture = `# retained capacity fixture
schema_version = 1
default_mode = "plan"
worker_mem_limit_mb = 256
# change only the capacity key below
max_fanout = 5

[roles]
super_floor = "hard"
worker = "codex/default@medium;account=fixture-profile"

[roles.tasks]
implement = "worker"

[limits]
on_exhausted = "queue"

[future.fixture]
keep = "opaque account metadata"
count = 7
`

func workerPoolSupportSeed(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := SettingsPath()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func workerPoolSupportRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func workerPoolSupportWithoutCapacity(b []byte) []byte {
	return regexp.MustCompile(`(?m)^max_fanout[ \t]*=.*\n?`).ReplaceAll(b, nil)
}

type workerPoolSupportEntry struct {
	Mode fs.FileMode
	Time time.Time
	Hash [32]byte
}

func workerPoolSupportTree(t *testing.T) map[string]workerPoolSupportEntry {
	t.Helper()
	entries := map[string]workerPoolSupportEntry{}
	if err := filepath.Walk(Dir(), func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(Dir(), path)
		if err != nil {
			return err
		}
		// settings.toml.lck is withPrefsLock's permanent lock sentinel
		// (opened/created on every SavePreferences call, even a refused one,
		// before the refusal is even decided -- same documented, harmless
		// "never removed" doctrine as agents.lock.lck elsewhere in the
		// project). Its appearance is lock plumbing, not a settings change,
		// so it must not fail an "unchanged tree" assertion.
		if strings.HasSuffix(rel, ".lck") {
			return nil
		}
		e := workerPoolSupportEntry{Mode: info.Mode(), Time: info.ModTime()}
		if info.IsDir() {
			// A directory's mtime bumps whenever ANY entry inside it is
			// created/removed/renamed -- including the .lck sentinel above,
			// which this helper deliberately treats as invisible plumbing.
			// Comparing directory identity by mode only (never mtime) keeps
			// that invisibility consistent one level up.
			e.Time = time.Time{}
		}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			e.Hash = sha256.Sum256(b)
		}
		entries[rel] = e
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestWorkerPoolPreferencesInternalZeroInherits(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_MAX_FANOUT", "")
	var p Preferences
	workerPoolSupportAssign(t, &p, 0)
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	if raw := workerPoolSupportRead(t, SettingsPath()); strings.Contains(string(raw), "max_fanout") {
		t.Fatalf("internal zero persisted instead of inheriting: %s", raw)
	}
	loaded, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if value, present := workerPoolSupportValue(t, loaded); present || value != 0 {
		t.Fatalf("zero must be omitted from JSON: value=%d present=%t", value, present)
	}
	loaded.ApplyEnv()
	if got := os.Getenv("COMMANDEM_MAX_FANOUT"); got != "" {
		t.Fatalf("zero seeded an explicit ceiling: %q", got)
	}
}

func TestWorkerPoolPreferencesRoundTripPreservesUnrelated(t *testing.T) {
	for n := 1; n <= 16; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			path := workerPoolSupportSeed(t, workerPoolSupportFixture)
			before := workerPoolSupportRead(t, path)
			p, err := LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			workerPoolSupportAssign(t, &p, n)
			if err := SavePreferences(p); err != nil {
				t.Fatal(err)
			}
			after := workerPoolSupportRead(t, path)
			if !strings.Contains(string(after), fmt.Sprintf("max_fanout = %d\n", n)) {
				t.Errorf("requested capacity %d was not persisted: %s", n, after)
			}
			if !bytes.Equal(workerPoolSupportWithoutCapacity(before), workerPoolSupportWithoutCapacity(after)) {
				t.Errorf("capacity save changed unrelated comments/settings/tables:\nbefore=%s\nafter=%s", before, after)
			}
			loaded, err := LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			if value, present := workerPoolSupportValue(t, loaded); !present || value != n {
				t.Errorf("capacity lost from JSON roundtrip: value=%d present=%t want=%d", value, present, n)
			}
			if loaded.DefaultMode != "plan" || loaded.WorkerMemLimitMB != 256 || loaded.Roles["worker"] != "codex/default@medium;account=fixture-profile" || loaded.RolesTasks["implement"] != "worker" || loaded.Limits.OnExhausted != "queue" || loaded.SchemaVersion != CurrentPrefsSchemaVersion {
				t.Errorf("unrelated typed preferences changed: %+v", loaded)
			}
		})
	}
}

func TestWorkerPoolPreferencesInvalidSaveIsReadOnly(t *testing.T) {
	for _, n := range []int{-1, 17, 1_000_000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			workerPoolSupportSeed(t, workerPoolSupportFixture)
			p, err := LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			workerPoolSupportAssign(t, &p, n)
			before := workerPoolSupportTree(t)
			if err := SavePreferences(p); err == nil || !strings.Contains(err.Error(), "max_fanout") {
				t.Errorf("invalid capacity %d was not rejected by its validation: %v", n, err)
			}
			if after := workerPoolSupportTree(t); !reflect.DeepEqual(before, after) {
				t.Errorf("invalid capacity %d changed owned settings tree", n)
			}
		})
	}
}

func TestWorkerPoolPreferencesClearPreservesUnrelated(t *testing.T) {
	path := workerPoolSupportSeed(t, workerPoolSupportFixture)
	before := workerPoolSupportRead(t, path)
	p, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	workerPoolSupportAssign(t, &p, 0)
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	after := workerPoolSupportRead(t, path)
	if strings.Contains(string(after), "max_fanout") {
		t.Errorf("clear retained saved capacity: %s", after)
	}
	if !bytes.Equal(workerPoolSupportWithoutCapacity(before), after) {
		t.Error("clear changed unrelated comments/settings/tables")
	}
}

func TestWorkerPoolPreferencesSupportHandEditedZeroClear(t *testing.T) {
	path := workerPoolSupportSeed(t, strings.Replace(workerPoolSupportFixture, "max_fanout = 5", "max_fanout = 0", 1))
	before := workerPoolSupportRead(t, path)
	p, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	workerPoolSupportAssign(t, &p, 0)
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	after := workerPoolSupportRead(t, path)
	retained := strings.Contains(string(after), "max_fanout")
	t.Logf("hand-edited zero after internal clear: key_retained=%t", retained)
	if retained {
		t.Error("internal clear retained literal max_fanout = 0 instead of removing its key")
	}
	if !bytes.Equal(workerPoolSupportWithoutCapacity(before), workerPoolSupportWithoutCapacity(after)) {
		t.Error("zero-spelling clear changed unrelated comments/settings/tables")
	}
}

func TestWorkerPoolPreferencesFutureSchemaRefusesSetAndClear(t *testing.T) {
	for _, n := range []int{0, 16} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			workerPoolSupportSeed(t, strings.Replace(workerPoolSupportFixture, "schema_version = 1", "schema_version = 99", 1))
			p, err := LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			workerPoolSupportAssign(t, &p, n)
			before := workerPoolSupportTree(t)
			if err := SavePreferences(p); !errors.Is(err, ErrPrefsFromNewerBinary) {
				t.Errorf("future schema write was not refused: %v", err)
			}
			if after := workerPoolSupportTree(t); !reflect.DeepEqual(before, after) {
				t.Error("future schema refusal changed settings tree")
			}
		})
	}
}

func TestWorkerPoolPreferencesApplyEnvAuthority(t *testing.T) {
	for _, tc := range []struct {
		name  string
		saved int
		env   string
		want  string
	}{
		{"internal_zero", 0, "", ""},
		{"saved_minimum", 1, "", "1"},
		{"saved_maximum", 16, "", "16"},
		{"blank_env", 16, " \t ", "16"},
		{"invalid_saved_negative", -1, "", ""},
		{"invalid_saved_above_cap", 17, "", ""},
		{"explicit_four", 16, "4", "4"},
		{"explicit_huge", 16, "999", "999"},
		{"explicit_zero", 16, "0", "0"},
		{"explicit_invalid", 16, "garbage", "garbage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_MAX_FANOUT", tc.env)
			var p Preferences
			workerPoolSupportAssign(t, &p, tc.saved)
			p.ApplyEnv()
			if got := os.Getenv("COMMANDEM_MAX_FANOUT"); got != tc.want {
				t.Errorf("saved=%d env=%q produced %q want %q", tc.saved, tc.env, got, tc.want)
			}
		})
	}
}
