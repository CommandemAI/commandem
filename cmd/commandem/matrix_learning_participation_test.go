package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
	"github.com/CommandemAI/commandem/internal/registry"
)

func matrixLearningParticipationFixture(t *testing.T) (string, []registry.ProjectConfig) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("descriptor-safe file adapter supports Darwin/Linux")
	}
	home := t.TempDir()
	state := filepath.Join(home, "state", "commandem")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{}
	for _, name := range []string{"Source", "Destination", "Candidate", "Other"} {
		root := filepath.Join(home, name)
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, registry.ManifestName), []byte("name = '"+name+"'\n[matrix]\nparticipate = true\n"), 0600); err != nil {
			t.Fatal(err)
		}
		configs = append(configs, registry.ProjectConfig{Name: name, WorkingDir: root, Tags: []string{"fixture"}})
	}
	return state, configs
}
func matrixLearningParticipationWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func matrixLearningParticipationErrorCause(t *testing.T, err error, want string) {
	t.Helper()
	var actual *matrixLearningParticipationError
	if !errors.As(err, &actual) || actual.Cause != want {
		t.Fatalf("categorical refusal=%v want %q", err, want)
	}
	if strings.Contains(err.Error(), "CANARY") {
		t.Fatal("refusal leaked a path/project/config canary")
	}
}

