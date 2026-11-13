package verifier

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// fatalFS fails the test on any file operation, so a missing guard cannot
// touch the owner's real directory while the test is red.
type fatalFS struct{ t *testing.T }

func (f fatalFS) MkdirAll(p string, _ os.FileMode) error {
	f.t.Helper()
	f.t.Fatalf("MkdirAll(%s) reached the filesystem", p)
	return nil
}
func (f fatalFS) WriteFile(p string, _ []byte, _ os.FileMode) error {
	f.t.Helper()
	f.t.Fatalf("WriteFile(%s) reached the filesystem", p)
	return nil
}

func realSupportDir(t *testing.T) string {
	t.Helper()
	home := os.Getenv("HOME")
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "commandem")
	case "linux":
		if x := os.Getenv("XDG_DATA_HOME"); x != "" {
			return filepath.Join(x, "commandem")
		}
		return filepath.Join(home, ".local", "share", "commandem")
	}
	t.Skip("real support dir is not derivable on " + runtime.GOOS)
	return ""
}

func TestEvidenceRefusesRealSupportDirInTests(t *testing.T) {
	store := NewDirEvidence(filepath.Join(realSupportDir(t), "verify"), fatalFS{t})
	_, err := store.Put("cr-0123456789abcdef", "base.txt", []byte("x"))
	if !errors.Is(err, support.ErrTestWritesRealSupportDir) {
		t.Fatalf("Put under the real support dir returned %v, want ErrTestWritesRealSupportDir", err)
	}
}

// memStore is an in-memory EvidenceStore.
type memStore struct {
	mu    sync.Mutex
	files map[string][]byte
	fail  error
}

func (m *memStore) Put(id, name string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return "", m.fail
	}
	if m.files == nil {
		m.files = map[string][]byte{}
	}
	m.files[id+"/"+name] = append([]byte(nil), data...)
	return sha(string(data)), nil
}

func TestEvidenceSaveFailureIsCouldNotRun(t *testing.T) {
	b := commandCase(withFeature(t), hasFeature, true)
	b.Deps.Evidence = &memStore{fail: errors.New("disk full")}
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != CouldNotRun {
		t.Fatalf("outcome = %s (%s), want could_not_run: an attempt whose evidence is lost cannot read verified", rec.Outcome, rec.Reason)
	}
	if !strings.Contains(rec.Reason, "evidence") || !strings.Contains(rec.Cause, "disk full") {
		t.Fatalf("reason %q / cause %q must name the evidence failure", rec.Reason, rec.Cause)
	}
	if rec.Evidence.Kept {
		t.Fatal("evidence reported as kept after a failed save")
	}
}

func TestEvidenceIsKeptAndDescribed(t *testing.T) {
	b := commandCase(withFeature(t), hasFeature, true)
	m := &memStore{}
	b.Deps.Evidence = m
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != Verified {
		t.Fatalf("outcome = %s (%s)", rec.Outcome, rec.Reason)
	}
	if !rec.Evidence.Kept || len(rec.Evidence.Files) != 2 || rec.Evidence.Dir != "verify/"+rec.ID+"/" {
		t.Fatalf("evidence = %+v", rec.Evidence)
	}
	for _, ef := range rec.Evidence.Files {
		if _, ok := m.files[rec.ID+"/"+ef.Name]; !ok || ef.SHA256 == "" {
			t.Fatalf("evidence file %+v not stored", ef)
		}
	}
}

// TestExcerptsAreRedacted: a credential in a check's output reaches neither
// the record, the journal payload, nor the evidence files.
func TestExcerptsAreRedacted(t *testing.T) {
	const key = "AKIAIOSFODNN7EXAMPLE"
	b := commandCase(withFeature(t), "echo "+key+"; "+hasFeature, true)
	m := &memStore{}
	b.Deps.Evidence = m
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != Verified {
		t.Fatalf("outcome = %s (%s)", rec.Outcome, rec.Reason)
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), key) {
		t.Fatal("the record carries the credential")
	}
	if len(m.files) == 0 {
		t.Fatal("no evidence was stored, so the evidence path was not exercised")
	}
	for name, data := range m.files {
		if strings.Contains(string(data), key) {
			t.Fatalf("evidence file %s carries the credential", name)
		}
	}
	redacted := false
	for _, a := range rec.Arms {
		if strings.Contains(a.Excerpt, "[redacted") {
			redacted = true
		}
	}
	if !redacted {
		t.Fatal("excerpt shows no redaction marker; the credential vanished some other way")
	}
	for _, ef := range rec.Evidence.Files {
		if !ef.Redacted {
			t.Fatalf("evidence file %s must say it was redacted", ef.Name)
		}
	}
}

// A real DirEvidence in a temp dir: 0600 files, redacted, hash matches.
func TestDirEvidenceWritesRedactedPrivateFiles(t *testing.T) {
	root := t.TempDir()
	store := NewDirEvidence(root, nil)
	sum, err := store.Put("cr-0123456789abcdef", "base.txt", []byte("hello AKIAIOSFODNN7EXAMPLE"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "cr-0123456789abcdef", "base.txt")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "AKIA") || sum != sha(string(data)) {
		t.Fatalf("stored %q sum %s", data, sum)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", st.Mode().Perm())
	}
	for _, bad := range [][2]string{{"../x", "a.txt"}, {"cr-0123456789abcdef", "../a"}, {"cr-0123456789abcdef", "a/b"}, {"", "a"}} {
		if _, err := store.Put(bad[0], bad[1], []byte("x")); err == nil {
			t.Fatalf("Put(%q, %q) must refuse a path-shaped id or name", bad[0], bad[1])
		}
	}
}
