package main

// Baseline compiles against the existing command tree and handler. Its only
// test-only flag declaration admits the new intent to the OLD handler, so a
// RED names ignored stdin / disk substitution rather than unknown-flag parsing.
// No test is parallel: production handlers use process stdin/stdout/stderr.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

type s3ManifestBaselineOutput struct {
	code                  int
	stdout, stderr        string
	stdinOffset           int64
	flagDeclaredByFixture bool
}

func s3ManifestBaselineRun(t *testing.T, home, input string, validate bool, base string) s3ManifestBaselineOutput {
	t.Helper()
	stdin, err := os.CreateTemp(home, "owned-stdin-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	if _, err := io.WriteString(stdin, input); err != nil {
		t.Fatal(err)
	}
	if _, err := stdin.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	root := newRootCmd()
	leaf, _, err := root.Find([]string{"manifest"})
	if err != nil || leaf == nil {
		t.Fatalf("existing manifest command missing: %v", err)
	}
	declared := false
	if validate && leaf.Flags().Lookup("validate-stdin") == nil {
		leaf.Flags().Bool("validate-stdin", false, "TEST FIXTURE ONLY: pass new draft-validation intent to unchanged handler")
		declared = true
	}
	args := []string{"manifest", base, "--json"}
	if validate {
		args = append(args, "--validate-stdin")
	}
	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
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
	os.Stdin, os.Stdout, os.Stderr = stdin, outW, errW
	defer func() { os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr }()
	outDone, errDone := make(chan string, 1), make(chan string, 1)
	go func() { raw, _ := io.ReadAll(outR); outDone <- string(raw) }()
	go func() { raw, _ := io.ReadAll(errR); errDone <- string(raw) }()
	root.SetOut(outW)
	root.SetErr(errW)
	root.SetArgs(args)
	runErr := root.Execute()
	code := 0
	var exit *exitErr
	if errors.As(runErr, &exit) {
		code = exit.code
	} else if runErr != nil {
		code = 2
		fmt.Fprintln(errW, runErr)
	}
	_ = outW.Close()
	_ = errW.Close()
	offset, seekErr := stdin.Seek(0, io.SeekCurrent)
	if seekErr != nil {
		t.Fatal(seekErr)
	}
	return s3ManifestBaselineOutput{code: code, stdout: <-outDone, stderr: <-errDone, stdinOffset: offset, flagDeclaredByFixture: declared}
}

type s3ManifestTreeEntry struct {
	Digest string
	Mode   uint32
	Kind   string
}

func s3ManifestBaselineTree(t *testing.T, root string) map[string]s3ManifestTreeEntry {
	t.Helper()
	result := map[string]s3ManifestTreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("fixture symlink refused")
		}
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			result[rel] = s3ManifestTreeEntry{Kind: "directory", Mode: uint32(info.Mode().Perm())}
			return nil
		}
		if len(entry.Name()) >= len("owned-stdin-") && entry.Name()[:len("owned-stdin-")] == "owned-stdin-" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("fixture nonregular file refused")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(raw)
		result[rel] = s3ManifestTreeEntry{Kind: "file", Digest: hex.EncodeToString(digest[:]), Mode: uint32(info.Mode().Perm())}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func s3ManifestBaselineFixture(t *testing.T, disk string) (home, base, projectName string) {
	t.Helper()
	private := t.TempDir()
	physical, err := filepath.EvalSymlinks(private)
	if err != nil {
		t.Fatal(err)
	}
	home = physical
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
	base = filepath.Join(home, "synthetic-project")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "commandem.toml"), []byte(disk), 0600); err != nil {
		t.Fatal(err)
	}
	// Existing resolveProject resolves this legal synthetic name to base. The
	// future validator treats the same operand as a lexical relative base only;
	// working_dir="." requires no existence lookup for either draft verdict.
	projectName = "S3 Synthetic Manifest"
	if _, err := registry.Register(registry.ProjectConfig{Name: projectName, WorkingDir: base}); err != nil {
		t.Fatal(err)
	}
	return home, base, projectName
}

