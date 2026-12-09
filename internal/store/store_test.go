package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// WithLock must serialize a read-modify-write so concurrent updaters
// don't lose each other's change. Without the lock the sleep-widened
// window guarantees lost updates and the final count would be < N.
func TestWithLockSerializesRMW(t *testing.T) {
	path := filepath.Join(t.TempDir(), "counter")
	if err := os.WriteFile(path, []byte("0"), 0o644); err != nil {
		t.Fatal(err)
	}
	const workers = 20
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = WithLock(path, func() error {
				b, _ := os.ReadFile(path)
				n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
				time.Sleep(time.Millisecond) // widen the RMW window
				return WriteAtomic(path, []byte(strconv.Itoa(n+1)), 0o644)
			})
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(path)
	got, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if got != workers {
		t.Fatalf("lost updates: counter=%d want %d", got, workers)
	}
}

func TestWriteAtomicCreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "a.json")
	if err := WriteAtomic(path, []byte(`{"k":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"k":1}` {
		t.Errorf("content = %q", got)
	}
	// The tmp must not linger after a successful rename.
	if _, err := os.Stat(path + ".tmp"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".tmp still exists after successful write")
	}
	// Parent dir got created with the documented 0o755. Windows has no
	// POSIX permission-bit model (NTFS is ACL-based); Go's os.FileMode
	// there synthesizes a permission value from the read-only attribute
	// alone, never matching a requested 0o755 -- found via a native
	// Windows ARM64 `go test` run, 2026-10-15. Skip just this assertion
	// there; the content and tmp-cleanup checks above are still real and
	// still run on every OS.
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if perm := st.Mode().Perm(); perm != 0o755 {
			t.Errorf("parent perm = %v, want 0o755 (umask may affect; non-fatal)", perm)
		}
	}
}

func TestWriteAtomicReplacesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new" {
		t.Errorf("got %q, want new", got)
	}
}

func TestWriteAtomicEmptyData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty")
	if err := WriteAtomic(path, []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() != 0 {
		t.Errorf("size = %d, want 0", st.Size())
	}
}

func TestAppendLineCreatesAndTerminates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "log.jsonl")
	if err := AppendLine(path, []byte(`{"i":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, []byte(`{"i":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"i\":1}\n{\"i\":2}\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// Newline-delimited: splitting on '\n' must yield exactly two
	// non-empty lines and one trailing empty (the final '\n').
	lines := strings.Split(string(got), "\n")
	if len(lines) != 3 || lines[0] == "" || lines[1] == "" || lines[2] != "" {
		t.Errorf("line shape unexpected: %#v", lines)
	}
}

func TestSplitLines(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"empty", "", nil},
		{"single line no newline", "abc", []string{"abc"}},
		{"single line with newline", "abc\n", []string{"abc"}},
		{"two lines", "abc\ndef\n", []string{"abc", "def"}},
		{"trailing without newline", "abc\ndef", []string{"abc", "def"}},
		{"consecutive newlines skipped", "abc\n\ndef\n", []string{"abc", "def"}},
		{"all newlines", "\n\n\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SplitLines([]byte(tt.input))
			if len(got) != len(tt.want) {
				t.Fatalf("len = %d, want %d; got %v", len(got), len(tt.want), got)
			}
			for i := range got {
				if string(got[i]) != tt.want[i] {
					t.Errorf("[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestAppendLineAppendsToExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log.jsonl")
	if err := os.WriteFile(path, []byte("prior\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "prior\nnew\n" {
		t.Errorf("got %q, want prior\\nnew\\n", got)
	}
}

// TryLock is the single-instance guard: the first holder gets ok=true and
// a second concurrent attempt gets ok=false until the first releases.
func TestTryLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon")
	release, ok, err := TryLock(path)
	if err != nil || !ok {
		t.Fatalf("first TryLock: ok=%v err=%v, want true/nil", ok, err)
	}
	if _, ok2, _ := TryLock(path); ok2 {
		t.Fatal("second TryLock acquired while first holds it")
	}
	release()
	r2, ok3, err := TryLock(path)
	if err != nil || !ok3 {
		t.Fatalf("TryLock after release: ok=%v err=%v, want true/nil", ok3, err)
	}
	r2()
}

func TestLockBlocksUntilRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "roadmap")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan func(), 1)
	errCh := make(chan error, 1)
	go func() {
		r, err := Lock(path)
		if err != nil {
			errCh <- err
			return
		}
		acquired <- r
	}()
	select {
	case r := <-acquired:
		r()
		t.Fatal("second Lock acquired before the first released")
	case err := <-errCh:
		t.Fatal(err)
	case <-time.After(25 * time.Millisecond):
	}
	release()
	select {
	case r := <-acquired:
		r()
	case err := <-errCh:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("second Lock did not acquire after release")
	}
}

// A symlink at the lock path must not be followed. Opening it used to
// replace the symlink target, so a planted roadmap lock can write wherever
// that link points.
func TestLockRefusesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW is not available on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "secret")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "roadmap.lck")); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(filepath.Join(dir, "roadmap")); err == nil {
		t.Fatal("Lock followed a symlink lock file")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep" {
		t.Fatalf("symlink target changed: %q", got)
	}
}

