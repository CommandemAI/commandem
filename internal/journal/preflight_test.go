package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// Always unenabled. A positive context check must not silently make a journal or
// require business privacy metadata merely to reject a CLI before its lookup.
func preflightFixture(t *testing.T) *Journal {
	t.Helper()
	j := fixture(t)
	for _, key := range []string{"XCTestConfigurationFilePath", "COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT", "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT"} {
		t.Setenv(key, "")
	}
	j.AdmitSubject = func(context.Context, Subject) (SubjectPrivacy, error) {
		t.Fatal("context preflight performed business subject lookup")
		return SubjectPrivacyUnknown, nil
	}
	ops := j.fs()
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("context preflight created a directory"); return nil }
	ops.openFile = func(string, int, os.FileMode) (appendFile, error) {
		t.Fatal("context preflight opened journal data for writing")
		return nil, nil
	}
	ops.openLock = func(string, int, os.FileMode) (*os.File, error) {
		t.Fatal("context preflight opened a lock sentinel")
		return nil, nil
	}
	ops.openRead = func(string) (*os.File, error) {
		t.Fatal("context preflight opened journal data for reading")
		return nil, nil
	}
	ops.writeCheckpoint = func(string, []byte) error { t.Fatal("context preflight published metadata"); return nil }
	ops.syncDir = func(string) error { t.Fatal("context preflight synced a journal directory"); return nil }
	j.ops = &ops
	return j
}
func preflightAssertNoState(t *testing.T, j *Journal) {
	t.Helper()
	for _, path := range []string{j.Dir, j.birthPath(), j.checkpointPath()} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("preflight created state or could not establish absence at owned fixture path: %v", err)
		}
	}
}

func TestCheckWriteContextRefusesPrivateProcesses(t *testing.T) {
	for _, tc := range [][2]string{{"COMMANDEM_CHAT_INCOGNITO", "1"}, {"COMMANDEM_PRIVACY_MODE", "incognito"}, {"COMMANDEM_PRIVACY_MODE", "strict"}, {"COMMANDEM_PRIVACY_MODE", "STRICT"}} {
		t.Run(tc[0]+"="+tc[1], func(t *testing.T) {
			j := preflightFixture(t)
			t.Setenv(tc[0], tc[1])
			if err := j.CheckWriteContext(context.Background()); !errors.Is(err, ErrSuppressedIncognito) {
				t.Errorf("private context admitted before lookup: %v", err)
			}
			preflightAssertNoState(t, j)
		})
	}
}
func TestCheckWriteContextAlreadyCancelledSkipsGuardAndSubject(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancelled", true: "deadline"}[expired], func(t *testing.T) {
			j := preflightFixture(t)
			ops := j.fs()
			ops.guard = func(string) error { t.Fatal("already-cancelled preflight reached guard lookup"); return nil }
			j.ops = &ops
			ctx, cancel := context.WithCancel(context.Background())
			want := error(context.Canceled)
			if expired {
				cancel()
				ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				want = context.DeadlineExceeded
			} else {
				cancel()
			}
			defer cancel()
			if err := j.CheckWriteContext(ctx); !errors.Is(err, want) {
				t.Errorf("expired context not preserved: got %v want %v", err, want)
			}
			preflightAssertNoState(t, j)
		})
	}
}
func TestCheckWriteContextDelegatesCompletePackageGuard(t *testing.T) {
	j := preflightFixture(t)
	want := errors.New("owned synthetic guard refusal")
	ops := j.fs()
	calls := 0
	ops.guard = func(string) error { calls++; return want }
	j.ops = &ops
	if err := j.CheckWriteContext(context.Background()); !errors.Is(err, want) || calls != 1 {
		t.Errorf("package guard was skipped, duplicated or rewritten: calls%d err%v", calls, err)
	}
	preflightAssertNoState(t, j)
}
func TestCheckWriteContextCancellationDuringGuardRefuses(t *testing.T) {
	j := preflightFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ops := j.fs()
	calls := 0
	ops.guard = func(string) error { calls++; cancel(); return nil }
	j.ops = &ops
	if err := j.CheckWriteContext(ctx); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("guard-time cancellation became admission: calls%d err%v", calls, err)
	}
	preflightAssertNoState(t, j)
}

