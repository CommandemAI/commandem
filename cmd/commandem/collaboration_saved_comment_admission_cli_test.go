package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

type savedAdmissionEntry615 struct {
	Mode     fs.FileMode `json:"mode"`
	Modified int64       `json:"modified"`
	SHA256   string      `json:"sha256,omitempty"`
}
type savedAdmissionFixture615 struct {
	root, home, construction, base, legacy, current, request, tools string
	legacyIdentity                                                  os.FileInfo
	before                                                          map[string]savedAdmissionEntry615
	outsideBefore                                                   map[string]savedAdmissionEntry615
}

func savedAdmissionWrite615(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal("INVALID_SETUP_ADMISSION_615", err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal("INVALID_SETUP_ADMISSION_615", err)
	}
}
func savedAdmissionTree615(t *testing.T, root string) map[string]savedAdmissionEntry615 {
	t.Helper()
	result := map[string]savedAdmissionEntry615{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		item := savedAdmissionEntry615{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(raw)
			item.SHA256 = "sha256:" + hex.EncodeToString(sum[:])
		} else if !info.IsDir() {
			return fmt.Errorf("fixture has an unexpected nonregular entry")
		}
		result[filepath.ToSlash(rel)] = item
		return nil
	})
	if err != nil {
		t.Fatal("INVALID_WITNESS_ADMISSION_615", err)
	}
	return result
}
func savedAdmissionFixtureBuild615(t *testing.T, raw string) *savedAdmissionFixture615 {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Fatal("INVALID_PLATFORM_ADMISSION_615: actual legacy migration proof requires darwin; root must not run this sample elsewhere")
	}
	root := t.TempDir()
	f := &savedAdmissionFixture615{root: root, home: filepath.Join(root, "home"), construction: filepath.Join(root, "construction"), tools: filepath.Join(root, "outside", "tools"), request: filepath.Join(root, "outside", "request.json")}
	f.base = filepath.Join(f.home, "Library", "Application Support")
	f.legacy = filepath.Join(f.base, "polaris")
	f.current = filepath.Join(f.base, "commandem")
	for _, path := range []string{f.legacy, f.construction, f.tools} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal("INVALID_SETUP_ADMISSION_615", err)
		}
	}
	// Invalid operations data is deliberate: selected requests must refuse on
	// pure payload admission before operations-state parsing. Nothing is secret.
	savedAdmissionWrite615(t, filepath.Join(f.legacy, "collaboration-operations.json"), []byte("{SYNTHETIC_UNPARSED_OPERATIONS_615"))
	savedAdmissionWrite615(t, filepath.Join(f.legacy, "marker.txt"), []byte("SYNTHETIC_LEGACY_MARKER_615\n"))
	savedAdmissionWrite615(t, f.request, []byte(raw))
	for _, name := range []string{"claude", "codex", "gemini", "gh", "git", "curl", "wget", "ollama", "open", "osascript"} {
		path := filepath.Join(f.tools, name)
		savedAdmissionWrite615(t, path, []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"))
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal("INVALID_SETUP_ADMISSION_615", err)
		}
	}
	info, err := os.Lstat(f.legacy)
	if err != nil || !info.IsDir() {
		t.Fatal("INVALID_SETUP_ADMISSION_615: legacy not a directory", err)
	}
	f.legacyIdentity = info
	if _, err := os.Lstat(f.current); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("INVALID_SETUP_ADMISSION_615: current directory must be absent", err)
	}
	f.before = savedAdmissionTree615(t, f.home)
	f.outsideBefore = savedAdmissionTree615(t, filepath.Join(f.root, "outside"))
	return f
}
func (f *savedAdmissionFixture615) activate(t *testing.T) {
	t.Helper()
	// Both overrides must be empty; a live override masks the legacy branch.
	// This synthetic HOME differs from the test's startup HOME. GuardTestWrite
	// does not wrap migrateLegacyDir's direct os.Rename in any event.
	t.Setenv("HOME", f.home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "1")
	t.Setenv("COMMANDEM_NO_FOREIGN_SNAPSHOT", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("PATH", f.tools)
	if os.Getenv("COMMANDEM_HOME") != "" || os.Getenv("POLARIS_HOME") != "" {
		t.Fatal("INVALID_ENV_ADMISSION_615: support override remains")
	}
}
func (f *savedAdmissionFixture615) parsedCommand(t *testing.T, flagArgs ...string) *cobra.Command {
	t.Helper()
	// Construct the REAL production root under a DIFFERENT synthetic HOME and
	// explicit support override, so no constructor can consume the target
	// migration. No main()/execute() startup is being exercised or bypassed in
	// the shipped app: this instrument intentionally calls the local dispatcher.
	t.Setenv("HOME", f.construction)
	t.Setenv("COMMANDEM_HOME", filepath.Join(f.construction, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("PATH", f.tools)
	root := newRootCmd()
	cmd, rest, err := root.Find([]string{"sync"})
	if err != nil || cmd == nil || cmd.Name() != "sync" || len(rest) != 0 {
		t.Fatal("INVALID_PARSER_ADMISSION_615: production sync leaf unavailable", err)
	}
	cmd.SetContext(context.Background())
	if err := cmd.ParseFlags(flagArgs); err != nil {
		t.Fatal("INVALID_PARSER_ADMISSION_615: actual registered flags refused", err)
	}
	if !reflect.DeepEqual(f.before, savedAdmissionTree615(t, f.home)) || !reflect.DeepEqual(f.outsideBefore, savedAdmissionTree615(t, filepath.Join(f.root, "outside"))) {
		t.Fatal("INVALID_SETUP_ADMISSION_615: construction consumed target fixture")
	}
	f.activate(t)
	return cmd
}
func savedAdmissionCapture615(t *testing.T, cmd *cobra.Command, dispatch func(*cobra.Command) (bool, int)) (bool, int, string, string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal("INVALID_CAPTURE_ADMISSION_615", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		t.Fatal("INVALID_CAPTURE_ADMISSION_615", err)
	}
	type readResult struct {
		raw []byte
		err error
	}
	read := func(r *os.File) <-chan readResult {
		ch := make(chan readResult, 1)
		go func() { raw, err := io.ReadAll(r); ch <- readResult{raw, errors.Join(err, r.Close())} }()
		return ch
	}
	outDone, errDone := read(outR), read(errR)
	var handled bool
	var code int
	var closeErr error
	func() {
		oldOut, oldErr := os.Stdout, os.Stderr
		os.Stdout, os.Stderr = outW, errW
		defer func() { closeErr = errors.Join(outW.Close(), errW.Close()); os.Stdout, os.Stderr = oldOut, oldErr }()
		handled, code = dispatch(cmd)
	}()
	out, diagnostic := <-outDone, <-errDone
	if err := errors.Join(closeErr, out.err, diagnostic.err); err != nil {
		t.Fatal("INVALID_CAPTURE_ADMISSION_615", err)
	}
	return handled, code, string(out.raw), string(diagnostic.raw)
}
func (f *savedAdmissionFixture615) classify(t *testing.T) string {
	t.Helper()
	if !reflect.DeepEqual(f.outsideBefore, savedAdmissionTree615(t, filepath.Join(f.root, "outside"))) {
		t.Fatal("INVALID_EFFECT_ADMISSION_615: request/tools changed")
	}
	if _, err := os.Lstat(filepath.Join(f.home, "provider-called")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("INVALID_EFFECT_ADMISSION_615: sentinel invoked or unresolved")
	}
	after := savedAdmissionTree615(t, f.home)
	if reflect.DeepEqual(f.before, after) {
		info, err := os.Lstat(f.legacy)
		if err != nil || !os.SameFile(f.legacyIdentity, info) {
			t.Fatal("INVALID_WITNESS_ADMISSION_615: legacy identity replaced", err)
		}
		if _, err := os.Lstat(f.current); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("INVALID_WITNESS_ADMISSION_615: unexpected current entry", err)
		}
		return "preserved"
	}
	if _, err := os.Lstat(f.legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("INVALID_EFFECT_ADMISSION_615: changed fixture without exact legacy removal", err)
	}
	info, err := os.Lstat(f.current)
	if err != nil || !os.SameFile(f.legacyIdentity, info) {
		t.Fatal("INVALID_EFFECT_ADMISSION_615: migration did not retain directory identity", err)
	}
	// Only the support parent mtime may change during the known same-parent
	// rename. Every path, mode, other mtime and payload hash must match the
	// independently modeled relocation; no arbitrary changed-tree RED passes.
	const oldPrefix = "Library/Application Support/polaris"
	const newPrefix = "Library/Application Support/commandem"
	want := map[string]savedAdmissionEntry615{}
	for key, item := range f.before {
		if key == oldPrefix || strings.HasPrefix(key, oldPrefix+"/") {
			key = newPrefix + strings.TrimPrefix(key, oldPrefix)
		}
		want[key] = item
	}
	const parent = "Library/Application Support"
	if item, ok := want[parent]; ok {
		if observed, ok := after[parent]; ok {
			item.Modified = observed.Modified
			want[parent] = item
		}
	}
	if !reflect.DeepEqual(want, after) {
		t.Fatal("INVALID_EFFECT_ADMISSION_615: changes exceed exact modeled legacy rename")
	}
	return "migrated"
}
func savedAdmissionLog615(t *testing.T, kind string, args []string, handled bool, code int, out, diagnostic, classification string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"kind": kind, "flag_args": args, "handled": handled, "exit": code, "stdout": out, "stderr": diagnostic, "fixture": classification, "ordinary_main_exercised": false})
	if err != nil {
		t.Fatal("INVALID_LOG_ADMISSION_615", err)
	}
	t.Logf("SAVED_ADMISSION_COMMAND_615 %s", raw)
}
func savedAdmissionExpectPreserved615(t *testing.T, f *savedAdmissionFixture615) {
	t.Helper()
	if got := f.classify(t); got != "preserved" {
		t.Fatalf("SAVED_ADMISSION_HEALTHY_615: expected exact preservation, got %s", got)
	}
}