func TestManifestValidateStdinBaseline(t *testing.T) {
	valid := "name = \"Synthetic Manifest\"\nworking_dir = \".\"\nforge = \"none\"\n"
	const secretCanary = "PRIVATE_INVALID_DRAFT_CANARY"
	invalidSecret := "name = \"Synthetic Manifest\"\nworking_dir = \".\"\nsecret = \"" + secretCanary + "\n"
	invalid := "name = \"Synthetic Manifest\"\nworking_dir = \".\"\ncheck_command = [\n"
	for _, tc := range []struct {
		name, disk, input   string
		validate, wantValid bool
	}{
		{"valid_disk_invalid_stdin_refused", valid, invalid, true, false},
		{"invalid_disk_valid_stdin_accepted", invalid, valid, true, true},
		{"invalid_secret_draft_categorical_no_echo", valid, invalidSecret, true, false},
		{"existing_manifest_json_read_still_works", valid, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, base, projectName := s3ManifestBaselineFixture(t, valid)
			// Admit the real registered old read on this very fixture BEFORE any
			// invalid-disk opposite, so a lookup failure cannot masquerade as RED.
			healthy := s3ManifestBaselineRun(t, home, "", false, projectName)
			var healthyEnvelope struct {
				Manifest registry.ManifestFields `json:"manifest"`
			}
			if healthy.code != 0 || json.Unmarshal([]byte(healthy.stdout), &healthyEnvelope) != nil || healthyEnvelope.Manifest.Name != "Synthetic Manifest" {
				t.Fatal("EXISTING_READ_ADMISSION_FAILED")
			}
			if tc.disk != valid {
				if err := os.WriteFile(filepath.Join(base, "commandem.toml"), []byte(tc.disk), 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, diskErr := registry.LoadManifest(base)
			if (diskErr == nil) != (tc.disk == valid) {
				t.Fatal("fixture disk validity admission failed")
			}
			before := s3ManifestBaselineTree(t, home)
			result := s3ManifestBaselineRun(t, home, tc.input, tc.validate, projectName)
			after := s3ManifestBaselineTree(t, home)
			if strings.Contains(result.stdout+result.stderr, secretCanary) {
				t.Error("DRAFT_SECRET_EXPOSED")
			}
			if !reflect.DeepEqual(before, after) {
				t.Error("READ_ONLY_STATE_CHANGED")
			}
			t.Logf("ADMISSION validation=%t disk_valid=%t test_only_flag=%t exit=%d stdin_consumed=%t", tc.validate, diskErr == nil, result.flagDeclaredByFixture, result.code, result.stdinOffset == int64(len(tc.input)))
			if !tc.validate {
				var env struct {
					Manifest registry.ManifestFields `json:"manifest"`
				}
				if result.code != 0 || json.Unmarshal([]byte(result.stdout), &env) != nil || env.Manifest.Name != "Synthetic Manifest" {
					t.Error("EXISTING_READ_HEALTHY_FAILED")
				}
				return
			}
			if tc.wantValid && result.code != 0 {
				t.Errorf("VALID_DRAFT_REFUSED_BECAUSE_OF_DISK: exit=%d", result.code)
			}
			if !tc.wantValid && result.code == 0 {
				t.Error("INVALID_DRAFT_ACCEPTED_FROM_VALID_DISK")
			}
			if result.stdinOffset != int64(len(tc.input)) {
				t.Error("DRAFT_STDIN_NOT_CONSUMED")
			}
			var env struct {
				SchemaVersion int `json:"schema_version"`
				Validation    struct {
					Valid *bool `json:"valid"`
				} `json:"validation"`
			}
			if err := json.Unmarshal([]byte(result.stdout), &env); err != nil || env.Validation.Valid == nil {
				t.Error("DRAFT_VALIDATION_OBJECT_MISSING")
			} else if env.SchemaVersion != 1 {
				t.Error("DRAFT_VALIDATION_SCHEMA_MISSING")
			} else if *env.Validation.Valid != tc.wantValid {
				t.Error("DRAFT_VERDICT_WRONG")
			}
			var object map[string]json.RawMessage
			if json.Unmarshal([]byte(result.stdout), &object) == nil {
				for key := range object {
					if key != "schema_version" && key != "validation" {
						t.Error("UNEXPECTED_VALIDATION_TOP_LEVEL_FIELD")
					}
				}
				var validation map[string]json.RawMessage
				if json.Unmarshal(object["validation"], &validation) == nil {
					for key := range validation {
						if key != "valid" && key != "code" && key != "field" && key != "line" && key != "column" {
							t.Error("UNEXPECTED_VALIDATION_DETAIL_FIELD")
						}
					}
				}
			}
		})
	}
}

// Pure fixture admission: the before/after proof must notice empty-directory
// creation and mode changes, not only file contents. No production call occurs.
func TestManifestValidateStdinSnapshotAdmission(t *testing.T) {
	root := t.TempDir()
	before := s3ManifestBaselineTree(t, root)
	empty := filepath.Join(root, "owned-empty-directory")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	created := s3ManifestBaselineTree(t, root)
	if reflect.DeepEqual(before, created) {
		t.Fatal("EMPTY_DIRECTORY_CREATION_INVISIBLE")
	}
	entry, exists := created["owned-empty-directory"]
	if !exists || entry.Kind != "directory" || entry.Mode != 0700 {
		t.Fatal("DIRECTORY_ENTRY_OR_MODE_MISSING")
	}
	// This directory was created above and remains in this private fixture.
	// Explicit lstat refuses a link before changing its mode.
	info, err := os.Lstat(empty)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("OWNED_DIRECTORY_ADMISSION_FAILED")
	}
	if err := os.Chmod(empty, 0500); err != nil {
		t.Fatal(err)
	}
	changed := s3ManifestBaselineTree(t, root)
	if reflect.DeepEqual(created, changed) {
		t.Fatal("DIRECTORY_MODE_CHANGE_INVISIBLE")
	}
	if changed["owned-empty-directory"].Mode != 0500 {
		t.Fatal("DIRECTORY_MODE_WRONG")
	}
}
