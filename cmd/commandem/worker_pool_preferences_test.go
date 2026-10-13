package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
)

// These tests compile against the original Preferences: input uses the pinned
// JSON/TOML key or existing string API, not a not-yet-implemented struct field.
const workerPoolCmdFixture = `# retained fixture comment
schema_version = 1
default_mode = "plan"
max_fanout = 5

[roles]
worker = "codex/default@medium;account=fixture-profile"

[future.account]
profile = "fixture-profile"
keep = 7
`

func workerPoolCmdSeed(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_MAX_FANOUT", "")
	path := support.SettingsPath()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func workerPoolCmdRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type workerPoolCmdEntry struct {
	Mode fs.FileMode
	Time time.Time
	Hash [32]byte
}

func workerPoolCmdTree(t *testing.T) map[string]workerPoolCmdEntry {
	t.Helper()
	entries := map[string]workerPoolCmdEntry{}
	if err := filepath.Walk(support.Dir(), func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(support.Dir(), path)
		if err != nil {
			return err
		}
		// settings.toml.lck is withPrefsLock's permanent lock sentinel
		// (opened/created on every SavePreferences call, even a refused one,
		// before the refusal is even decided -- same "never removed" doctrine
		// as agents.lock.lck elsewhere in the project, and the identical
		// exclusion internal/support's own worker_pool_preferences_test.go
		// already applies). Its appearance is lock plumbing, not a settings
		// change, so it must not fail an "unchanged tree" assertion.
		if strings.HasSuffix(rel, ".lck") {
			return nil
		}
		e := workerPoolCmdEntry{Mode: info.Mode(), Time: info.ModTime()}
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

func workerPoolCmdWithoutCapacity(b []byte) []byte {
	return regexp.MustCompile(`(?m)^max_fanout[ \t]*=.*\n?`).ReplaceAll(b, nil)
}

func TestWorkerPoolPreferencesCobraValidBoundariesAndJSON(t *testing.T) {
	for _, n := range []int{1, 16} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			path := workerPoolCmdSeed(t, workerPoolCmdFixture)
			before := workerPoolCmdRead(t, path)
			code, out := execVerb(t, "prefs", "max_fanout", fmt.Sprint(n))
			if code != 0 {
				t.Fatalf("valid max_fanout %d refused: exit=%d output=%s", n, code, out)
			}
			after := workerPoolCmdRead(t, path)
			if !strings.Contains(string(after), fmt.Sprintf("max_fanout = %d\n", n)) || !bytes.Equal(workerPoolCmdWithoutCapacity(before), workerPoolCmdWithoutCapacity(after)) {
				t.Fatalf("set failed surgical persistence:\nbefore=%s\nafter=%s", before, after)
			}
			if code, out := execVerb(t, "prefs", "max_fanout"); code != 0 || out != fmt.Sprintf("%d\n", n) {
				t.Errorf("get mismatch: exit=%d output=%s", code, out)
			}
			code, out = execVerb(t, "prefs", "--json")
			var wire struct {
				Path     string                     `json:"path"`
				Settings map[string]json.RawMessage `json:"settings"`
			}
			if err := json.Unmarshal([]byte(out), &wire); code != 0 || err != nil {
				t.Fatalf("JSON wire refused: exit=%d err=%v", code, err)
			}
			var value int
			if err := json.Unmarshal(wire.Settings["max_fanout"], &value); err != nil || value != n || wire.Path != path {
				t.Errorf("JSON capacity/path mismatch: value=%d err=%v path=%q", value, err, wire.Path)
			}
		})
	}
}

func TestWorkerPoolPreferencesCobraInvalidRefusesWithoutWrite(t *testing.T) {
	for _, value := range []string{"-1", "0", "17", "1.5", "garbage", "999999999999999999999999999999999999999"} {
		t.Run(value, func(t *testing.T) {
			workerPoolCmdSeed(t, workerPoolCmdFixture)
			before := workerPoolCmdTree(t)
			code, out := execVerb(t, "prefs", "max_fanout", "--", value)
			if code != 1 || !strings.Contains(out, "max_fanout") || strings.Contains(out, "unknown preference") {
				t.Errorf("invalid value did not reach owned range validation: exit=%d output=%s", code, out)
			}
			if after := workerPoolCmdTree(t); !reflect.DeepEqual(before, after) {
				t.Error("invalid CLI value changed settings bytes/modes/mtimes/inventory")
			}
		})
	}
}

