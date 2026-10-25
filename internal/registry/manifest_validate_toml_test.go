package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

func TestValidateManifestTOMLPureCategories(t *testing.T) {
	base := filepath.Join(t.TempDir(), "nonexistent-project")
	const canary = "SYNTHETIC_MANIFEST_DRAFT_SECRET_72194"
	for _, tc := range []struct {
		name, draft, base string
		want              error
	}{
		{"omitted_working_dir", "name = \"Synthetic\"\n", base, nil},
		{"dot_working_dir", "name = \"Synthetic\"\nworking_dir = \".\"\n", base, nil},
		{"relative_working_dir", "name = \"Synthetic\"\nworking_dir = \"child/../leaf\"\n", base, nil},
		{"absolute_missing_working_dir", fmt.Sprintf("name = \"Synthetic\"\nworking_dir = %q\n", filepath.Join(base, "other-nonexistent-project")), base, nil},
		{"home_shorthand_not_looked_up", "name = \"Synthetic\"\nworking_dir = \"~/synthetic-project\"\n", base, nil},
		{"unknown_field", "name = \"Synthetic\"\nfuture_key = \"" + canary + "\"\n", base, nil},
		{"valid_roles", "name = \"Synthetic\"\n[roles]\nsuper_floor = \"off\"\n[roles.tasks]\nresearch = \"worker\"\n", base, nil},
		{"syntax", "name = \"" + canary + "\"\n[unfinished\n", base, ErrManifestTOMLSyntax},
		{"type", "name = 123\nfuture_key = \"" + canary + "\"\n", base, ErrManifestTOMLValues},
		{"missing_name", "working_dir = \".\"\n", base, ErrManifestTOMLValues},
		{"both_modes", "name = \"Synthetic\"\ncheck_command = \"" + canary + "\"\nprocess_pattern = \"worker\"\n", base, ErrManifestTOMLValues},
		{"invalid_privacy", "name = \"Synthetic\"\n[privacy]\nclassification = \"" + canary + "\"\n", base, ErrManifestTOMLValues},
		{"invalid_privacy_regex", "name = \"Synthetic\"\n[privacy]\nsensitive_patterns = [\"(" + canary + "\"]\n", base, ErrManifestTOMLValues},
		{"empty_base", "name = \"Synthetic\"\n", "", ErrManifestTOMLValues},
		{"relative_base", "name = \"Synthetic\"\n", "relative", ErrManifestTOMLValues},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateManifestTOML([]byte(tc.draft), tc.base)
			if !errors.Is(err, tc.want) {
				t.Fatalf("category mismatch: got %v want %v", err, tc.want)
			}
			if err != nil {
				if strings.Contains(fmt.Sprintf("%v %+v %#v", err, err, err), canary) {
					t.Fatal("validator error exposed draft canary")
				}
				if errors.Unwrap(err) != nil {
					t.Fatal("validator retained raw cause")
				}
			}
		})
	}
}

// These pairs guard the explicit minimal projection against Validate's present
// semantic consumers: Name, WorkingDir, both mode fields, and Privacy. Extend
// both the projection and these controls if Validate gains another consumer.
func TestValidateManifestTOMLReusesManifestSemantics(t *testing.T) {
	base := filepath.Join(t.TempDir(), "nonexistent-project")
	for _, tc := range []struct {
		name, draft string
		config      ProjectConfig
	}{
		{"name", "name = \" \"\n", ProjectConfig{Name: " ", WorkingDir: base}},
		{"periodic", "name = \"Synthetic\"\ncheck_command = \"check\"\n", ProjectConfig{Name: "Synthetic", WorkingDir: base, CheckCommand: "check"}},
		{"long_running", "name = \"Synthetic\"\nprocess_pattern = \"worker\"\n", ProjectConfig{Name: "Synthetic", WorkingDir: base, ProcessPattern: "worker"}},
		{"mode_conflict", "name = \"Synthetic\"\ncheck_command = \"check\"\nprocess_pattern = \"worker\"\n", ProjectConfig{Name: "Synthetic", WorkingDir: base, CheckCommand: "check", ProcessPattern: "worker"}},
		{"privacy", "name = \"Synthetic\"\n[privacy]\nclassification = \"not-a-classification\"\n", ProjectConfig{Name: "Synthetic", WorkingDir: base, Privacy: privacydata.ProjectPolicy{Classification: "not-a-classification"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantInvalid := Validate(tc.config) != nil
			gotInvalid := ValidateManifestTOML([]byte(tc.draft), base) != nil
			if gotInvalid != wantInvalid {
				t.Fatal("draft validator differs from existing Validate semantics")
			}
		})
	}
}

func TestValidateManifestTOMLDoesNotReadOrCreateProject(t *testing.T) {
	private := t.TempDir()
	base := filepath.Join(private, "missing-project")
	t.Setenv("HOME", filepath.Join(private, "missing-home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(private, "missing-support"))
	t.Setenv("POLARIS_HOME", "")
	if err := ValidateManifestTOML([]byte("name = \"Synthetic\"\nworking_dir = \"~/not-looked-up\"\n"), base); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing-project", "missing-home", "missing-support"} {
		if _, err := os.Lstat(filepath.Join(private, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("pure validator created project/home/support state")
		}
	}
}