func TestMatrixLearningParticipationRequiresLiteralAuthoritativeOptIn(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"absent_table", "name='CANARY'\n"},
		{"absent_field", "[matrix]\n"},
		{"explicit_false", "[matrix]\nparticipate=false\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, configs := matrixLearningParticipationFixture(t)
			matrixLearningParticipationWrite(t, filepath.Join(configs[0].WorkingDir, registry.ManifestName), tc.body)
			hash, included, err := matrixLearningParticipation(configs, []string{"Source", "Destination", "Candidate"})
			matrixLearningParticipationErrorCause(t, err, "recorder_not_explicitly_enabled")
			if hash != "" || included != nil {
				t.Fatal("refused capture returned admission")
			}
		})
	}
}
func TestMatrixLearningParticipationEveryRequiredProjectMustOptIn(t *testing.T) {
	for _, index := range []int{0, 1, 2} {
		t.Run([]string{"source", "destination", "candidate"}[index], func(t *testing.T) {
			_, configs := matrixLearningParticipationFixture(t)
			matrixLearningParticipationWrite(t, filepath.Join(configs[index].WorkingDir, registry.ManifestName), "[matrix]\nparticipate=false\n")
			_, _, err := matrixLearningParticipation(configs, []string{"Source", "Destination", "Candidate"})
			matrixLearningParticipationErrorCause(t, err, "recorder_not_explicitly_enabled")
		})
	}
}
func TestMatrixLearningParticipationCurrentExplicitTrueAndUnrelatedManifestNotRead(t *testing.T) {
	state, configs := matrixLearningParticipationFixture(t)
	path := filepath.Join(configs[3].WorkingDir, registry.ManifestName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(state, "CANARY-nonexistent"), path); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(configs[0].WorkingDir, registry.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	hash, included, err := matrixLearningParticipation(configs, []string{"Source", "Destination", "Candidate"})
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" || !reflect.DeepEqual(included, map[string]bool{"Source": true, "Destination": true, "Candidate": true}) {
		t.Fatalf("scoped recorder admission=%q %+v", hash, included)
	}
	after, err := os.ReadFile(filepath.Join(configs[0].WorkingDir, registry.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("inspection rewrote manifest")
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
		t.Fatal("missing settings was created")
	}
}
func TestMatrixLearningParticipationPreservesResolverPrecedenceAndReservedFloor(t *testing.T) {
	t.Run("explicit_override_over_global_exclude", func(t *testing.T) {
		state, configs := matrixLearningParticipationFixture(t)
		matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\ninclude=['Other']\nexclude=['Source','tag:fixture']\n")
		_, included, err := matrixLearningParticipation(configs, []string{"Source", "Destination"})
		if err != nil || !included["Source"] || !included["Destination"] {
			t.Fatalf("existing explicit override precedence lost: %+v %v", included, err)
		}
	})
	t.Run("reserved_cannot_override", func(t *testing.T) {
		t.Setenv(matrixreserve.EnvVar, "Keystone")
		state, configs := matrixLearningParticipationFixture(t)
		configs[0].Name = "Keystone"
		matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\ninclude=['Keystone']\n")
		_, _, err := matrixLearningParticipation(configs, []string{"Keystone"})
		matrixLearningParticipationErrorCause(t, err, "project_excluded")
	})
}
func TestMatrixLearningParticipationInvalidSelectorsAndMatrixFieldsRefuse(t *testing.T) {
	for _, tc := range []struct{ name, settings, manifest, cause string }{
		{"unknown_project", "[matrix]\nexclude=['CANARY']\n", "", "selector_resolution_refused"},
		{"unknown_tag", "[matrix]\nexclude=['tag:CANARY']\n", "", "selector_resolution_refused"},
		{"unknown_group", "[matrix]\nexclude=['group:CANARY']\n", "", "selector_resolution_refused"},
		{"unknown_global_matrix_key", "[matrix]\nexclude=[]\nCANARY=true\n", "", "invalid_global_matrix"},
		{"malformed_global", "[matrix\nCANARY=\n", "", "invalid_global_matrix"},
		{"wrong_global_type", "[matrix]\nexclude=true\n", "", "invalid_global_matrix"},
		{"wrong_project_type", "", "[matrix]\nparticipate='true'\n", "invalid_project_matrix"},
		{"unknown_project_matrix_key", "", "[matrix]\nparticipate=true\nCANARY=true\n", "invalid_project_matrix"},
		{"malformed_project", "", "[matrix\nCANARY=\n", "invalid_project_matrix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			if tc.settings != "" {
				matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), tc.settings)
			}
			if tc.manifest != "" {
				matrixLearningParticipationWrite(t, filepath.Join(configs[0].WorkingDir, registry.ManifestName), tc.manifest)
			}
			_, _, err := matrixLearningParticipation(configs, []string{"Source"})
			matrixLearningParticipationErrorCause(t, err, tc.cause)
		})
	}
}
func TestMatrixLearningParticipationStaticAndSmartGroupSelectors(t *testing.T) {
	for _, tc := range []struct{ name, groups, cause string }{
		{"static", "name='FixtureGroup'\nmembers=['Source','Destination']\n", ""},
		{"smart", "name='FixtureGroup'\nfilter='dirty'\n", "smart_group_selector"},
		{"unknown_member", "name='FixtureGroup'\nmembers=['CANARY']\n", "invalid_group_membership"},
		{"duplicate_member", "name='FixtureGroup'\nmembers=['Source','Source']\n", "invalid_group_membership"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			dir := filepath.Join(state, "groups")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			matrixLearningParticipationWrite(t, filepath.Join(dir, "fixture.toml"), tc.groups)
			matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\ninclude=['group:FixtureGroup']\n")
			hash, _, err := matrixLearningParticipation(configs, []string{"Source"})
			if tc.cause != "" {
				matrixLearningParticipationErrorCause(t, err, tc.cause)
			} else if err != nil || hash == "" {
				t.Fatalf("static group not resolved: %v", err)
			}
		})
	}
}
func TestMatrixLearningParticipationAmbiguousGroupRefuses(t *testing.T) {
	for _, tc := range []struct{ name, second, cause string }{
		{"duplicate_group_name", "name='fixturegroup'\nmembers=['Destination']\n", "invalid_group_registry"},
		{"multiple_parents", "name='OtherGroup'\nmembers=['Source']\n", "ambiguous_group_membership"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			dir := filepath.Join(state, "groups")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			matrixLearningParticipationWrite(t, filepath.Join(dir, "first.toml"), "name='FixtureGroup'\nmembers=['Source']\n")
			matrixLearningParticipationWrite(t, filepath.Join(dir, "second.toml"), tc.second)
			matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\ninclude=['group:FixtureGroup']\n")
			_, _, err := matrixLearningParticipation(configs, []string{"Source"})
			matrixLearningParticipationErrorCause(t, err, tc.cause)
		})
	}
}
func TestMatrixLearningParticipationSnapshotHashIsStableAndRechecksConfig(t *testing.T) {
	state, configs := matrixLearningParticipationFixture(t)
	hash, _, err := matrixLearningParticipation(configs, []string{"Source", "Destination"})
	if err != nil {
		t.Fatal(err)
	}
	reversed := append([]registry.ProjectConfig{}, configs...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	again, _, err := matrixLearningParticipation(reversed, []string{"Destination", "Source"})
	if err != nil {
		t.Fatal(err)
	}
	if hash != again {
		t.Fatal("snapshot depends on caller inventory ordering")
	}
	matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\nexclude=['Other']\n")
	changed, _, err := matrixLearningParticipation(configs, []string{"Source", "Destination"})
	if err != nil {
		t.Fatal(err)
	}
	if changed == hash {
		t.Fatal("current recheck ignored changed resolved configuration")
	}
	matrixLearningParticipationWrite(t, filepath.Join(configs[1].WorkingDir, registry.ManifestName), "[matrix]\nparticipate=false\n")
	_, _, err = matrixLearningParticipation(configs, []string{"Source", "Destination"})
	matrixLearningParticipationErrorCause(t, err, "recorder_not_explicitly_enabled")
}
func TestMatrixLearningParticipationUnrelatedManifestTextDoesNotEnterConfigHash(t *testing.T) {
	_, configs := matrixLearningParticipationFixture(t)
	hash, _, err := matrixLearningParticipation(configs, []string{"Source"})
	if err != nil {
		t.Fatal(err)
	}
	matrixLearningParticipationWrite(t, filepath.Join(configs[0].WorkingDir, registry.ManifestName), "name='Source'\n[matrix]\nparticipate=true\n[[mission]]\nid='CANARY-unrelated'\ntitle='private content must not enter the copied config'\n")
	after, _, err := matrixLearningParticipation(configs, []string{"Source"})
	if err != nil {
		t.Fatal(err)
	}
	if hash != after {
		t.Fatal("unrelated project content changed copied Matrix-only hash")
	}
}
func TestMatrixLearningParticipationRefusesUnsafeAndOversizedFiles(t *testing.T) {
	for _, kind := range []string{"manifest_symlink", "settings_symlink", "manifest_fifo", "manifest_oversize", "settings_oversize"} {
		t.Run(kind, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			path := filepath.Join(configs[0].WorkingDir, registry.ManifestName)
			limit := matrixLearningMaxManifestBytes
			if strings.HasPrefix(kind, "settings_") {
				path = filepath.Join(state, "settings.toml")
				limit = matrixLearningMaxSettingsBytes
			}
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			switch {
			case strings.HasSuffix(kind, "symlink"):
				target := filepath.Join(state, "CANARY-link-target")
				matrixLearningParticipationWrite(t, target, "[matrix]\nparticipate=true\n")
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case strings.HasSuffix(kind, "fifo"):
				tool, err := exec.LookPath("mkfifo")
				if err != nil {
					t.Skip("no FIFO fixture creation tool")
				}
				if out, err := exec.Command(tool, path).CombinedOutput(); err != nil {
					t.Fatalf("create private FIFO: %v %s", err, out)
				}
			default:
				file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				if err := file.Truncate(int64(limit + 1)); err != nil {
					file.Close()
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			}
			_, _, err := matrixLearningParticipation(configs, []string{"Source"})
			matrixLearningParticipationErrorCause(t, err, "input_unavailable")
		})
	}
}
func TestMatrixLearningParticipationInventoryAndRequiredBoundaries(t *testing.T) {
	for _, kind := range []string{"unknown", "duplicate_required", "case_ambiguous", "empty_required", "relative_root"} {
		t.Run(kind, func(t *testing.T) {
			_, configs := matrixLearningParticipationFixture(t)
			required := []string{"Source"}
			cause := ""
			switch kind {
			case "unknown":
				required = []string{"CANARY"}
				cause = "unknown_required_project"
			case "duplicate_required":
				required = []string{"Source", "Source"}
				cause = "invalid_required_projects"
			case "case_ambiguous":
				configs[1].Name = "source"
				cause = "ambiguous_inventory"
			case "empty_required":
				required = nil
				cause = "inventory_bound"
			case "relative_root":
				configs[0].WorkingDir = "CANARY-relative"
				cause = "invalid_project_root"
			}
			_, _, err := matrixLearningParticipation(configs, required)
			matrixLearningParticipationErrorCause(t, err, cause)
		})
	}
}

func TestMatrixLearningParticipationAuthoritativeRootChangeChangesHash(t *testing.T) {
	_, configs := matrixLearningParticipationFixture(t)
	before, _, err := matrixLearningParticipation(configs, []string{"Source"})
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]registry.ProjectConfig{}, configs...)
	changed[0].WorkingDir = configs[1].WorkingDir
	after, _, err := matrixLearningParticipation(changed, []string{"Source"})
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("authoritative project root changed without changing frozen admission")
	}
}