func TestWorkerPoolPreferencesCobraClearAndFutureSchema(t *testing.T) {
	t.Run("clear", func(t *testing.T) {
		path := workerPoolCmdSeed(t, workerPoolCmdFixture)
		before := workerPoolCmdRead(t, path)
		if code, out := execVerb(t, "prefs", "max_fanout", "--clear"); code != 0 {
			t.Errorf("clear refused: exit=%d output=%s", code, out)
		}
		after := workerPoolCmdRead(t, path)
		if !bytes.Equal(workerPoolCmdWithoutCapacity(before), after) {
			t.Errorf("clear did not remove only its key:\nbefore=%s\nafter=%s", before, after)
		}
		// This explicitly supplies a fresh invocation's blank environment. ApplyEnv
		// must not erase an already-present explicit override during a live process.
		t.Setenv("COMMANDEM_MAX_FANOUT", "")
		p, err := support.LoadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		p.ApplyEnv()
		if got := maxFanoutCeiling(); got != 6 {
			t.Errorf("clear did not restore fresh-invocation ceiling 6: %d", got)
		}
	})
	for _, args := range [][]string{{"prefs", "max_fanout", "16"}, {"prefs", "max_fanout", "--clear"}} {
		t.Run(strings.Join(args[2:], "_"), func(t *testing.T) {
			workerPoolCmdSeed(t, strings.Replace(workerPoolCmdFixture, "schema_version = 1", "schema_version = 99", 1))
			before := workerPoolCmdTree(t)
			code, out := execVerb(t, args...)
			if code != 1 || !strings.Contains(out, support.ErrPrefsFromNewerBinary.Error()) {
				t.Errorf("future schema did not refuse write-back: exit=%d output=%s", code, out)
			}
			if after := workerPoolCmdTree(t); !reflect.DeepEqual(before, after) {
				t.Error("future schema refusal changed settings tree")
			}
		})
	}
}

func TestWorkerPoolPreferencesCobraKeyAndIntegerTemplate(t *testing.T) {
	if !isKnownPref("max_fanout") {
		t.Error("max_fanout is missing from the actual preference surface")
	}
	if got := prefsTemplateExample("max_fanout"); got != "6" {
		t.Errorf("integer preference template must use unquoted valid legacy ceiling 6, got %q", got)
	}
}

func TestWorkerPoolPreferencesCobraHandEditedZeroClear(t *testing.T) {
	path := workerPoolCmdSeed(t, strings.Replace(workerPoolCmdFixture, "max_fanout = 5", "max_fanout = 0", 1))
	before := workerPoolCmdRead(t, path)
	code, out := execVerb(t, "prefs", "--clear", "max_fanout")
	after := workerPoolCmdRead(t, path)
	retained := strings.Contains(string(after), "max_fanout")
	t.Logf("hand-edited zero Cobra clear: exit=%d key_retained=%t stdout=%q", code, retained, out)
	if code != 0 || out != "commandem: cleared max_fanout (built-in default applies).\n" {
		t.Errorf("explicit clear did not reach existing success contract: exit=%d output=%s", code, out)
	}
	if retained {
		t.Error("explicit --clear reported success but retained literal max_fanout = 0")
	}
	if !bytes.Equal(workerPoolCmdWithoutCapacity(before), workerPoolCmdWithoutCapacity(after)) {
		t.Error("zero-spelling clear changed unrelated comments/settings/tables")
	}
	p, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	p.ApplyEnv()
	if got := maxFanoutCeiling(); got != 6 {
		t.Errorf("zero-spelling clear changed inherited ceiling: %d", got)
	}
}

