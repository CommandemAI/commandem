package main

// These tests cover the direct pre-startup dispatcher contract. They do not
// claim production-main subprocess coverage or change any production flags.
// No test runs in parallel: the handler owns process stdin/stdout/stderr.

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type s3DraftStartupResult struct {
	handled        bool
	code           int
	stdout, stderr string
	stdinOffset    int64
}

func s3DraftStartupRun(t *testing.T, home, input string, args []string) s3DraftStartupResult {
	t.Helper()
	stdin, err := os.CreateTemp(home, "owned-stdin-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if _, err := io.WriteString(stdin, input); err != nil {
		t.Fatal(err)
	}
	if _, err := stdin.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer outR.Close()
	defer errR.Close()
	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdin, outW, errW
	defer func() { os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr }()
	outDone, errDone := make(chan string, 1), make(chan string, 1)
	go func() { raw, _ := io.ReadAll(outR); outDone <- string(raw) }()
	go func() { raw, _ := io.ReadAll(errR); errDone <- string(raw) }()
	handled, code := tryDraftValidation(args)
	_ = outW.Close()
	_ = errW.Close()
	offset, err := stdin.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	return s3DraftStartupResult{handled: handled, code: code, stdout: <-outDone, stderr: <-errDone, stdinOffset: offset}
}

func s3DraftStartupHome(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("POLARIS_HOME", "")
	return root
}

func TestDraftValidationStartupSelection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		handled bool
		code    int
	}{
		{"prefs_selected", []string{"prefs", "--validate-stdin", "--json"}, true, 0},
		{"prefs_selector_equals_true", []string{"prefs", "--validate-stdin=true", "--json"}, true, 0},
		{"prefs_json_before_selector", []string{"prefs", "--json", "--validate-stdin"}, true, 0},
		{"prefs_selected_human", []string{"prefs", "--validate-stdin"}, true, 0},
		{"prefs_json_equals_false", []string{"prefs", "--validate-stdin", "--json=false"}, true, 0},
		{"prefs_last_selector_true", []string{"prefs", "--validate-stdin=false", "--validate-stdin=true", "--json"}, true, 0},
		{"prefs_last_selector_false", []string{"prefs", "--validate-stdin=true", "--validate-stdin=false", "--json"}, false, 0},
		{"prefs_repeated_true", []string{"prefs", "--validate-stdin", "--validate-stdin", "--json"}, true, 0},
		{"prefs_last_json_true", []string{"prefs", "--validate-stdin", "--json=false", "--json=true"}, true, 0},
		{"manifest_selected", []string{"manifest", "--validate-stdin", "--json"}, true, 0},
		{"manifest_relative_base", []string{"manifest", "lexical-missing-base", "--validate-stdin", "--json"}, true, 0},
		{"manifest_separator_base", []string{"manifest", "--validate-stdin", "--json", "--", "--json"}, true, 0},
		{"manifest_bool_false_operand_is_base", []string{"manifest", "--validate-stdin", "false", "--json"}, true, 0},
		{"prefs_bool_false_operand_invalid", []string{"prefs", "--validate-stdin", "false", "--json"}, true, 2},
		{"prefs_extra_operand", []string{"prefs", "agent", "--validate-stdin", "--json"}, true, 2},
		{"manifest_two_bases", []string{"manifest", "--validate-stdin", "one", "two", "--json"}, true, 2},
		{"prefs_mixed_set_bool", []string{"prefs", "--validate-stdin", "--set", "agent", "claude"}, true, 2},
		{"prefs_mixed_set_false", []string{"prefs", "--validate-stdin", "--set=false"}, true, 2},
		{"prefs_mixed_clear", []string{"prefs", "--validate-stdin", "--clear"}, true, 2},
		{"prefs_mixed_edit", []string{"prefs", "--validate-stdin", "--edit"}, true, 2},
		{"prefs_mixed_primary", []string{"prefs", "--validate-stdin", "--primary"}, true, 2},
		{"manifest_mixed_write", []string{"manifest", "--validate-stdin", "--write"}, true, 2},
		{"manifest_mixed_primary_false", []string{"manifest", "--validate-stdin", "--primary=false"}, true, 2},
		{"prefs_unknown", []string{"prefs", "--validate-stdin", "--unknown"}, true, 2},
		{"manifest_unknown", []string{"manifest", "--validate-stdin", "--unknown"}, true, 2},
		{"prefs_invalid_bool", []string{"prefs", "--validate-stdin=invalid", "--json"}, true, 2},
		{"manifest_invalid_bool_then_false", []string{"manifest", "--validate-stdin=invalid", "--validate-stdin=false"}, true, 2},
		{"prefs_invalid_json_bool", []string{"prefs", "--validate-stdin", "--json=invalid"}, true, 2},
		{"prefs_disabled", []string{"prefs", "--validate-stdin=false", "--json"}, false, 0},
		{"manifest_disabled", []string{"manifest", "--validate-stdin=false", "--json"}, false, 0},
		{"prefs_after_separator_not_selector", []string{"prefs", "--", "--validate-stdin", "--json"}, false, 0},
		{"manifest_after_separator_not_selector", []string{"manifest", "--", "--validate-stdin", "--json"}, false, 0},
		{"invalid_bool_after_separator_not_selector", []string{"prefs", "--", "--validate-stdin=invalid"}, false, 0},
		{"unrelated_verb", []string{"status", "--validate-stdin", "--json"}, false, 0},
		{"unrelated_bad_bool", []string{"version", "--validate-stdin=invalid"}, false, 0},
		{"ordinary_prefs", []string{"prefs", "--json"}, false, 0},
		{"ordinary_manifest", []string{"manifest", "Synthetic", "--json"}, false, 0},
		{"root_flags_not_new_mode", []string{"--json", "prefs", "--validate-stdin"}, false, 0},
		{"empty", nil, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := s3DraftStartupHome(t)
			input := "agent_name = \"Synthetic\"\n"
			if len(tc.args) > 0 && tc.args[0] == "manifest" {
				input = "name = \"Synthetic\"\nworking_dir = \".\"\n"
			}
			before := s3ManifestBaselineTree(t, home)
			result := s3DraftStartupRun(t, home, input, tc.args)
			if !reflect.DeepEqual(before, s3ManifestBaselineTree(t, home)) {
				t.Error("EARLY_DISPATCH_WROTE_STATE")
			}
			if result.handled != tc.handled || result.code != tc.code {
				t.Errorf("selection=%t/%d want %t/%d", result.handled, result.code, tc.handled, tc.code)
			}
			if !tc.handled {
				if result.stdinOffset != 0 || result.stdout != "" || result.stderr != "" {
					t.Error("UNSELECTED_INVOCATION_TOUCHED_IO")
				}
			} else if tc.code == 2 {
				if result.stdinOffset != 0 {
					t.Error("USAGE_REFUSAL_CONSUMED_DRAFT")
				}
			} else if result.stdinOffset != int64(len(input)) {
				t.Error("SELECTED_DRAFT_NOT_CONSUMED")
			}
		})
	}
}

