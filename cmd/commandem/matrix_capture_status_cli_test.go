package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMatrixCaptureStatusCLIAbsentStoreDoesNotCreateState(t *testing.T) {
	home := t.TempDir()
	support := filepath.Join(home, "absent-support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	code, out := execVerb(t, "sessions", "--capture-status", "--json")
	if code != 0 {
		t.Fatalf("CAPTURE_INSPECTION_MISSING: code=%d output=%s", code, out)
	}
	var result struct {
		SchemaVersion int `json:"schema_version"`
		Capture       struct {
			Store struct {
				State string `json:"state"`
			} `json:"store"`
			Participation struct {
				State string `json:"state"`
			} `json:"participation"`
		} `json:"capture"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	expected := "absent"
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		expected = "unsupported"
	}
	if result.SchemaVersion != 1 || result.Capture.Store.State != expected || result.Capture.Participation.State != "not_evaluated" {
		t.Fatalf("invalid absent observation: %s", out)
	}
	if _, err := os.Lstat(support); !os.IsNotExist(err) {
		t.Fatalf("inspection created or changed missing support state: %v", err)
	}
}

func TestMatrixCaptureStatusCLIKeepsCorruptEvidence(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("record inspection is explicitly unsupported on this platform")
	}
	home := t.TempDir()
	support := filepath.Join(home, "support")
	root := filepath.Join(support, "matrix_learning_v1")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "prepared-"+strings.Repeat("a", 64)+".json")
	before := []byte("{\"private-canary\":")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "sessions", "--capture-status", "--json")
	if code != 0 {
		t.Fatalf("CAPTURE_INSPECTION_MISSING: code=%d output=%s", code, out)
	}
	var result struct {
		Capture struct {
			Store struct {
				InvalidRecords int `json:"invalid_records"`
			} `json:"store"`
		} `json:"capture"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.Capture.Store.InvalidRecords != 1 {
		t.Fatalf("corruption was hidden: %s", out)
	}
	if strings.Contains(out, "private-canary") || strings.Contains(out, path) {
		t.Fatal("inspection leaked content/path")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("inspection changed retained evidence: %v", err)
	}
	names, err := os.ReadDir(root)
	if err != nil || len(names) != 1 {
		t.Fatalf("inspection created lock/quarantine: %v entries=%d", err, len(names))
	}
}

func TestMatrixCaptureStatusExistingResearchHelpRemains(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "sessions", "--help")
	if code != 0 || !strings.Contains(out, "--learning-status") {
		t.Fatalf("existing research help unavailable: %d %s", code, out)
	}
}

func TestMatrixCaptureStatusCLIRejectsMixedActionsBeforeIO(t *testing.T) {
	for _, flag := range []string{"--train-links", "--rollback-learning", "--graph", "--learning-status", "--cached", "--agent=codex", "--label=x", "--export-links=private-canary"} {
		t.Run(flag, func(t *testing.T) {
			home := t.TempDir()
			support := filepath.Join(home, "absent-support")
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", support)
			code, out := execVerb(t, "sessions", "--capture-status", flag, "--json")
			if code != 2 || !strings.Contains(out, "accepts only") {
				t.Fatalf("mixed action admitted: %d %s", code, out)
			}
			if _, err := os.Lstat(support); !os.IsNotExist(err) {
				t.Fatalf("mixed action inspected/wrote support: %v", err)
			}
		})
	}
}
