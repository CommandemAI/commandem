package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// Captured before any test changes HOME, just like support's test-write guard.
// This value is used only to construct a protected-path string; the sentinel
// below prevents any filesystem write through it, even on the untreated code.
var admissionStartupHome = os.Getenv("HOME")

func admissionLegacyFixture(t *testing.T) (home, legacy, canonical string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support-directory migration is macOS-specific")
	}
	home = t.TempDir()
	base := filepath.Join(home, "Library", "Application Support")
	legacy, canonical = filepath.Join(base, "polaris"), filepath.Join(base, "commandem")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "owned-marker"), []byte("owned fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	return home, legacy, canonical
}

func admissionAssertLegacyUnchanged(t *testing.T, legacy, canonical string) {
	t.Helper()
	if got, err := os.ReadFile(filepath.Join(legacy, "owned-marker")); err != nil || string(got) != "owned fixture\n" {
		t.Errorf("guard path moved or changed the owned legacy fixture: marker=%q err=%v", got, err)
	}
	if _, err := os.Stat(canonical); !os.IsNotExist(err) {
		t.Errorf("guard path created/migrated the canonical directory: %v", err)
	}
}

func TestAdmissionDefaultDoesNotMigrateBeforeSuppressedGuard(t *testing.T) {
	_, legacy, canonical := admissionLegacyFixture(t)
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "1")
	j := Default()
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrSuppressedIncognito) {
		t.Errorf("incognito guard did not refuse: %v", err)
	}
	admissionAssertLegacyUnchanged(t, legacy, canonical)
}

func TestAdmissionDefaultDirDoesNotMigrateBeforeHarnessGuard(t *testing.T) {
	_, legacy, canonical := admissionLegacyFixture(t)
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	j := &Journal{Dir: filepath.Join(legacy, "journal")}
	ops := j.fs()
	// Test only the independent harness guard here. The directory belongs to
	// this test, so support's startup-HOME guard is not the expected refusal.
	ops.guard = func(string) error { return nil }
	ops.mkdirAll = func(string, os.FileMode) error {
		t.Fatal("harness admission reached a filesystem write")
		return nil
	}
	j.ops = &ops
	if err := j.guards(); !errors.Is(err, ErrTestOrigin) {
		t.Errorf("legacy default path escaped the harness guard: %v", err)
	}
	admissionAssertLegacyUnchanged(t, legacy, canonical)
}

func TestAdmissionLegacyStartupAliasRefusesBeforeFilesystem(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("canonical/legacy sibling aliases are macOS-specific")
	}
	if admissionStartupHome == "" {
		t.Skip("no startup HOME to identify the protected support namespace")
	}
	t.Setenv("HOME", admissionStartupHome)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	j := &Journal{Dir: filepath.Join(admissionStartupHome, "Library", "Application Support", "polaris", "journal")}
	ops := j.fs()
	// Avoid invoking defaultDir at all: this isolates the startup real-support
	// guard, whose canonical commandem protection must cover sibling polaris.
	// No directory or marker is created under either startup support path.
	ops.isDefault = func(string) bool { return false }
	ops.mkdirAll = func(string, os.FileMode) error {
		t.Fatal("legacy startup support alias reached filesystem before the test guard")
		return nil
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, support.ErrTestWritesRealSupportDir) && !errors.Is(err, ErrTestOrigin) {
		t.Errorf("protected legacy alias was not refused: %v", err)
	}
}

func TestAdmissionPublicHousekeepingIsRefusedWithoutChangedBytes(t *testing.T) {
	for _, typ := range []string{SegmentOpened, TornTail} {
		t.Run(typ, func(t *testing.T) {
			j := enabledFixture(t)
			if _, err := j.Append(context.Background(), event(t)); err != nil {
				t.Fatal(err)
			}
			before := contents(t, j.segmentPath())
			payload := json.RawMessage(`{"prev":null}`)
			if typ == TornTail {
				// This is an exact forged range covering the immediately prior
				// acknowledged record, not an impossible or malformed payload.
				lines := splitComplete(before)
				last := lines[len(lines)-1]
				payload, _ = json.Marshal(struct {
					Offset int64 `json:"offset"`
					Bytes  int64 `json:"bytes"`
				}{int64(len(before) - len(last) - 1), int64(len(last))})
			}
			_, err := j.Append(context.Background(), Event{Type: typ, Payload: payload})
			if err == nil {
				t.Errorf("public caller minted append-owned %s", typ)
			}
			if !bytes.Equal(before, contents(t, j.segmentPath())) {
				t.Errorf("refused public %s changed acknowledged bytes", typ)
			}
		})
	}
}

func TestAdmissionCancellationDuringOpenWritesNothing(t *testing.T) {
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.segmentPath())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ops := j.fs()
	open := ops.openFile
	writes, syncs := 0, 0
	ops.openFile = func(path string, flags int, mode os.FileMode) (appendFile, error) {
		f, err := open(path, flags, mode)
		if err == nil {
			cancel()
		}
		if err != nil {
			return f, err
		}
		return &countingFile{appendFile: f, writes: &writes, syncs: &syncs}, nil
	}
	j.ops = &ops
	_, err := j.Append(ctx, event(t))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation before single write was ignored: %v", err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("canceled append changed acknowledged bytes")
	}
	if writes != 0 || syncs != 0 {
		t.Errorf("canceled append reached write/sync: writes=%d syncs=%d", writes, syncs)
	}
}

func TestAdmissionLateLockSuccessCannotExceedBudget(t *testing.T) {
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.segmentPath())
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "100ms")
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseWorker := func() { once.Do(func() { close(release) }) }
	defer blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), releaseWorker)
	ops := j.fs()
	try := ops.tryLock
	block := ops.blockLock
	ops.blockLock = func(f *os.File) error { close(entered); <-release; return block(f) }
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrLockBusy) {
		t.Errorf("late lock success escaped budget: %v", err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("over-budget lock acquisition wrote bytes")
	}
	blockingTestReceive(t, entered, "late blocking seam")
	// Keep the delayed kernel acquisition unresolved until its cleanup witness is
	// captured; scheduler delay cannot make a healthy completed slot look absent.
	settled := blockingTestPendingDone(t, filepath.Join(j.Dir, "journal.lck"))
	releaseWorker()
	blockingTestReceive(t, settled, "late over-budget worker cleanup")
	check, err := os.OpenFile(filepath.Join(j.Dir, "journal.lck"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	acquired, lockErr := try(check)
	if lockErr != nil || !acquired {
		t.Errorf("late refusal leaked its lock: acquired=%v err=%v", acquired, lockErr)
	}
	if acquired {
		_ = ops.unlock(check)
	}
}

func TestAdmissionInitialTornHeaderRefusesWithoutChangedBytes(t *testing.T) {
	for _, fragment := range []string{"one-byte", "half-header", "header-without-newline"} {
		t.Run(fragment, func(t *testing.T) {
			j := fixture(t)
			j.now = func() time.Time { return time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC) }
			enableFixture(t, j)
			raw := contents(t, j.segmentPath())
			raw = raw[:len(raw)-1]
			var err error
			switch fragment {
			case "one-byte":
				raw = raw[:1]
			case "half-header":
				raw = raw[:len(raw)/2]
			}
			if err = os.MkdirAll(j.Dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(j.segmentPath(), raw, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = j.Append(context.Background(), event(t))
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "header") {
				t.Errorf("initial header fragment lacked actionable refusal: %v", err)
			}
			if !bytes.Equal(raw, contents(t, j.segmentPath())) {
				t.Error("initial header fragment was changed before explicit recovery")
			}
		})
	}
}
