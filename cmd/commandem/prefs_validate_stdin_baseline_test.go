package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// This file compiles against the unchanged command surface. Only direct-handler
// controls synthesize the missing flag, so the existing handler can expose its
// disk-vs-stdin behavior. Published-root controls never inject a flag.
const s3PrefsGoodDisk = "schema_version = 1\ndefault_mode = \"plan\"\n"
const s3PrefsGoodDraft = "schema_version = 1\ndefault_mode = \"acceptEdits\"\n"

func s3PrefsPrivate(t *testing.T) (home, state string) {
	t.Helper()
	root := t.TempDir()
	home, state = filepath.Join(root, "home"), filepath.Join(root, "support")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	if got := support.SettingsPath(); got != filepath.Join(state, "settings.toml") {
		t.Fatalf("PRIVATE_SETTINGS_ADMISSION: unexpected settings path")
	}
	return home, state
}

func s3PrefsSeed(t *testing.T, state, name, value string) {
	t.Helper()
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, name), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

// Tree snapshots include directories, file bytes and mode bits. Symlinks are
// refused rather than traversed; every inspected root was created by this test.
func s3PrefsSnapshot(t *testing.T, home, state string) map[string]string {
	t.Helper()
	result := map[string]string{}
	for label, root := range map[string]string{"home": home, "support": state} {
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			result[label] = "absent"
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("PRIVATE_SNAPSHOT_SYMLINK_REFUSED")
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			value := fmt.Sprintf("%o:%s", uint32(info.Mode()), "directory")
			if !entry.IsDir() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				sum := sha256.Sum256(data)
				value = fmt.Sprintf("%o:%s", uint32(info.Mode()), hex.EncodeToString(sum[:]))
			}
			result[label+"/"+rel] = value
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func s3PrefsIO(t *testing.T, draft string, run func() int) (int, string, string) {
	t.Helper()
	private := t.TempDir() // Outside the measured home and support roots.
	input := filepath.Join(private, "input")
	if err := os.WriteFile(input, []byte(draft), 0600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.OpenFile(filepath.Join(private, "stdout"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	errout, err := os.OpenFile(filepath.Join(private, "stderr"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	originalIn, originalOut, originalErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = in, out, errout
	defer func() {
		os.Stdin, os.Stdout, os.Stderr = originalIn, originalOut, originalErr
		_ = in.Close()
		_ = out.Close()
		_ = errout.Close()
	}()
	code := run()
	stdout, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.ReadFile(errout.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(stdout), string(stderr)
}

func s3PrefsCommand(t *testing.T, validate bool) *cobra.Command {
	t.Helper()
	command, _, err := newRootCmd().Find([]string{"prefs"})
	if err != nil || command.Name() != "prefs" {
		t.Fatal("PRIVATE_REAL_PREFS_COMMAND_ADMISSION")
	}
	if validate {
		if command.Flags().Lookup("validate-stdin") == nil {
			command.Flags().Bool("validate-stdin", false, "test-local desired mode on unchanged handler")
		}
		if err := command.Flags().Set("validate-stdin", "true"); err != nil {
			t.Fatal(err)
		}
	}
	if err := command.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	return command
}

const s3PrefsCanary = "SYNTHETIC_S3_PREFS_SECRET_CANARY_91742"

func s3PrefsValidationEnvelope(t *testing.T, output string, want bool) {
	t.Helper()
	var envelope struct {
		SchemaVersion int `json:"schema_version"`
		Validation    *struct {
			Valid *bool  `json:"valid"`
			Code  string `json:"code"`
		} `json:"validation"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("VALIDATION_JSON_REQUIRED: %v", err)
	}
	if envelope.SchemaVersion != 1 {
		t.Fatal("VALIDATION_SCHEMA_VERSION_REQUIRED: expected schema_version1")
	}
	if envelope.Validation == nil || envelope.Validation.Valid == nil {
		t.Fatal("VALIDATION_OBJECT_REQUIRED: expected validation.valid boolean")
	}
	if !want && envelope.Validation.Code == "" {
		t.Fatal("VALIDATION_CATEGORICAL_CODE_REQUIRED")
	}
	if *envelope.Validation.Valid != want {
		t.Fatalf("DRAFT_VALIDITY_MISMATCH: got %v want %v", *envelope.Validation.Valid, want)
	}
}

func TestS3PrefsValidateStdinUsesExactDraft(t *testing.T) {
	for _, tc := range []struct {
		name, disk, draft string
		wantCode          int
		wantValid         bool
	}{
		{"valid_disk_invalid_syntax_draft", s3PrefsGoodDisk, "agent_name = \"" + s3PrefsCanary + "\"\n[unterminated\n", 1, false},
		{"valid_disk_invalid_semantic_draft", s3PrefsGoodDisk, "default_mode = \"" + s3PrefsCanary + "\"\n", 1, false},
		{"valid_disk_invalid_type_draft", s3PrefsGoodDisk, "power_mode = \"" + s3PrefsCanary + "\"\n", 1, false},
		{"invalid_disk_valid_draft", "[broken\n", s3PrefsGoodDraft, 0, true},
		{"valid_disk_valid_draft", s3PrefsGoodDisk, s3PrefsGoodDraft, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, state := s3PrefsPrivate(t)
			s3PrefsSeed(t, state, "settings.toml", tc.disk)
			before := s3PrefsSnapshot(t, home, state)
			code, output, stderr := s3PrefsIO(t, tc.draft, func() int {
				return cmdPrefs(s3PrefsCommand(t, true), nil)
			})
			if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
				t.Fatal("VALIDATION_WROTE_STATE: readonly validation changed bytes, modes or tree")
			}
			if strings.Contains(output, s3PrefsCanary) || strings.Contains(stderr, s3PrefsCanary) {
				t.Fatal("VALIDATION_LEAKED_DRAFT_CANARY")
			}
			if code != tc.wantCode {
				t.Fatalf("DRAFT_NOT_DISK_AUTHORITY: exit %d want %d", code, tc.wantCode)
			}
			s3PrefsValidationEnvelope(t, output, tc.wantValid)
		})
	}
}

func TestS3PrefsValidateStdinDoesNotReadSettingsDirectory(t *testing.T) {
	home, state := s3PrefsPrivate(t)
	if err := os.MkdirAll(filepath.Join(state, "settings.toml"), 0700); err != nil {
		t.Fatal(err)
	}
	before := s3PrefsSnapshot(t, home, state)
	code, output, _ := s3PrefsIO(t, s3PrefsGoodDraft, func() int {
		return cmdPrefs(s3PrefsCommand(t, true), nil)
	})
	if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
		t.Fatal("VALIDATION_WROTE_STATE")
	}
	if code != 0 {
		t.Fatalf("UNRELATED_DISK_READ_BLOCKED_VALID_DRAFT: exit %d", code)
	}
	s3PrefsValidationEnvelope(t, output, true)
}

func TestS3PrefsValidateStdinDoesNotMigrateLegacy(t *testing.T) {
	home, state := s3PrefsPrivate(t)
	s3PrefsSeed(t, state, "preferences.json", `{"default_mode":"plan"}`)
	before := s3PrefsSnapshot(t, home, state)
	code, output, _ := s3PrefsIO(t, s3PrefsGoodDraft, func() int {
		return cmdPrefs(s3PrefsCommand(t, true), nil)
	})
	if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
		t.Fatal("VALIDATION_MIGRATED_LEGACY: readonly validation must not create settings.toml")
	}
	if code != 0 {
		t.Fatalf("valid draft exit %d", code)
	}
	s3PrefsValidationEnvelope(t, output, true)
}

func TestS3PrefsValidateStdinMissingStoreStaysAbsent(t *testing.T) {
	home, state := s3PrefsPrivate(t)
	before := s3PrefsSnapshot(t, home, state)
	code, output, _ := s3PrefsIO(t, s3PrefsGoodDraft, func() int {
		return cmdPrefs(s3PrefsCommand(t, true), nil)
	})
	if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
		t.Fatal("VALIDATION_CREATED_STORE")
	}
	if code != 0 {
		t.Fatalf("valid draft exit %d", code)
	}
	s3PrefsValidationEnvelope(t, output, true)
}

func TestS3PrefsValidateStdinOrdinaryReadControls(t *testing.T) {
	for _, realRoot := range []bool{false, true} {
		t.Run(fmt.Sprintf("root_%v", realRoot), func(t *testing.T) {
			home, state := s3PrefsPrivate(t)
			s3PrefsSeed(t, state, "settings.toml", s3PrefsGoodDisk)
			before := s3PrefsSnapshot(t, home, state)
			code, output, _ := s3PrefsIO(t, "draft not used by ordinary read", func() int {
				if !realRoot {
					return cmdPrefs(s3PrefsCommand(t, false), nil)
				}
				root := newRootCmd()
				root.SetArgs([]string{"prefs", "--json"})
				root.SetOut(os.Stdout)
				root.SetErr(os.Stderr)
				root.SetIn(os.Stdin)
				if err := root.Execute(); err != nil {
					return 2
				}
				return 0
			})
			var ordinary struct {
				Settings struct {
					DefaultMode string `json:"default_mode"`
				} `json:"settings"`
			}
			if code != 0 || json.Unmarshal([]byte(output), &ordinary) != nil || ordinary.Settings.DefaultMode != "plan" {
				t.Fatalf("ORDINARY_READ_CHANGED: exit %d", code)
			}
			if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
				t.Fatal("ORDINARY_READ_WROTE_STATE")
			}
		})
	}
}

func TestS3PrefsValidateStdinPublishedRoot(t *testing.T) {
	home, state := s3PrefsPrivate(t)
	s3PrefsSeed(t, state, "settings.toml", s3PrefsGoodDisk)
	before := s3PrefsSnapshot(t, home, state)
	root := newRootCmd()
	command, _, err := root.Find([]string{"prefs"})
	if err != nil || command.Name() != "prefs" {
		t.Fatal("PRIVATE_REAL_PREFS_COMMAND_ADMISSION")
	}
	if command.Flags().Lookup("validate-stdin") == nil {
		t.Fatal("VALIDATE_STDIN_FLAG_MISSING")
	}
	code, output, _ := s3PrefsIO(t, s3PrefsGoodDraft, func() int {
		root.SetArgs([]string{"prefs", "--validate-stdin", "--json"})
		root.SetOut(os.Stdout)
		root.SetErr(os.Stderr)
		root.SetIn(os.Stdin)
		if err := root.Execute(); err != nil {
			return 2
		}
		return 0
	})
	if after := s3PrefsSnapshot(t, home, state); !reflect.DeepEqual(before, after) {
		t.Fatal("ROOT_VALIDATION_WROTE_STATE")
	}
	if code != 0 {
		t.Fatalf("PUBLISHED_VALIDATOR_DID_NOT_ACCEPT_DRAFT: exit %d", code)
	}
	s3PrefsValidationEnvelope(t, output, true)
}
