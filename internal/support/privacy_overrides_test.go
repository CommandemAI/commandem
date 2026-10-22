//go:build darwin || linux

package support

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func privacySettingsFixture(t *testing.T) (string, string) {
	t.Helper()
	state := filepath.Join(t.TempDir(), "commandem")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", state)
	return filepath.Join(state, "settings.toml"), filepath.Join(t.TempDir(), "project")
}

func privacyRecord(name, root string) string {
	return fmt.Sprintf("[[privacy.project_overrides]]\nproject_name=%q\ncanonical_root=%q\nallow_sensitive_review=true\nallow_classified_posture=true\n", name, root)
}

func TestProjectPrivacyReaderClosedSchemaAndIdentity(t *testing.T) {
	path, root := privacySettingsFixture(t)
	good := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
	for _, tc := range []struct {
		name, raw, queryName, queryRoot string
		want                            ProjectPrivacyOverride
		failure                         bool
	}{
		{"healthy_exact", good, "Fixture", root, ProjectPrivacyOverride{true, true, PrivacyOverrideExact}, false},
		{"empty", "", "Fixture", root, ProjectPrivacyOverride{}, false},
		{"unknown_unrelated", "future_unrelated='allowed'\n" + good, "Fixture", root, ProjectPrivacyOverride{true, true, PrivacyOverrideExact}, false},
		{"absent_flags", strings.ReplaceAll(strings.ReplaceAll(good, "allow_sensitive_review=true\n", ""), "allow_classified_posture=true\n", ""), "Fixture", root, ProjectPrivacyOverride{Binding: PrivacyOverrideExact}, false},
		{"no_prefix_match", good, "Fixture", root + "-child", ProjectPrivacyOverride{Binding: PrivacyOverrideStale}, false},
		{"rename", good, "Renamed", root, ProjectPrivacyOverride{Binding: PrivacyOverrideStale}, false},
		{"case_is_not_authority", good, "fixture", root, ProjectPrivacyOverride{Binding: PrivacyOverrideStale}, false},
		{"unrelated", good, "Elsewhere", root + "-other", ProjectPrivacyOverride{}, false},
		{"bad_schema", strings.Replace(good, "schema=1", "schema=2", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"missing_schema", strings.Replace(good, "project_override_schema=1\n", "", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"schema_float", strings.Replace(good, "schema=1", "schema=1.0", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"future_settings", "schema_version=2\n" + good, "Fixture", root, ProjectPrivacyOverride{}, true},
		{"unknown_privacy_key", strings.Replace(good, "project_override_schema=1", "project_override_schema=1\nglobal_allow=true", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"unknown_record_key", good + "CANARY_unknown=true\n", "Fixture", root, ProjectPrivacyOverride{}, true},
		{"duplicate_tuple", good + privacyRecord("Fixture", root), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"bad_boolean", strings.Replace(good, "allow_sensitive_review=true", "allow_sensitive_review='CANARY-bool'", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"relative_record_root", strings.Replace(good, fmt.Sprintf("canonical_root=%q", root), "canonical_root='relative'", 1), "Fixture", root, ProjectPrivacyOverride{}, true},
		{"invalid_query", "", "", root, ProjectPrivacyOverride{}, true},
		{"relative_query", good, "Fixture", "relative", ProjectPrivacyOverride{}, true},
		{"tuple_after_good_invalid", good + privacyRecord("Elsewhere", "relative"), "Fixture", root, ProjectPrivacyOverride{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(path)
			got, err := ReadProjectPrivacyOverride(tc.queryName, tc.queryRoot)
			if (err != nil) != tc.failure || got != tc.want {
				t.Errorf("CLOSED_READER_EXPECTATION got=%+v error=%v want=%+v failure=%v", got, err, tc.want, tc.failure)
			}
			if err != nil && (strings.Contains(err.Error(), "CANARY") || strings.Contains(err.Error(), root)) {
				t.Error("reader diagnostic leaked input/path")
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Error("reader wrote settings")
			}
		})
	}
}

func TestProjectPrivacyReaderDoesNotMigrateLegacyJSON(t *testing.T) {
	path, root := privacySettingsFixture(t)
	legacy := filepath.Join(filepath.Dir(path), "preferences.json")
	if err := os.WriteFile(legacy, []byte(`{"default_mode":"plan"}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadProjectPrivacyOverride("Fixture", root)
	if err != nil || got != (ProjectPrivacyOverride{}) {
		t.Fatalf("missing settings not all-off: %+v %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "preferences.json" {
		t.Errorf("INERT_READER_EXPECTATION legacy read migrated/created files: %v", entries)
	}
}

func TestProjectPrivacyReaderSizeAndSymlinkRefuse(t *testing.T) {
	path, root := privacySettingsFixture(t)
	good := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
	t.Run("exact_limit", func(t *testing.T) {
		raw := good + "#" + strings.Repeat("x", (1<<20)-len(good)-1)
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadProjectPrivacyOverride("Fixture", root)
		if err != nil || !got.SensitiveReview {
			t.Fatalf("healthy exact cap refused %+v %v", got, err)
		}
	})
	t.Run("over_limit", func(t *testing.T) {
		raw := good + "#" + strings.Repeat("x", (1<<20)-len(good))
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadProjectPrivacyOverride("Fixture", root)
		if err == nil || got != (ProjectPrivacyOverride{}) {
			t.Errorf("SIZE_REFUSAL_EXPECTATION %+v %v", got, err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "target.toml")
		if err := os.WriteFile(target, []byte(good), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		got, err := ReadProjectPrivacyOverride("Fixture", root)
		if err == nil || got != (ProjectPrivacyOverride{}) {
			t.Errorf("LINK_REFUSAL_EXPECTATION %+v %v", got, err)
		}
	})
}