func TestDraftValidationStartupPreservesLegacyAndRefusesSecretDraftCategorically(t *testing.T) {
	for _, verb := range []string{"prefs", "manifest"} {
		t.Run(verb, func(t *testing.T) {
			home := s3DraftStartupHome(t)
			support := filepath.Join(home, "support")
			if err := os.Mkdir(support, 0700); err != nil {
				t.Fatal(err)
			}
			// Any accidental LoadPreferences would migrate this existing legacy file.
			if err := os.WriteFile(filepath.Join(support, "preferences.json"), []byte(`{"agent_name":"Legacy Synthetic"}`), 0600); err != nil {
				t.Fatal(err)
			}
			const canary = "PRIVATE_DRAFT_STARTUP_CANARY"
			input := "agent_name = \"" + canary + "\n"
			if verb == "manifest" {
				input = "name = \"" + canary + "\n"
			}
			before := s3ManifestBaselineTree(t, home)
			result := s3DraftStartupRun(t, home, input, []string{verb, "--validate-stdin", "--json"})
			if !reflect.DeepEqual(before, s3ManifestBaselineTree(t, home)) {
				t.Error("DRAFT_VALIDATION_MIGRATED_OR_CHANGED_STATE")
			}
			if !result.handled || result.code != 1 {
				t.Errorf("invalid secret draft verdict %t/%d", result.handled, result.code)
			}
			if strings.Contains(result.stdout+result.stderr, canary) {
				t.Error("RAW_DRAFT_SECRET_EXPOSED")
			}
			var envelope struct {
				SchemaVersion int `json:"schema_version"`
				Validation    struct {
					Valid *bool `json:"valid"`
				} `json:"validation"`
			}
			if json.Unmarshal([]byte(result.stdout), &envelope) != nil || envelope.SchemaVersion != 1 || envelope.Validation.Valid == nil || *envelope.Validation.Valid {
				t.Error("CATEGORICAL_VALIDATION_OBJECT_MISSING")
			}
		})
	}
}

// Flag parsing can stop at the malformed selector before seeing a later --json.
// The early rejection must still honor the independently scanned output mode.
func TestDraftValidationMalformedSelectorHonorsLaterJSON(t *testing.T) {
	for _, args := range [][]string{
		{"prefs", "--validate-stdin=invalid", "--json"},
		{"manifest", "--validate-stdin=invalid", "lexical-base", "--json"},
		{"prefs", "--validate-stdin=invalid", "--json=false", "--json=true"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			home := s3DraftStartupHome(t)
			before := s3ManifestBaselineTree(t, home)
			result := s3DraftStartupRun(t, home, "private-unconsumed-draft", args)
			if !result.handled || result.code != 2 || result.stdinOffset != 0 {
				t.Errorf("malformed selector admission=%t/%d stdin=%d", result.handled, result.code, result.stdinOffset)
			}
			if !reflect.DeepEqual(before, s3ManifestBaselineTree(t, home)) {
				t.Error("MALFORMED_SELECTOR_CHANGED_STATE")
			}
			var envelope struct {
				SchemaVersion int `json:"schema_version"`
				Validation    struct {
					Valid *bool `json:"valid"`
				} `json:"validation"`
			}
			if json.Unmarshal([]byte(result.stdout), &envelope) != nil || envelope.SchemaVersion != 1 || envelope.Validation.Valid == nil || *envelope.Validation.Valid {
				t.Error("LATER_JSON_REFUSAL_ENVELOPE_MISSING")
			}
		})
	}
}
