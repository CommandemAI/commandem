package loadout

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingIsEmpty(t *testing.T) {
	f, err := LoadFrom(filepath.Join(t.TempDir(), FileName))
	if err != nil || len(f.Loadouts) != 0 {
		t.Fatalf("missing: %v %v", f, err)
	}
}

func TestLoadCorruptQuarantines(t *testing.T) {
	p := write(t, "{not json")
	f, err := LoadFrom(p)
	if err != nil || len(f.Loadouts) != 0 {
		t.Fatalf("corrupt: %v %v", f, err)
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatalf("expected quarantine: %v", err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("corrupt file left in place")
	}
}

func TestLoadNewerSchemaRefused(t *testing.T) {
	p := write(t, `{"schema_version":99,"loadouts":[]}`)
	if _, err := LoadFrom(p); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("newer-schema file must be left untouched")
	}
}

func TestResolveByIDThenName(t *testing.T) {
	f := File{Loadouts: []Loadout{{ID: "a", Name: "Fast"}, {ID: "b", Name: "Dup"}, {ID: "c", Name: "dup"}}}
	if l, err := f.Resolve("a"); err != nil || l.Name != "Fast" {
		t.Fatal(l, err)
	}
	if l, err := f.Resolve("fast"); err != nil || l.ID != "a" {
		t.Fatal(l, err)
	}
	if _, err := f.Resolve("nope"); err == nil {
		t.Fatal("unknown must fail")
	}
	if _, err := f.Resolve("Dup"); err == nil {
		t.Fatal("ambiguous must fail")
	}
}

func TestSettingsInheritDefault(t *testing.T) {
	s := Loadout{Agent: "codex", Model: "default", Effort: "medium", Account: "default"}.Settings()
	if s.Agent != "codex" || s.Model != "" || s.Effort != "medium" || s.Account != "" {
		t.Fatalf("%+v", s)
	}
}

func TestModeNeverLifts(t *testing.T) {
	for _, m := range []string{"bypassPermissions", "acceptEdits", ""} {
		r, err := ResolveMode(m)
		if err != nil || r.ReadOnly {
			t.Fatalf("%q: %+v %v", m, r, err)
		}
	}
	for _, m := range []string{"plan", "default"} {
		r, err := ResolveMode(m)
		if err != nil || !r.ReadOnly {
			t.Fatalf("%q must be read-only: %+v %v", m, r, err)
		}
	}
	if _, err := ResolveMode("dontAsk-everything"); err == nil {
		t.Fatal("unknown mode must be refused")
	}
}

func TestPrivacyRefusesNonStandard(t *testing.T) {
	if err := (Loadout{Name: "x", PrivacyMode: "strict"}).CheckPrivacy(); err == nil {
		t.Fatal("strict must be refused")
	}
	if err := (Loadout{PrivacyMode: "standard"}).CheckPrivacy(); err != nil {
		t.Fatal(err)
	}
}
