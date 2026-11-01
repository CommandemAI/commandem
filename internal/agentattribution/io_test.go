//go:build darwin || linux

package agentattribution

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func ioPhysicalDir(t *testing.T) string {
	t.Helper()
	d, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return d
}
func ioStore(t *testing.T, dir string, scope Scope) *FileStore {
	t.Helper()
	s, e := NewFileStore([]SettingsTarget{{Agent: Claude, Scope: scope, Directory: dir}})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := s.Close(); e != nil {
			t.Error(e)
		}
	})
	return s
}
func ioPlan(t *testing.T, s *FileStore, scope Scope) PlanResult {
	t.Helper()
	id, ok := s.Location(Claude, scope)
	if !ok {
		t.Fatal("missing selected location")
	}
	snap, e := s.Read(context.Background(), id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth})
	if e != nil {
		t.Fatal(e)
	}
	obs := NewObservation(Claude, scope, Installed, ParseVersion([]byte("2.1.281")), snap)
	req := ApplyRequest{Agent: Claude, Scope: scope, AgentExplicit: true, ScopeExplicit: true, Project: "fixture", ProjectExact: true}
	plan, e := NewService().Plan(context.Background(), req, obs)
	if e != nil {
		t.Fatal(e)
	}
	return plan
}
func TestFileStoreFixedNames(t *testing.T) {
	for _, scope := range []Scope{User, Project, ProjectLocal} {
		t.Run(string(scope), func(t *testing.T) {
			d := ioPhysicalDir(t)
			name := "settings.json"
			if scope == ProjectLocal {
				name = "settings.local.json"
			}
			raw := []byte(`{"attribution":{"commit":"","pr":""},"opaque":"SYNTHETIC"}`)
			if e := os.WriteFile(filepath.Join(d, name), raw, 0600); e != nil {
				t.Fatal(e)
			}
			s := ioStore(t, d, scope)
			id, _ := s.Location(Claude, scope)
			snap, e := s.Read(context.Background(), id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth})
			if e != nil || snap.state != FilePresent || !bytes.Equal(snap.document, raw) {
				t.Fatalf("read fixed leaf: %v", e)
			}
			snap.document[0] = '!'
			snap2, e := s.Read(context.Background(), id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth})
			if e != nil || !bytes.Equal(snap2.document, raw) {
				t.Fatal("caller mutated private snapshot")
			}
		})
	}
}
func TestFileStoreApplyPreservesBytesModeAndNoop(t *testing.T) {
	d := ioPhysicalDir(t)
	path := filepath.Join(d, "settings.json")
	raw := []byte("{\n  \"large\":900719925474099312345,\"attribution\":{\"commit\":\"custom\",\"pr\":\"\",\"sessionUrl\":false},\"opaque\": [1,2]\n}\n")
	if e := os.WriteFile(path, raw, 0644); e != nil {
		t.Fatal(e)
	}
	s := ioStore(t, d, User)
	p := ioPlan(t, s, User)
	out, e := NewService().Apply(context.Background(), s, p)
	if e != nil || out.State != Applied {
		t.Fatalf("apply %s %v", out.State, e)
	}
	actual, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	expected := bytes.Replace(raw, []byte(`"commit":"custom"`), []byte(`"commit":""`), 1)
	if !bytes.Equal(actual, expected) {
		t.Fatal("unrelated raw JSON changed")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0644 {
		t.Fatal("mode changed")
	}
	count := 0
	s.testHook = func(string) error { count++; return nil }
	p = ioPlan(t, s, User)
	out, e = NewService().Apply(context.Background(), s, p)
	if e != nil || out.State != Unchanged || count != 0 {
		t.Fatalf("no-op staged: %s %v hooks%d", out.State, e, count)
	}
	again, _ := os.ReadFile(path)
	if !bytes.Equal(again, expected) {
		t.Fatal("no-op changed bytes")
	}
}
func TestFileStoreMissingLeafCreatesOnlyFixedLeaf(t *testing.T) {
	d := ioPhysicalDir(t)
	s := ioStore(t, d, User)
	p := ioPlan(t, s, User)
	out, e := NewService().Apply(context.Background(), s, p)
	if e != nil || out.State != Applied {
		t.Fatalf("create: %s %v", out.State, e)
	}
	info, e := os.Stat(filepath.Join(d, "settings.json"))
	if e != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("new file mode: %v", e)
	}
}
func TestFileStoreMissingParentNeverCreated(t *testing.T) {
	d := filepath.Join(ioPhysicalDir(t), "missing")
	_, e := NewFileStore([]SettingsTarget{{Agent: Claude, Scope: User, Directory: d}})
	if e == nil {
		t.Fatal("missing parent admitted")
	}
	if _, e = os.Lstat(d); !os.IsNotExist(e) {
		t.Fatal("parent created")
	}
}
func TestFileStoreRefusesUnsafeLeafKinds(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "hardlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			d := ioPhysicalDir(t)
			path := filepath.Join(d, "settings.json")
			outside := filepath.Join(ioPhysicalDir(t), "outside.json")
			sentinel := []byte(`{"sentinel":"untouched"}`)
			if e := os.WriteFile(outside, sentinel, 0600); e != nil {
				t.Fatal(e)
			}
			var e error
			switch kind {
			case "symlink":
				e = os.Symlink(outside, path)
			case "fifo":
				e = unix.Mkfifo(path, 0600)
			case "hardlink":
				e = os.Link(outside, path)
			case "directory":
				e = os.Mkdir(path, 0700)
			}
			if e != nil {
				t.Fatal(e)
			}
			s := ioStore(t, d, User)
			id, _ := s.Location(Claude, User)
			_, e = s.Read(context.Background(), id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth})
			if e == nil {
				t.Fatal("unsafe leaf read admitted")
			}
			got, _ := os.ReadFile(outside)
			if !bytes.Equal(got, sentinel) {
				t.Fatal("outside target changed")
			}
		})
	}
}
func TestFileStoreStaleContentRefuses(t *testing.T) {
	d := ioPhysicalDir(t)
	path := filepath.Join(d, "settings.json")
	if e := os.WriteFile(path, []byte(`{"a":1}`), 0600); e != nil {
		t.Fatal(e)
	}
	s := ioStore(t, d, User)
	p := ioPlan(t, s, User)
	updated := []byte(`{"a":2}`)
	if e := os.WriteFile(path, updated, 0600); e != nil {
		t.Fatal(e)
	}
	out, e := NewService().Apply(context.Background(), s, p)
	if e == nil || out.State != Refused || out.Reason != PreimageChanged {
		t.Fatalf("stale plan: %s %v", out.State, e)
	}
	actual, _ := os.ReadFile(path)
	if !bytes.Equal(actual, updated) {
		t.Fatal("newer edit overwritten")
	}
}
func TestFileStoreBoundsAndCancellation(t *testing.T) {
	d := ioPhysicalDir(t)
	if e := os.WriteFile(filepath.Join(d, "settings.json"), []byte(`{"abc":123}`), 0600); e != nil {
		t.Fatal(e)
	}
	s := ioStore(t, d, User)
	id, _ := s.Location(Claude, User)
	if _, e := s.Read(context.Background(), id, ReadLimits{MaxBytes: 2, MaxDepth: 64}); e == nil || e.Error() != string(LimitExceeded) {
		t.Fatalf("size bound: %v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := s.Read(ctx, id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: 64}); e == nil || e.Error() != string(Cancelled) {
		t.Fatalf("cancel: %v", e)
	}
}
