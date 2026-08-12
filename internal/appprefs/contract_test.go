package appprefs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The menubar migrates these same keys in Swift (ProjectPrefs). Two
// implementations of one migration is exactly the shape that drifts, so both
// assert the same fixture: add a name-keyed pref on one side and forget the
// other, and a test fails instead of a user silently losing their pin.
func TestProjectNamePrefsMatchContract(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatalf("read contract/vocab.json: %v", err)
	}
	var v struct {
		Prefs struct {
			Domain     string   `json:"domain"`
			ListKeys   []string `json:"list_keys"`
			ScalarKeys []string `json:"scalar_keys"`
		} `json:"project_name_prefs"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("parse contract/vocab.json: %v", err)
	}
	if v.Prefs.Domain != Domain {
		t.Errorf("domain drift\n  go:      %q\n  fixture: %q", Domain, v.Prefs.Domain)
	}
	if !reflect.DeepEqual(ListKeys, v.Prefs.ListKeys) {
		t.Errorf("list key drift\n  go:      %v\n  fixture: %v", ListKeys, v.Prefs.ListKeys)
	}
	if !reflect.DeepEqual(ScalarKeys, v.Prefs.ScalarKeys) {
		t.Errorf("scalar key drift\n  go:      %v\n  fixture: %v", ScalarKeys, v.Prefs.ScalarKeys)
	}
}

// A rename must never fail because the app has never run, the domain is
// absent, or the platform has no `defaults`. It rides on a registry rename
// that already succeeded.
func TestRenameIsBestEffortAndNeverPanics(t *testing.T) {
	if got := RenameProject("same", "same"); got != nil {
		t.Errorf("no-op rename touched keys: %v", got)
	}
	if got := RenameProject("", "x"); got != nil {
		t.Errorf("empty old name touched keys: %v", got)
	}
	_ = RenameProject("commandem-no-such-project-xyz", "commandem-other-xyz")
}
