package support

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidatePreferencesTOMLPureCategories(t *testing.T) {
	const canary = "SYNTHETIC_PREFS_DRAFT_SECRET_20481"
	secretRef := "file:" + filepath.Join(t.TempDir(), "nonexistent-secret")
	for _, tc := range []struct {
		name, draft string
		want        error
	}{
		{"empty_defaults", "", nil},
		{"valid_mode", "default_mode = \"acceptEdits\"\n", nil},
		{"valid_roles", "[roles]\nsuper_floor = \"off\"\n[roles.tasks]\nresearch = \"worker\"\n", nil},
		{"opaque_unknown_field", "future_key = \"" + canary + "\"\n", nil},
		{"future_schema_read_compatibility", "schema_version = 99\nfuture_key = true\n", nil},
		{"syntax", "agent_name = \"" + canary + "\"\n[unfinished\n", ErrPreferencesTOMLSyntax},
		{"type", "power_mode = \"" + canary + "\"\n", ErrPreferencesTOMLValues},
		{"mode", "default_mode = \"" + canary + "\"\n", ErrPreferencesTOMLValues},
		{"duration", "focus_window = \"" + canary + "\"\n", ErrPreferencesTOMLValues},
		{"roles_type", "[roles]\ntasks = \"" + canary + "\"\n", ErrPreferencesTOMLValues},
		{"roles_value", "[roles]\nsuper_floor = \"" + canary + "\"\n", ErrPreferencesTOMLValues},
		{"missing_secret_reference_allowed", fmt.Sprintf("slack_webhook_url = %q\n", secretRef), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePreferencesTOML([]byte(tc.draft))
			if !errors.Is(err, tc.want) {
				t.Fatalf("category mismatch: got %v want %v", err, tc.want)
			}
			if err != nil {
				if strings.Contains(fmt.Sprintf("%v %+v %#v", err, err, err), canary) {
					t.Fatal("validator error exposed draft canary")
				}
				if errors.Unwrap(err) != nil {
					t.Fatal("validator retained a raw decoder/semantic cause")
				}
			}
		})
	}
}

func TestValidatePreferencesTOMLDoesNotCreatePrivateStore(t *testing.T) {
	private := t.TempDir()
	state := filepath.Join(private, "missing-support")
	t.Setenv("HOME", filepath.Join(private, "missing-home"))
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	for _, draft := range []string{"default_mode = \"plan\"\n", "default_mode = [\n", "default_mode = \"invalid\"\n"} {
		_ = ValidatePreferencesTOML([]byte(draft))
	}
	if _, err := os.Lstat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pure validator created/read-selected support state")
	}
	if _, err := os.Lstat(filepath.Join(private, "missing-home")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pure validator created home state")
	}
}
