package loadout

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

func TestLoadCorruptIsRefusedAndLeftUntouched(t *testing.T) {
	p := write(t, "{not json")
	if _, err := LoadFrom(p); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("corrupt must be reported unreadable: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("a read must never move the app's file")
	}
	if _, err := os.Stat(p + ".corrupt"); err == nil {
		t.Fatal("a read must never quarantine")
	}
}

func TestLoadRefusesSymlinkAndOversize(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.json")
	os.WriteFile(target, []byte(`{"schema_version":1,"loadouts":[]}`), 0o600)
	link := filepath.Join(dir, FileName)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(link); err == nil {
		t.Fatal("symlink must be refused")
	}
	big := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(big, []byte(`{"schema_version":1,"loadouts":[],"pad":"`+strings.Repeat("x", MaxFileBytes)+`"}`), 0o600)
	if _, err := LoadFrom(big); err == nil {
		t.Fatal("oversize must be refused")
	}
}

func TestResolveDuplicateIDRefused(t *testing.T) {
	f := File{Loadouts: []Loadout{{ID: "same", Name: "A"}, {ID: "same", Name: "B"}}}
	if _, err := f.Resolve("same"); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatal(err)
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

func TestAskNoteRoundTripAndOldFileUnchanged(t *testing.T) {
	p := write(t, `{"schema_version":1,"loadouts":[
	 {"id":"a","name":"A","agent":"claude","ask":{"when":"audits","ask_for":["a diff review"],"never_ask":["write code"]}},
	 {"id":"b","name":"B","agent":"codex"}]}`)
	f, err := LoadFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.Resolve("a")
	if a.Ask == nil || a.Ask.When != "audits" || a.Ask.NeverAsk[0] != "write code" || a.AskInvalid != "" {
		t.Fatalf("note not read: %+v", a)
	}
	b, _ := f.Resolve("b")
	if b.Ask != nil || b.AskInvalid != "" {
		t.Fatalf("a Loadout without a note must have none: %+v", b)
	}
	out, _ := json.Marshal(b)
	if strings.Contains(string(out), "ask") {
		t.Fatalf("no note must encode without the key: %s", out)
	}
}

func TestAskNoteOverCapIsDroppedWithReasonAndLoadoutStillResolves(t *testing.T) {
	long := strings.Repeat("w", 201)
	p := write(t, `{"schema_version":1,"loadouts":[{"id":"a","name":"A","agent":"claude","ask":{"when":"`+long+`"}}]}`)
	f, err := LoadFrom(p)
	if err != nil {
		t.Fatalf("a bad note must not make the file unreadable: %v", err)
	}
	a, err := f.Resolve("a")
	if err != nil || a.Ask != nil || !strings.Contains(a.AskInvalid, "when exceeds 200") {
		t.Fatalf("want dropped note with reason, got %+v %v", a, err)
	}
}
