package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMatrixCaptureInspectionReadOnlyBinary(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "never-created-support")
	extra := []string{"COMMANDEM_HOME=" + state}
	out, stderr, code := c.runEnv(extra, "sessions", "--capture-status", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("inspection: %d stderr=%s stdout=%s", code, stderr, out)
	}
	var result struct {
		SchemaVersion int `json:"schema_version"`
		Capture       struct {
			Store struct {
				State          string `json:"state"`
				InvalidRecords int    `json:"invalid_records"`
			} `json:"store"`
		} `json:"capture"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.SchemaVersion != 1 {
		t.Fatalf("bad envelope %v %s", err, out)
	}
	expected := "absent"
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		expected = "unsupported"
	}
	if result.Capture.Store.State != expected {
		t.Fatalf("store state: %s", out)
	}
	if _, err := os.Lstat(state); !os.IsNotExist(err) {
		t.Fatalf("missing state changed: %v", err)
	}
	if expected == "unsupported" {
		return
	}
	root := filepath.Join(state, "matrix_learning_v1")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "prepared-"+strings.Repeat("f", 64)+".json")
	before := []byte("broken-private-canary")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = c.runEnv(extra, "sessions", "--capture-status", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("corrupt observation failed: %d %s %s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Capture.Store.InvalidRecords != 1 {
		t.Fatalf("corrupt observation hidden: %v %s", err, out)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("record changed %v", err)
	}
	names, err := os.ReadDir(root)
	if err != nil || len(names) != 1 {
		t.Fatalf("inspection created artifacts: %v %d", err, len(names))
	}
	if strings.Contains(out, "private-canary") || strings.Contains(out, path) {
		t.Fatal("private content/path leaked")
	}
}

func TestMatrixCaptureInspectionStartupNoMutation(t *testing.T) {
	t.Run("legacy_preferences", func(t *testing.T) {
		c := newCLI(t)
		state := filepath.Join(c.home, "support")
		if err := os.MkdirAll(state, 0700); err != nil {
			t.Fatal(err)
		}
		legacy := filepath.Join(state, "preferences.json")
		before := []byte(`{"default_mode":"acceptEdits","lang":"en"}`)
		if err := os.WriteFile(legacy, before, 0600); err != nil {
			t.Fatal(err)
		}
		out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + state}, "sessions", "--capture-status", "--json")
		if code != 0 {
			t.Fatalf("status failed: %d %s %s", code, stderr, out)
		}
		if _, err := os.Lstat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
			t.Errorf("STARTUP_PREFERENCES_MUTATION: %v", err)
		}
		after, err := os.ReadFile(legacy)
		if err != nil || string(after) != string(before) {
			t.Errorf("legacy preferences changed: %v", err)
		}
	})
	t.Run("abandoned_incognito", func(t *testing.T) {
		c := newCLI(t)
		state := filepath.Join(c.home, "support")
		session := filepath.Join(state, "incognito", "synthetic-abandoned")
		if err := os.MkdirAll(session, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(session, "tombstone.json")
		before := []byte(`{"schema_version":1,"id":"synthetic-abandoned","provider":"claude","pid":2147483647,"state":"active"}`)
		if err := os.WriteFile(path, before, 0600); err != nil {
			t.Fatal(err)
		}
		out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + state}, "sessions", "--capture-status", "--json")
		if code != 0 {
			t.Fatalf("status failed: %d %s %s", code, stderr, out)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Errorf("STARTUP_INCOGNITO_MUTATION: %v", err)
		}
	})
	t.Run("legacy_support", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("macOS legacy support migration opposite")
		}
		c := newCLI(t)
		base := filepath.Join(c.home, "Library", "Application Support")
		legacy := filepath.Join(base, "polaris")
		if err := os.MkdirAll(legacy, 0700); err != nil {
			t.Fatal(err)
		}
		out, stderr, code := c.run("sessions", "--capture-status", "--json")
		if code != 0 {
			t.Fatalf("status failed: %d %s %s", code, stderr, out)
		}
		if _, err := os.Lstat(legacy); err != nil {
			t.Errorf("STARTUP_LEGACY_MIGRATION: legacy lost: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(base, "commandem")); !os.IsNotExist(err) {
			t.Errorf("STARTUP_LEGACY_MIGRATION: current created: %v", err)
		}
	})
}

func TestMatrixCaptureInspectionNormalStartupStillCleansAndMigrates(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "support")
	session := filepath.Join(state, "incognito", "synthetic-abandoned")
	if err := os.MkdirAll(session, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(session, "tombstone.json"), []byte(`{"schema_version":1,"id":"synthetic-abandoned","provider":"claude","pid":2147483647,"state":"active"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "preferences.json"), []byte(`{"default_mode":"acceptEdits"}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + state}, "prefs", "--json")
	if code != 0 {
		t.Fatalf("normal prefs failed: %d %s %s", code, stderr, out)
	}
	if _, err := os.Lstat(session); !os.IsNotExist(err) {
		t.Fatalf("normal startup stopped abandoned cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); err != nil {
		t.Fatalf("normal startup stopped preference migration: %v", err)
	}
}

func TestMatrixCaptureInspectionLeadingGlobalRefusedBeforeStartup(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "support")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "preferences.json"), []byte(`{"default_mode":"acceptEdits"}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + state}, "--all-workspaces", "sessions", "--capture-status", "--json")
	if code != 2 {
		t.Errorf("GLOBAL_CAPTURE_REFUSAL_MISSING: code%d stdout%s stderr%s", code, out, stderr)
	}
	if _, err := os.Lstat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
		t.Errorf("GLOBAL_CAPTURE_STARTUP_MUTATION: %v", err)
	}
}
