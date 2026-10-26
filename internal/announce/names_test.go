package announce

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func namedFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("named nofollow storage supports macOS and Linux")
	}
	parent := os.TempDir()
	if runtime.GOOS == "darwin" {
		parent = "/private/var/tmp"
	}
	dir, err := os.MkdirTemp(parent, "cm-named-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("POLARIS_HOME", "")
	return dir
}

func namedNow() time.Time { return time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC) }

func bindFixture(t *testing.T, name string) NameBinding {
	t.Helper()
	b, err := SetName(NameBinding{Name: name, Project: "Fixture", PreferenceKey: "Fixture\x01tab:work", CreatedAt: namedNow()})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func putNamedJSON(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNamedBindingCreateIdempotentConflictAndRestart(t *testing.T) {
	dir := namedFixture(t)
	b := bindFixture(t, "planner")
	path := filepath.Join(dir, "announce_names.json")
	before, _ := os.ReadFile(path)
	b.CreatedAt = b.CreatedAt.Add(time.Hour)
	again, err := SetName(b)
	if err != nil || !again.CreatedAt.Equal(namedNow()) {
		t.Fatalf("idempotent result %+v/%v", again, err)
	}
	b.PreferenceKey = "Fixture\x01tab:different"
	if _, err = SetName(b); err == nil {
		t.Fatal("reassignment admitted")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("idempotent/conflicting binding rewrote registry")
	}
	// The lookup has no session-address input or process-local binding cache.
	got, err := LookupName("planner")
	if err != nil || got.PreferenceKey != "Fixture\x01tab:work" {
		t.Fatalf("persistent lookup %+v/%v", got, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("name registry mode %v", info.Mode())
	}
}

func TestNamedBindingGrammarAndFullTabIdentity(t *testing.T) {
	namedFixture(t)
	for _, name := range []string{"", "@planner", "Planner", "a_b", "a/b", "1a", strings.Repeat("a", 49), "planner\n"} {
		if _, err := SetName(NameBinding{Name: name, Project: "Fixture", PreferenceKey: "Fixture"}); err == nil {
			t.Errorf("invalid name %q accepted", name)
		}
	}
	for _, key := range []string{"Other\x01tab:work", "Fixture-copy", "Fixture\x00bad", "Fixture\nline", strings.Repeat("x", MaxPreferenceKeyBytes+1), "Fixture\x01" + string([]byte{0xff})} {
		if _, err := SetName(NameBinding{Name: "planner", Project: "Fixture", PreferenceKey: key}); err == nil {
			t.Errorf("invalid key %q admitted", key)
		}
	}
	for i, key := range []string{"Fixture", "Fixture\x01secondary", "Fixture\x01tab:one\x01agent:codex"} {
		if _, err := SetName(NameBinding{Name: fmt.Sprintf("lane-%d", i), Project: "Fixture", PreferenceKey: key}); err != nil {
			t.Errorf("full key refused: %v", err)
		}
	}
}

func TestNamedBindingMissingReadDoesNotCreateState(t *testing.T) {
	dir := namedFixture(t)
	got, err := ListNames()
	if err != nil || len(got) != 0 {
		t.Fatalf("missing names %+v/%v", got, err)
	}
	if _, err = LookupName("absent"); err == nil {
		t.Fatal("missing name resolved")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("read-only names lookup wrote state")
	}
}

func TestNamedBindingCapacityAndConcurrentSet(t *testing.T) {
	dir := namedFixture(t)
	var wg sync.WaitGroup
	results := make(chan NameBinding, 12)
	failures := make(chan error, 12)
	for range 12 {
		wg.Go(func() {
			b, err := SetName(NameBinding{Name: "same", Project: "Fixture", PreferenceKey: "Fixture"})
			if err == nil {
				results <- b
			}
			failures <- err
		})
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil && !errors.Is(err, errNamedLockBusy) {
			t.Fatal(err)
		}
	}
	var first time.Time
	for b := range results {
		if first.IsZero() {
			first = b.CreatedAt
		}
		if !first.Equal(b.CreatedAt) {
			t.Fatal("concurrent idempotent result diverged")
		}
	}
	if first.IsZero() {
		t.Fatal("no contender acquired the free named lock")
	}
	bindings := make([]NameBinding, MaxNames)
	for i := range bindings {
		bindings[i] = NameBinding{Name: fmt.Sprintf("lane-%03d", i), Project: "Fixture", PreferenceKey: "Fixture", CreatedAt: namedNow()}
	}
	path := filepath.Join(dir, "announce_names.json")
	before := putNamedJSON(t, path, nameRegistry{NamedSchemaVersion, bindings})
	if _, err := SetName(NameBinding{Name: "overflow", Project: "Fixture", PreferenceKey: "Fixture"}); err == nil {
		t.Fatal("name capacity ignored")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("full registry changed on refusal")
	}
}

func TestNamedBindingInvalidRegistryRefusesWithoutQuarantine(t *testing.T) {
	dir := namedFixture(t)
	path := filepath.Join(dir, "announce_names.json")
	for _, data := range [][]byte{[]byte(`{"schema_version":2,"bindings":[]}`), []byte(`{"schema_version":1,"bindings":null}`), []byte(`{broken`), bytes.Repeat([]byte("x"), maxNamesBytes+1)} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ListNames(); err == nil {
			t.Fatal("invalid registry admitted")
		}
		if _, err := SetName(NameBinding{Name: "fresh", Project: "Fixture", PreferenceKey: "Fixture"}); err == nil {
			t.Fatal("invalid registry overwritten")
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(data, after) {
			t.Fatal("invalid bytes changed")
		}
	}
	if filepath.Join(dir, "announce_names.json") != support.InspectionPath("announce_names.json") {
		t.Fatal("fixture storage escape")
	}
}

func TestNamedBindingRejectsSymlinkAndSpecialFile(t *testing.T) {
	dir := namedFixture(t)
	path := filepath.Join(dir, "announce_names.json")
	target := filepath.Join(dir, "untouched")
	before := putNamedJSON(t, target, nameRegistry{NamedSchemaVersion, []NameBinding{}})
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNames(); err == nil {
		t.Fatal("registry symlink followed")
	}
	if _, err := SetName(NameBinding{Name: "planner", Project: "Fixture", PreferenceKey: "Fixture"}); err == nil {
		t.Fatal("registry symlink replaced")
	}
	after, _ := os.ReadFile(target)
	if !bytes.Equal(before, after) {
		t.Fatal("symlink target changed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNames(); err == nil {
		t.Fatal("registry directory admitted")
	}
}
