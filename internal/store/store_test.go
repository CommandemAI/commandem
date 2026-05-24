package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	// Parent dir got created with the documented 0o755.
	st, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o755 {
		t.Errorf("parent perm = %v, want 0o755 (umask may affect; non-fatal)", perm)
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