func TestWorkerPoolPreferencesCobraQuotedRootKeyMutationContract(t *testing.T) {
	const refusal = "commandem: refusing to update max_fanout: settings key spelling cannot be safely edited; use prefs --edit to remove the root max_fanout key, then retry.\n"
	for _, tc := range []struct {
		name       string
		key        string
		initial    int
		clear      bool
		absentRoot bool
	}{
		{"bare_clear_zero", "max_fanout", 0, true, false},
		{"bare_clear_sixteen", "max_fanout", 16, true, false},
		{"quoted_clear_zero", `"max_fanout"`, 0, true, false},
		{"quoted_clear_sixteen", `"max_fanout"`, 16, true, false},
		{"escaped_clear_zero", `"max\u005ffanout"`, 0, true, false},
		{"escaped_clear_sixteen", `"max\u005ffanout"`, 16, true, false},
		{"bare_unchanged_set_six", "max_fanout", 6, false, false},
		{"quoted_unchanged_set_six", `"max_fanout"`, 6, false, false},
		{"escaped_unchanged_set_six", `"max\u005ffanout"`, 6, false, false},
		{"missing_root_clear", "max_fanout", 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownLine := fmt.Sprintf("%s = %d\n", tc.key, tc.initial)
			if tc.absentRoot {
				ownLine = ""
			}
			body := strings.Replace(workerPoolCmdFixture, "max_fanout = 5\n", ownLine, 1)
			body = strings.Replace(body, "\n[roles]", "\nopaque_fixture = '''\nmax_fanout = 44\nopaque multiline canary\n'''\n\n[roles]", 1)
			body += "max_fanout = 99\n"
			path := workerPoolCmdSeed(t, body)
			before := workerPoolCmdRead(t, path)
			decode := func(raw []byte) map[string]interface{} {
				var values map[string]interface{}
				if err := toml.Unmarshal(raw, &values); err != nil {
					t.Fatalf("fixture/candidate must decode: %v", err)
				}
				return values
			}
			beforeValue, beforePresent := decode(before)["max_fanout"]
			if tc.absentRoot && beforePresent || !tc.absentRoot && (!beforePresent || beforeValue != int64(tc.initial)) {
				t.Fatalf("selected key spelling/absence not delivered: present=%t value=%v want=%d absent=%t", beforePresent, beforeValue, tc.initial, tc.absentRoot)
			}
			beforeTree := workerPoolCmdTree(t)
			args := []string{"prefs", "max_fanout", "6"}
			if tc.clear {
				args = []string{"prefs", "--clear", "max_fanout"}
			}
			code, out := execVerb(t, args...)
			after := workerPoolCmdRead(t, path)
			value, remaining := decode(after)["max_fanout"]
			t.Logf("selected root mutation: exit=%d root_present=%t root_value=%v stdout=%q", code, remaining, value, out)
			if tc.absentRoot {
				t.Logf("missing-root owned fixture before=%q after=%q", before, after)
			}
			if code == 1 {
				if out != refusal {
					t.Errorf("refusal must be fixed and actionable: %q", out)
				}
				if !reflect.DeepEqual(beforeTree, workerPoolCmdTree(t)) {
					t.Error("unsupported-spelling refusal changed owned tree")
				}
				return
			}
			if code != 0 {
				t.Fatalf("selected mutation neither succeeded nor safely refused: exit=%d output=%s", code, out)
			}
			if tc.clear {
				if remaining {
					t.Errorf("clear reported success but semantic root key remains: value=%v", value)
				}
				expected := before
				if !tc.absentRoot {
					expected = bytes.Replace(before, []byte(ownLine), nil, 1)
				}
				if !bytes.Equal(expected, after) {
					t.Error("clear did not preserve exact unowned bytes including multiline/nested canaries")
				}
			} else {
				if !remaining || value != int64(6) {
					t.Errorf("successful set candidate does not match selected target6: present=%t value=%v", remaining, value)
				}
				if !bytes.Equal(before, after) {
					t.Error("unchanged-target set altered unrelated or selected bytes")
				}
			}
		})
	}
}

