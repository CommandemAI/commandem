//go:build darwin

package watermarkhook

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type ownedFixture struct {
	root, state, bundle, python, marker string
}

func fixture(t *testing.T) ownedFixture {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: private fixture root unavailable")
	}
	f := ownedFixture{
		root: filepath.Join(home, "workspace-é"), state: filepath.Join(home, "state"),
		bundle: filepath.Join(home, "reviewed-bundle"), python: filepath.Join(home, "python-fixture"),
		marker: filepath.Join(home, "unexpected-python-execution"),
	}
	for _, p := range []string{home, f.root, f.state, filepath.Join(f.bundle, "service", "scripts")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal("INSTRUMENT_INVALID: private fixture creation failed")
		}
		if err := os.Chmod(p, 0700); err != nil {
			t.Fatal("INSTRUMENT_INVALID: private fixture permissions failed")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COMMANDEM_HOME", f.state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", f.state)
	t.Setenv("POLARIS_HOME", "")
	// These synthetic files stand in for the closure, not upstream code. The
	// shell fixture is a tripwire only: neither Bind nor Spawn may execute it.
	for _, name := range []string{"hook_written_file.py", "audit_lib.py", "common.py", "clean_file.py"} {
		if err := os.WriteFile(filepath.Join(f.bundle, "service", "scripts", name), []byte("# owned inert watermark fixture\n"), 0600); err != nil {
			t.Fatal("INSTRUMENT_INVALID: synthetic closure creation failed")
		}
	}
	quotedMarker := "'" + strings.ReplaceAll(f.marker, "'", "'\"'\"'") + "'"
	program := "#!/bin/sh\n: > " + quotedMarker + "\nexit 91\n"
	if err := os.WriteFile(f.python, []byte(program), 0700); err != nil {
		t.Fatal("INSTRUMENT_INVALID: synthetic interpreter creation failed")
	}
	return f
}

func noExecution(t *testing.T, f ownedFixture) {
	t.Helper()
	if _, err := os.Lstat(f.marker); !os.IsNotExist(err) {
		t.Fatal("INSTRUMENT_INVALID: metadata operation executed the interpreter or tripwire is unreadable")
	}
}

func emptyState(t *testing.T, f ownedFixture) {
	t.Helper()
	entries, err := os.ReadDir(f.state)
	if err != nil || len(entries) != 0 {
		t.Fatal("WATERMARK_INERT_READ_WROTE_STATE: absent status or refusal must create no support records")
	}
}

func TestAbsentBindingIsOffAndSpawnInert(t *testing.T) {
	f := fixture(t)
	before := Inspect(f.root)
	if before.SchemaVersion != 1 || before.ProjectRoot != f.root || before.Mode != "off" || before.State != "off" ||
		before.Reason == "" || !reflect.DeepEqual(before.SupportedAgents, []string{"claude"}) {
		t.Fatal("WATERMARK_ABSENT_STATE: absent binding must be explicit Off with supported-agent disclosure")
	}
	command, err := Spawn(f.root, filepath.Join(f.root, "commandem-fixture"))
	if err != nil || command != "" {
		t.Fatal("WATERMARK_OFF_SPAWNED: Off must contribute no provider hook")
	}
	if !reflect.DeepEqual(before, Inspect(f.root)) {
		t.Fatal("WATERMARK_INERT_READ_CHANGED_STATE: repeated status must be stable")
	}
	emptyState(t, f)
	noExecution(t, f)
}

func TestOwnedBindingPersistsPinsAndNeedsExplicitCheckMode(t *testing.T) {
	f := fixture(t)
	bound, err := Bind(f.root, f.bundle, f.python)
	if err != nil || bound.State != "ready" {
		t.Errorf("WATERMARK_BIND_NOT_READY: owned local closure must bind without execution; state=%q err=%v", bound.State, err)
		return // Untreated RED terminates before later dependent operations.
	}
	if bound.Mode != "off" || bound.BundlePath != f.bundle || bound.PythonPath != f.python || len(bound.BundleSHA256) != 64 {
		t.Fatal("WATERMARK_BIND_IDENTITY: binding must retain exact local pins and remain Off")
	}
	if !reflect.DeepEqual(Inspect(f.root), bound) {
		t.Fatal("WATERMARK_BIND_NOT_PERSISTED: a fresh read must recover the same pinned status")
	}
	command, err := Spawn(f.root, filepath.Join(f.root, "commandem-fixture"))
	if err != nil || command != "" {
		t.Fatal("WATERMARK_BIND_AUTO_ENABLED: binding alone must not add a provider hook")
	}
	active, err := SetMode(f.root, "check")
	if err != nil || active.Mode != "check" || active.State != "ready" {
		t.Fatal("WATERMARK_CHECK_NOT_ENABLED: explicit Check must select the bound ready source")
	}
	command, err = Spawn(f.root, filepath.Join(f.root, "commandem-fixture"))
	if err != nil || !strings.Contains(command, "__watermark-file-hook") ||
		!strings.Contains(command, "--project") || !strings.Contains(command, "--config") || !strings.Contains(command, "--generation") {
		t.Fatal("WATERMARK_CHECK_HOOK_MISSING: explicit ready Check needs the scoped Commandem receiver")
	}
	noExecution(t, f)
}

func TestInvalidModeAndUnboundReceiverCannotExecute(t *testing.T) {
	f := fixture(t)
	status, err := SetMode(f.root, "automatic-clean-canary")
	if !errors.Is(err, ErrMode) || status.Mode != "off" || Inspect(f.root).State != "off" {
		t.Fatal("WATERMARK_INVALID_MODE_ARMED: unknown mode must refuse without changing Off")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := Handle(ctx, f.root, filepath.Join(f.state, "missing.json"), strings.Repeat("a", 64),
		strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":"fixture.txt"}}`))
	if result.ExitCode == 0 || result.Stdout != "" || result.Stderr == "" {
		t.Fatal("WATERMARK_UNBOUND_RECEIVER_SUCCEEDED: missing configuration is unavailable, not a clean check")
	}
	emptyState(t, f)
	noExecution(t, f)
}