func TestMatrixLearningParticipationLiteralProjectSelectorPrecedesGroupSyntax(t *testing.T) {
	state, configs := matrixLearningParticipationFixture(t)
	configs[0].Name = "group:FixtureGroup"
	matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), "[matrix]\ninclude=['group:FixtureGroup']\n")
	// A smart group with the same suffix must not reinterpret an exact project
	// selector. This is the existing resolver's literal-name-first contract.
	dir := filepath.Join(state, "groups")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	matrixLearningParticipationWrite(t, filepath.Join(dir, "fixture.toml"), "name='FixtureGroup'\nfilter='dirty'\n")
	_, included, err := matrixLearningParticipation(configs, []string{"group:FixtureGroup"})
	if err != nil || !included["group:FixtureGroup"] {
		t.Fatalf("literal selector was reinterpreted: %+v %v", included, err)
	}
}

func TestMatrixLearningParticipationMissingRequiredManifestRefuses(t *testing.T) {
	_, configs := matrixLearningParticipationFixture(t)
	if err := os.Remove(filepath.Join(configs[0].WorkingDir, registry.ManifestName)); err != nil {
		t.Fatal(err)
	}
	_, _, err := matrixLearningParticipation(configs, []string{"Source"})
	matrixLearningParticipationErrorCause(t, err, "input_unavailable")
}