func TestSavedCommentAdmission615C0(t *testing.T) {
	t.Run("locator-rename-positive", func(t *testing.T) {
		f := savedAdmissionFixtureBuild615(t, `{}`)
		f.activate(t)
		got := collabsync.DefaultOperationsStore().Path()
		if got != filepath.Join(f.current, "collaboration-operations.json") {
			t.Fatal("INVALID_LOCATOR_ADMISSION_615: unexpected path", got)
		}
		if f.classify(t) != "migrated" {
			t.Fatal("INVALID_LOCATOR_ADMISSION_615: real legacy rename not delivered")
		}
		t.Log("SAVED_ADMISSION_LOCATOR_615 exact_owned_directory_rename=true payloads_preserved=true")
	})
	t.Run("inspection-path-opposite", func(t *testing.T) {
		f := savedAdmissionFixtureBuild615(t, `{}`)
		f.activate(t)
		got := support.InspectionPath("collaboration-operations.json")
		if got != filepath.Join(f.legacy, "collaboration-operations.json") {
			t.Fatal("INVALID_LOCATOR_ADMISSION_615: inspection did not select legacy in place", got)
		}
		savedAdmissionExpectPreserved615(t, f)
	})
	for _, arm := range []struct {
		name, raw, selector, want string
		extra                     []string
		code                      int
		dispatch                  func(*cobra.Command) (bool, int)
	}{
		{"saved-preview-malformed", `[]`, "preview-saved-local-markdown-comment", "commandem: preview saved Local Markdown Comment: saved Comment input must be one strict JSON object\n", nil, 1, dispatchSavedLocalMarkdownCommentPreview},
		{"delivery-preview-malformed", `[]`, "preview-saved-local-markdown-comment-delivery", "commandem: preview saved Local Markdown Comment delivery: saved Comment delivery input must be one strict JSON object\n", nil, 1, dispatchSavedLocalMarkdownCommentDelivery},
		{"native-preview-incognito", `{"schema_version":999,"native_source":{"privacy_mode":"incognito"}}`, "preview-native-local-markdown-comment-delivery", "commandem: preview native Comment delivery: Incognito refuses native saved Local Markdown Comment delivery preview\n", nil, 1, dispatchNativeSavedLocalMarkdownCommentDelivery},
		{"apply-empty-approval", `[]`, "apply-saved-local-markdown-comment-delivery", "commandem: --apply-saved-local-markdown-comment-delivery requires --approve-digest from the reviewed delivery preview\n", []string{"--approve-digest="}, 2, dispatchSavedLocalMarkdownCommentDelivery},
		{"saved-preview-conflicting-flag", `[]`, "preview-saved-local-markdown-comment", "commandem: --approve-digest is not used by standalone saved Local Markdown Comment preview\n", []string{"--approve-digest="}, 2, dispatchSavedLocalMarkdownCommentPreview},
	} {
		t.Run(arm.name, func(t *testing.T) {
			f := savedAdmissionFixtureBuild615(t, arm.raw)
			args := append([]string{"--" + arm.selector, f.request, "--json"}, arm.extra...)
			cmd := f.parsedCommand(t, args...)
			handled, code, out, diagnostic := savedAdmissionCapture615(t, cmd, arm.dispatch)
			classification := f.classify(t)
			savedAdmissionLog615(t, arm.name, args, handled, code, out, diagnostic, classification)
			if !handled || code != arm.code || out != "" || diagnostic != arm.want {
				t.Fatal("INVALID_HEALTHY_ADMISSION_615: expected exact existing refusal", handled, code, out, diagnostic)
			}
			if classification != "preserved" {
				t.Fatal("SAVED_ADMISSION_HEALTHY_615: existing early refusal migrated legacy fixture")
			}
		})
	}
}