func TestWorkerPoolPreferencesResolverAuthorityAndDefaults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		saved   int
		env     string
		ceiling int
	}{
		{"unset", 0, "", 6},
		{"saved_minimum", 1, "", 1},
		{"saved_maximum", 16, "", 16},
		{"blank_env", 16, " \t ", 16},
		{"explicit_four", 16, "4", 4},
		{"explicit_huge", 16, "999", 16},
		{"explicit_zero", 16, "0", 6},
		{"explicit_invalid", 16, "garbage", 6},
		{"hand_edited_negative", -1, "", 6},
		{"hand_edited_above_cap", 17, "", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workerPoolCmdSeed(t, fmt.Sprintf("max_fanout = %d\n", tc.saved))
			t.Setenv("COMMANDEM_MAX_FANOUT", tc.env)
			p, err := support.LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			p.ApplyEnv()
			if got := maxFanoutCeiling(); got != tc.ceiling {
				t.Errorf("saved=%d explicit=%q effective=%d want=%d", tc.saved, tc.env, got, tc.ceiling)
			}
			if tc.env != "" && strings.TrimSpace(tc.env) != "" && os.Getenv("COMMANDEM_MAX_FANOUT") != tc.env {
				t.Error("saved preference replaced explicit environment authority")
			}
			if got := runnerWorkerCount(99); got != tc.ceiling || got > 16 {
				t.Errorf("requested 99 used %d workers, want bounded %d", got, tc.ceiling)
			}
			for _, verb := range []string{"runner", "orchestrate", "conduct"} {
				cmd, _, err := newRootCmd().Find([]string{verb})
				if err != nil {
					t.Fatal(err)
				}
				flag := "fanout"
				if verb == "runner" {
					flag = "workers"
				}
				if n, err := cmd.Flags().GetInt(flag); err != nil || n != 3 || cmd.Flags().Changed(flag) {
					t.Errorf("%s default request changed: %d err=%v", verb, n, err)
				}
			}
		})
	}
}

func TestWorkerPoolPreferencesActualInjectedRunnerPool(t *testing.T) {
	for _, tc := range []struct {
		name    string
		saved   int
		env     string
		ceiling int
	}{
		{"original_default", 0, "", 6},
		{"saved_sixteen", 16, "", 16},
		{"saved_one", 1, "", 1},
		{"explicit_four_wins", 16, "4", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workerPoolCmdSeed(t, fmt.Sprintf("max_fanout = %d\n", tc.saved))
			t.Setenv("COMMANDEM_MAX_FANOUT", tc.env)
			p, err := support.LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			p.ApplyEnv()
			claimed := make([]*agents.AgentRun, 17)
			for i := range claimed {
				claimed[i] = &agents.AgentRun{RunID: fmt.Sprintf("fixture-%d", i)}
			}
			var active, peak atomic.Int32
			var mu sync.Mutex
			seen := map[string]int{}
			started := make(chan struct{}, len(claimed))
			release := make(chan struct{})
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			done := make(chan int, 1)
			go func() {
				done <- runClaimedPool(context.Background(), claimed, 99, t.Logf, func(_ context.Context, run *agents.AgentRun) bool {
					n := active.Add(1)
					for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
					}
					mu.Lock()
					seen[run.RunID]++
					mu.Unlock()
					started <- struct{}{}
					<-release
					active.Add(-1)
					return true
				})
			}()
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			observed := 0
		waitForCapacity:
			for observed < tc.ceiling {
				select {
				case <-started:
					observed++
				case <-timer.C:
					t.Errorf("persisted capacity was not delivered: overlapping=%d want=%d", observed, tc.ceiling)
					break waitForCapacity
				}
			}
			select {
			case <-started:
				t.Errorf("another callback started above ceiling %d", tc.ceiling)
			case <-time.After(25 * time.Millisecond):
			}
			releaseOnce.Do(func() { close(release) })
			select {
			case n := <-done:
				if n != len(claimed) {
					t.Errorf("accounted=%d want=%d", n, len(claimed))
				}
			case <-time.After(2 * time.Second):
				t.Fatal("fixture-only pool did not drain after release")
			}
			if n := peak.Load(); n != int32(tc.ceiling) || n > 16 {
				t.Errorf("actual peak=%d want=%d hard bound=16", n, tc.ceiling)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, run := range claimed {
				if seen[run.RunID] != 1 {
					t.Errorf("fixture %s executed %d times, want once", run.RunID, seen[run.RunID])
				}
			}
		})
	}
}
