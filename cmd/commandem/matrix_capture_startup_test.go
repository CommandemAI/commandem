package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
)

func TestMatrixCaptureStatusStartupClassifier(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"selected", []string{"sessions", "--capture-status", "--json"}, true},
		{"project_first", []string{"sessions", "P", "--capture-status=true"}, true},
		{"json_first", []string{"sessions", "--json", "--capture-status", "P"}, true},
		{"other_verb", []string{"tell", "P", "--capture-status"}, false},
		{"operand", []string{"sessions", "--session", "--capture-status"}, false},
		{"valued_operand", []string{"sessions", "--label=--capture-status"}, false},
		{"before_operand", []string{"sessions", "--before", "--capture-status"}, false},
		{"valued_before_operand", []string{"sessions", "--before=--capture-status"}, false},
		{"selected_before_operand", []string{"sessions", "--capture-status", "--before", "--capture-status=false"}, true},
		{"capture_after_before_operand", []string{"sessions", "--before", "opaque-cursor", "--capture-status"}, true},
		{"short_operand", []string{"sessions", "-n", "--capture-status"}, false},
		{"terminator", []string{"sessions", "--", "--capture-status"}, false},
		{"false", []string{"sessions", "--capture-status=false"}, false},
		{"last_false", []string{"sessions", "--capture-status", "--capture-status=false"}, false},
		{"last_true", []string{"sessions", "--capture-status=false", "--capture-status"}, true},
		{"malformed", []string{"sessions", "--capture-status=maybe"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matrixCaptureStatusRequested(tc.args); got != tc.want {
				t.Fatalf("classifier=%v want%v", got, tc.want)
			}
		})
	}
}

func TestMatrixCaptureStatusStartupOperandInventory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"sessions"})
	if err != nil {
		t.Fatal(err)
	}
	observed := map[string]bool{}
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.NoOptDefVal == "" {
			observed[f.Name] = true
		}
	})
	if len(observed) != len(matrixCaptureSessionOperands) {
		t.Fatalf("session operand inventory changed: %v", observed)
	}
	for name := range observed {
		if !matrixCaptureSessionOperands[name] {
			t.Fatalf("unreviewed valued flag %s", name)
		}
	}
}

func TestMatrixCaptureStatusExecuteBypassesStartupButNormalCommandStillLoadsDotenvAndPreferences(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_NO_DOTENV", "")
	t.Setenv("COMMANDEM_LANG", "en")
	const canary = "COMMANDEM_CAPTURE_INSPECTION_STARTUP_CANARY"
	t.Setenv(canary, "")
	if err := os.Unsetenv(canary); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, ".env"), []byte(canary+"=synthetic-loaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "preferences.json"), []byte(`{"default_mode":"acceptEdits"}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, out := explainExecute(t, "sessions", "--capture-status", "--json")
	if code != 0 {
		t.Fatalf("inspection failed: %d %s", code, out)
	}
	if _, ok := os.LookupEnv(canary); ok {
		t.Fatal("inspection loaded dotenv")
	}
	if _, err := os.Lstat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
		t.Fatalf("inspection migrated prefs: %v", err)
	}
	code, out = explainExecute(t, "prefs", "--json")
	if code != 0 {
		t.Fatalf("normal prefs failed: %d %s", code, out)
	}
	if os.Getenv(canary) != "synthetic-loaded" {
		t.Fatal("normal startup stopped loading dotenv")
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); err != nil {
		t.Fatalf("normal startup stopped preference migration: %v", err)
	}
}

func TestMatrixCaptureStatusInvalidSelectedStartupRefusesBeforeInspection(t *testing.T) {
	for _, args := range [][]string{{"--all-workspaces", "sessions", "--capture-status", "--json"}, {"sessions", "--capture-status", "--train-links"}, {"sessions", "--capture-status", "P", "Q"}, {"sessions", "--capture-status", "--unknown-private-canary"}} {
		home := t.TempDir()
		state := filepath.Join(home, "absent")
		t.Setenv("HOME", home)
		t.Setenv("COMMANDEM_HOME", state)
		code, _ := explainExecute(t, args...)
		if code != 2 {
			t.Fatalf("invalid selected request exit%d", code)
		}
		if _, err := os.Lstat(state); !os.IsNotExist(err) {
			t.Fatalf("invalid selected request changed state: %v", err)
		}
	}
}
