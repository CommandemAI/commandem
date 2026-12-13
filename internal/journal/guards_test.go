package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestIncognitoWritesNothing(t *testing.T) {
	for _, tc := range [][2]string{{"COMMANDEM_CHAT_INCOGNITO", "1"}, {"COMMANDEM_PRIVACY_MODE", "incognito"}, {"COMMANDEM_PRIVACY_MODE", "strict"}} {
		t.Run(tc[1], func(t *testing.T) {
			j := fixture(t)
			t.Setenv(tc[0], tc[1])
			_, err := j.Append(context.Background(), event(t))
			if !errors.Is(err, ErrSuppressedIncognito) {
				t.Errorf("private write admitted: %v", err)
			}
			if _, err = os.Stat(j.Dir); !os.IsNotExist(err) {
				t.Error("incognito created journal directory")
			}
		})
	}
}
func TestTestGuardRefusesRealSupportDir(t *testing.T) {
	fixture(t)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	// The resolver now refuses startup support paths before returning them.
	// Exercise Journal's independent writer guard with a protected path string,
	// without resolving, probing or creating anything in that namespace.
	var protected string
	for _, candidate := range protectedRootsCapture.Roots {
		if errors.Is(support.GuardTestWrite(filepath.Join(candidate, "guard-probe.jsonl")), support.ErrTestWritesRealSupportDir) {
			protected = candidate
			break
		}
	}
	if protected == "" {
		t.Fatal("no captured startup support namespace; receiver cannot exercise guard")
	}
	j := &Journal{Dir: protected}
	ops := j.fs()
	ops.mkdirAll = func(string, os.FileMode) error {
		t.Fatal("unsafe draft reached filesystem before real-support test guard")
		return nil
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, support.ErrTestWritesRealSupportDir) {
		t.Errorf("test guard missing: %v", err)
	}
}
func TestHarnessEnvRefusedOnDefaultDir(t *testing.T) {
	skipUnlessDarwin(t, "a qualified native account home (native_home_other.go leaves it unqualified off darwin, so the refusal differs)")
	for _, key := range []string{"XCTestConfigurationFilePath", "COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT", "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT"} {
		t.Run(key, func(t *testing.T) {
			j := fixture(t)
			t.Setenv("COMMANDEM_HOME", "")
			// fixture already clears POLARIS_HOME. Keep the independent support
			// resolver in an owned HOME while isolating the harness-only guard.
			t.Setenv("HOME", t.TempDir())
			t.Setenv(key, "1")
			ops := j.fs()
			ops.guard = func(string) error { return nil }
			ops.isDefault = func(string) bool { return true }
			ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("harness guard reached filesystem"); return nil }
			j.ops = &ops
			_, err := j.Append(context.Background(), event(t))
			if !errors.Is(err, ErrTestOrigin) {
				t.Errorf("unisolated harness admitted: %v", err)
			}
		})
	}
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	lines := contents(t, j.segmentPath())
	var e Event
	for _, b := range splitComplete(lines) {
		if jsonUnmarshal(b, &e) == nil && e.Type == OwnerSeen {
			if !e.Origin.Test {
				t.Error("allowed isolated harness lost origin.test")
			}
			return
		}
	}
	t.Fatal("isolated harness event missing")
}
func TestInvalidDirectoryNeverWritesRelative(t *testing.T) {
	j := fixture(t)
	j.Dir = ""
	_, err := j.Append(context.Background(), event(t))
	if err == nil {
		t.Fatal("empty directory accepted")
	}
	if _, err = os.Stat(filepath.Join(".", j.clock().Format("2006-01")+".jsonl")); err == nil {
		t.Fatal("relative journal created")
	}
}
