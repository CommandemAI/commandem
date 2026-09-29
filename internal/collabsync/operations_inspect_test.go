package collabsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectOperationsStateNeverCreatesOrRewritesState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "operations.json")
	store := NewOperationsStore(path, nil)
	state, report, err := InspectOperationsState(store)
	if err != nil || !report.Missing || state.SchemaVersion != OperationsStoreSchemaVersion {
		t.Fatalf("missing inspection state=%#v report=%#v err=%v", state, report, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("missing inspection created parent or lock: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{not-json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, report, err := InspectOperationsState(store); err == nil || report.Cause != "invalid JSON" {
		t.Fatalf("corrupt inspection report=%#v err=%v", report, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatalf("inspection changed corrupt bytes err=%v", err)
	}
	if _, err := os.Stat(path + ".lck"); !os.IsNotExist(err) {
		t.Fatalf("inspection created lock file: %v", err)
	}
}