func TestCheckWriteContextHarnessNamespacesStayProtected(t *testing.T) {
	for _, shape := range []string{"captured-canonical", "captured-legacy", "native-override", "current-canonical", "current-legacy"} {
		t.Run(shape, func(t *testing.T) {
			j := preflightFixture(t)
			owned := t.TempDir()
			startup := filepath.Join(owned, "captured-startup-home")
			native := filepath.Join(owned, "native-home")
			current := filepath.Join(owned, "current-home")
			installSyntheticRoots(t, collectProtectedJournalRoots(startup, func() (string, error) { return native, nil }, "darwin", "", ""))
			t.Setenv("HOME", current)
			t.Setenv("LOCALAPPDATA", filepath.Join(current, "AppData", "Local"))
			t.Setenv("XDG_DATA_HOME", filepath.Join(current, ".local", "share"))
			name := "commandem"
			if shape == "captured-legacy" || shape == "current-legacy" {
				name = "polaris"
			}
			switch shape {
			case "captured-canonical", "captured-legacy":
				j.Dir = filepath.Join(startup, "Library", "Application Support", name, "journal")
				t.Setenv("COMMANDEM_HOME", filepath.Dir(j.Dir))
			case "native-override":
				j.Dir = filepath.Join(native, "Library", "Application Support", name, "journal")
				t.Setenv("COMMANDEM_HOME", filepath.Dir(j.Dir))
			default:
				t.Setenv("COMMANDEM_HOME", "")
				t.Setenv("POLARIS_HOME", "")
				// Existing nonmigrating accessor supplies the current namespace.
				// No parallel reimplementation of protectedRootStatus is introduced.
				inspected := support.InspectionPath("journal")
				j.Dir = filepath.Join(filepath.Dir(filepath.Dir(inspected)), name, "journal")
			}
			t.Setenv("COMMANDEM_SNAPSHOT", "1")
			ops := j.fs()
			// Isolate the package's harness guard using wholly owned path strings;
			// writer effects still fail above even against an incorrect treatment.
			ops.guard = func(string) error { return nil }
			ops.isDefault = protectedDefaultDir
			j.ops = &ops
			if err := j.CheckWriteContext(context.Background()); !errors.Is(err, ErrTestOrigin) {
				t.Errorf("%s harness context admitted: %v", shape, err)
			}
			preflightAssertNoState(t, j)
		})
	}
}
func TestCheckWriteContextUnknownNativeIdentityRefusesHarness(t *testing.T) {
	j := preflightFixture(t)
	installSyntheticRoots(t, protectedRootSet{NativeKnown: false})
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	ops := j.fs()
	ops.guard = func(string) error { return nil }
	j.ops = &ops
	if err := j.CheckWriteContext(context.Background()); !errors.Is(err, ErrTestOrigin) {
		t.Errorf("unknown native context became harness admission: %v", err)
	}
	preflightAssertNoState(t, j)
}
func TestCheckWriteContextHealthyOwnedRootNeedsNoSubjectAndCreatesNothing(t *testing.T) {
	for _, harness := range []bool{false, true} {
		t.Run(map[bool]string{false: "standard", true: "isolated-harness"}[harness], func(t *testing.T) {
			j := preflightFixture(t)
			installSyntheticRoots(t, protectedRootSet{Roots: []string{filepath.Join(t.TempDir(), "protected", "journal")}, NativeKnown: true})
			t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
			if harness {
				t.Setenv("COMMANDEM_SNAPSHOT", "1")
			}
			if err := j.CheckWriteContext(context.Background()); err != nil {
				t.Errorf("owned standard context wrongly refused or asked for subject: %v", err)
			}
			preflightAssertNoState(t, j)
		})
	}
}
func TestCheckWriteContextInvalidDirectoryRefuses(t *testing.T) {
	for _, path := range []string{"", "owned-relative-journal"} {
		t.Run(map[bool]string{true: "empty", false: "relative"}[path == ""], func(t *testing.T) {
			j := preflightFixture(t)
			j.Dir = path
			ops := j.fs()
			ops.guard = func(string) error { return nil }
			j.ops = &ops
			if err := j.CheckWriteContext(context.Background()); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("invalid directory became context admission: %v", err)
			}
			// No relative filesystem lookup/write is needed to assert this path:
			// every journal open/mkdir/lock/publish seam is fatal above.
		})
	}
}
