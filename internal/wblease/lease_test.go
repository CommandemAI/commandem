package wblease

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func fixture(slot, member string) Lease {
	return Lease{
		SchemaVersion: SchemaVersion, Slot: slot, BaseProject: "Fixture",
		Owner: Owner{Agent: "codex", Account: "test-account", ParentSession: "shared-session", MemberID: member},
		Task:  "Run isolated checks", Mission: "m-00000001", Squadron: "sq-00000001",
		TakenAt: "2026-11-26T18:00:00Z", UpdatedAt: "2026-11-26T18:01:00Z",
	}
}

func TestLeaseGoldenAndCaps(t *testing.T) {
	lease := fixture("codex-1", "validate")
	data, err := json.MarshalIndent(lease, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "schema_version": 1,
  "slot": "codex-1",
  "base_project": "Fixture",
  "owner": {
    "agent": "codex",
    "account": "test-account",
    "parent_session": "shared-session",
    "member_id": "validate"
  },
  "task": "Run isolated checks",
  "mission": "m-00000001",
  "squadron": "sq-00000001",
  "taken_at": "2026-11-26T18:00:00Z",
  "updated_at": "2026-11-26T18:01:00Z"
}`
	if string(data) != want {
		t.Fatalf("lease JSON = %s", data)
	}
	if err := lease.Validate(); err != nil {
		t.Fatal(err)
	}
	lease.Task = strings.Repeat("a", 201)
	if err := lease.Validate(); err == nil || !strings.Contains(err.Error(), "task") {
		t.Fatalf("long task error = %v, want field name", err)
	}
	lease.Task = strings.Repeat("é", 200)
	if err := lease.Validate(); err != nil {
		t.Fatalf("200-character task: %v", err)
	}
	lease.Task = "multiple\nlines"
	if err := lease.Validate(); err == nil || !strings.Contains(err.Error(), "task") {
		t.Fatalf("multiline task error = %v, want field name", err)
	}
}

func TestDistinctMembersOfOneParentAndOverwrite(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	first := fixture("codex-1", "validate")
	second := fixture("codex-2", "review")
	for _, lease := range []Lease{first, second} {
		if err := s.Write("fixture", lease); err != nil {
			t.Fatal(err)
		}
	}
	first.Owner.MemberID = "next-holder"
	if err := s.Write("fixture", first); err != nil {
		t.Fatal(err)
	}
	for _, want := range []Lease{first, second} {
		got, err := s.Read("fixture", want.BaseProject, want.Slot)
		if err != nil || got == nil || !reflect.DeepEqual(*got, want) {
			t.Fatalf("read %s = %+v, %v, want %+v", want.Slot, got, err, want)
		}
		info, err := os.Stat(filepath.Join(root, "fixture", want.Slot+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("lease mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestNewerSchemaAndCorruptIsolation(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "fixture")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := New(root)
	lease := fixture("codex-1", "owner")
	path := filepath.Join(dir, "codex-1.json")
	future := []byte(`{"schema_version":2,"future_field":"untouched"}`)
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("future file is refused and unchanged", func(t *testing.T) {
		if err := s.Write("fixture", lease); err == nil || !strings.Contains(err.Error(), "newer") {
			t.Errorf("future schema write = %v, want refusal", err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(future) {
			t.Fatalf("newer schema changed: %s, %v", got, err)
		}
	})
	t.Run("corrupt file is empty and quarantined", func(t *testing.T) {
		corrupt := []byte(`{"schema_version":1,`)
		if err := os.WriteFile(path, corrupt, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := s.Read("fixture", lease.BaseProject, lease.Slot)
		if err != nil || got != nil {
			t.Fatalf("corrupt read = %+v, %v, want empty", got, err)
		}
		quarantined, err := os.ReadFile(path + ".corrupt")
		if err != nil || string(quarantined) != string(corrupt) {
			t.Fatalf("quarantine = %q, %v", quarantined, err)
		}
	})
}

func TestStoreRefusesSlotSlugCollision(t *testing.T) {
	s := New(t.TempDir())
	lease := fixture("codex-1", "owner")
	if err := s.Write("fixture", lease); err != nil {
		t.Fatal(err)
	}
	other := lease
	other.BaseProject = "FIXTURE"
	if got, err := s.Read("fixture", other.BaseProject, lease.Slot); err == nil || got != nil {
		t.Fatalf("colliding project read = %+v, %v, want refusal", got, err)
	}
	if err := s.Write("fixture", other); err == nil {
		t.Fatal("colliding project replaced a slot")
	}
}

func TestStoreRefusesSymlinkSlot(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "fixture")
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("leave me alone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "codex-1.json")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a symlink in this Windows test environment: %v", err)
		}
		t.Fatal(err)
	}
	s := New(root)
	if _, err := s.Read("fixture", "Fixture", "codex-1"); err == nil {
		t.Fatal("read accepted a symlinked slot")
	}
	if err := s.Write("fixture", fixture("codex-1", "owner")); err == nil {
		t.Fatal("write accepted a symlinked slot")
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "leave me alone" {
		t.Fatalf("symlink target = %q, %v, want unchanged", got, err)
	}
}