func TestQuarantineCorrupt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	if err := os.WriteFile(p, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst, err := QuarantineCorrupt(p)
	if err != nil {
		t.Fatalf("QuarantineCorrupt: %v", err)
	}
	if dst != p+".corrupt" {
		t.Errorf("dst = %q, want %q", dst, p+".corrupt")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("original file should be gone after quarantine")
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "{corrupt" {
		t.Errorf("quarantined bytes = %q (err %v), want original preserved", b, err)
	}
}

func TestQuarantineCorruptMissingFile(t *testing.T) {
	// Quarantining a non-existent file is an error (nothing to preserve).
	if _, err := QuarantineCorrupt(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Error("expected error quarantining a missing file")
	}
}

func TestAppendLineCapped(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	// Append 2500 lines with a cap of 1000; the file must keep the LAST
	// 1000 (the most recent), in order.
	for i := 0; i < 2500; i++ {
		if err := AppendLineCapped(p, []byte(strconv.Itoa(i)), 0o644, 1000); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := SplitLines(data)
	if len(lines) != 1000 {
		t.Fatalf("kept %d lines, want 1000 (cap)", len(lines))
	}
	if string(lines[0]) != "1500" {
		t.Errorf("first kept line = %q, want %q (tail preserved)", lines[0], "1500")
	}
	if string(lines[len(lines)-1]) != "2499" {
		t.Errorf("last line = %q, want %q (newest)", lines[len(lines)-1], "2499")
	}
}

func TestAppendLineCappedDisabled(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	for i := 0; i < 50; i++ {
		_ = AppendLineCapped(p, []byte("x"), 0o644, 0) // 0 = no cap
	}
	data, _ := os.ReadFile(p)
	if n := len(SplitLines(data)); n != 50 {
		t.Errorf("maxLines<=0 should not trim; got %d lines, want 50", n)
	}
}

func TestAppendLineSeparatesExistingUnterminatedRecords(t *testing.T) {
	for _, prior := range []string{`{"old":true}`, `{"old":"torn`} {
		t.Run(prior, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "owned.jsonl")
			if err := os.WriteFile(path, []byte(prior), 0600); err != nil {
				t.Fatal(err)
			}
			if err := AppendLine(path, []byte(`{"new":true}`), 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := prior + "\n" + `{"new":true}` + "\n"
			if string(raw) != want {
				t.Fatalf("new record swallowed by unterminated prior bytes: got=%q want=%q", raw, want)
			}
		})
	}
}
func TestAppendLinePreservesWriteOnlyAndExplicitSeparatorCapabilities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.jsonl")
	if err := os.WriteFile(path, []byte("prior\n"), 0200); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, []byte("new"), 0200); err != nil {
		t.Fatalf("write-only append capability removed: %v", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "prior\nnew\n" {
		t.Fatalf("write-only append changed bytes: %q", raw)
	}
	if err := os.WriteFile(path, []byte("torn"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if string(raw) != "torn\n" {
		t.Fatalf("explicit separator changed: %q", raw)
	}
}

func TestWriteAtomicTestFaultSeam(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "blocked.toml")
	bad := filepath.Join(dir, "blocked.toml")
	if err := WriteAtomic(bad, []byte("x"), 0o644); err == nil {
		t.Fatal("seam did not fail the exact basename")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("failed write left files: %v", ents)
	}
	ok := filepath.Join(dir, "other.toml")
	if err := WriteAtomic(ok, []byte("x"), 0o644); err != nil {
		t.Fatalf("other basename affected: %v", err)
	}
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "")
	if err := WriteAtomic(bad, []byte("x"), 0o644); err != nil {
		t.Fatalf("unset seam affected writes: %v", err)
	}
}
