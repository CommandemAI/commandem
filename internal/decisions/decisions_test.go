package decisions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func newPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), FileName)
}

func ptr(i int) *int { return &i }

func sample() Decision {
	return Decision{
		Source: "chat_option", Shell: "macos", Project: "Commandem",
		Question: "Which fix?", Options: []string{"Fix both", "Fix one"},
		Recommended: ptr(0), Chosen: []int{1},
	}
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestRecordWritesOneRowWithSchemaAndMode(t *testing.T) {
	p := newPath(t)
	got, wrote, err := RecordTo(p, sample(), t0)
	if err != nil || !wrote {
		t.Fatalf("record: wrote=%v err=%v", wrote, err)
	}
	if got.V != 1 || !strings.HasPrefix(got.ID, "d-") || len(got.ID) != 10 || got.TS != t0.Format(time.RFC3339) {
		t.Fatalf("stamp: %+v", got)
	}
	if !got.OverrodeRecommendation {
		t.Fatalf("chose 1 over recommended 0 must be an override: %+v", got)
	}
	if ls := lines(t, p); len(ls) != 1 {
		t.Fatalf("want 1 row, got %d", len(ls))
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestRecommendedTakenIsNotOverride(t *testing.T) {
	d := sample()
	d.Chosen = []int{0}
	got, _, err := RecordTo(newPath(t), d, t0)
	if err != nil || got.OverrodeRecommendation {
		t.Fatalf("taking the recommendation: %+v %v", got, err)
	}
}

func TestValidation(t *testing.T) {
	cases := map[string]func(*Decision){
		"bad source":        func(d *Decision) { d.Source = "nope" },
		"bad shell":         func(d *Decision) { d.Shell = "tv" },
		"chosen range":      func(d *Decision) { d.Chosen = []int{5} },
		"negative chosen":   func(d *Decision) { d.Chosen = []int{-1} },
		"recommended range": func(d *Decision) { d.Recommended = ptr(9) },
		"no answer":         func(d *Decision) { d.Chosen = nil },
		"bad scope":         func(d *Decision) { d.Scope = "forever" },
	}
	for name, mut := range cases {
		p := newPath(t)
		d := sample()
		mut(&d)
		if _, wrote, err := RecordTo(p, d, t0); err == nil || wrote {
			t.Errorf("%s: want an error, got wrote=%v err=%v", name, wrote, err)
		}
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s: a refused row created the file", name)
		}
	}
}

func TestEditedTextAloneIsAnAnswer(t *testing.T) {
	d := sample()
	d.Chosen = nil
	d.EditedText = "Fix both, then push"
	if _, wrote, err := RecordTo(newPath(t), d, t0); err != nil || !wrote {
		t.Fatalf("edited-only answer: %v %v", wrote, err)
	}
}

func TestRedactionAndCaps(t *testing.T) {
	secret := "sk-ant-api03-" + strings.Repeat("a1B2c3D4", 6)
	home, _ := os.UserHomeDir()
	d := sample()
	d.Question = "Use " + secret + " in " + filepath.Join(home, "Code", "x") + " mail me@example.com " + strings.Repeat("q", 5000)
	d.Options = []string{strings.Repeat("o", 500), "b"}
	d.EditedText = "token " + secret
	p := newPath(t)
	got, _, err := RecordTo(p, d, t0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "me@example.com") {
		t.Fatalf("secret or email kept:\n%s", raw)
	}
	if home != "" && strings.Contains(string(raw), home) {
		t.Fatalf("home path kept")
	}
	if n := len([]rune(got.Question)); n > MaxQuestionRunes {
		t.Fatalf("question not capped: %d", n)
	}
	if n := len([]rune(got.Options[0])); n > MaxOptionRunes {
		t.Fatalf("option not capped: %d", n)
	}
}

func TestIncognitoWritesNothing(t *testing.T) {
	for _, tc := range []struct{ name, env, val, privacy string }{
		{"row privacy incognito", "", "", "incognito"},
		{"row privacy strict", "", "", "strict"},
		{"env privacy mode", "COMMANDEM_PRIVACY_MODE", "incognito", ""},
		{"env chat incognito", "COMMANDEM_CHAT_INCOGNITO", "1", ""},
		{"env incognito", "COMMANDEM_INCOGNITO", "1", ""},
		{"plugin", "COMMANDEM_PLUGIN", "1", ""},
	} {
		if tc.env != "" {
			t.Setenv(tc.env, tc.val)
		}
		p := newPath(t)
		d := sample()
		d.Privacy = tc.privacy
		_, wrote, err := RecordTo(p, d, t0)
		if err != nil || wrote {
			t.Errorf("%s: wrote=%v err=%v", tc.name, wrote, err)
		}
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s: file exists", tc.name)
		}
		if tc.env != "" {
			t.Setenv(tc.env, "")
		}
	}
}

func TestLoadSkipsCorruptCountsAndKeepsNewerSchemaOut(t *testing.T) {
	p := newPath(t)
	RecordTo(p, sample(), t0)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("{not json\n")
	f.WriteString(`{"schema_version":9,"id":"d-future01","source":"chat_option","shell":"cli"}` + "\n")
	f.Close()
	rows, skipped, err := Load(p)
	if err != nil || len(rows) != 1 || skipped != 2 {
		t.Fatalf("rows=%d skipped=%d err=%v", len(rows), skipped, err)
	}
	if rows, sk, err := Load(filepath.Join(t.TempDir(), "none")); err != nil || rows != nil || sk != 0 {
		t.Fatalf("missing file: %v %v %v", rows, sk, err)
	}
}

func TestForgetByIDSinceAllKeepsUnknownLines(t *testing.T) {
	p := newPath(t)
	a, _, _ := RecordTo(p, sample(), t0)
	b, _, _ := RecordTo(p, sample(), t0.Add(48*time.Hour))
	future := `{"schema_version":9,"id":"d-future01","source":"chat_option","shell":"cli"}`
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(future + "\n")
	f.Close()

	n, err := Forget(p, ForgetSpec{ID: a.ID})
	if err != nil || n != 1 {
		t.Fatalf("forget id: n=%d err=%v", n, err)
	}
	raw, _ := os.ReadFile(p)
	if bytes.Contains(raw, []byte(a.ID)) || !bytes.Contains(raw, []byte(b.ID)) || !bytes.Contains(raw, []byte(future)) {
		t.Fatalf("wrong rows kept:\n%s", raw)
	}
	n, err = Forget(p, ForgetSpec{Since: t0.Add(24 * time.Hour)})
	if err != nil || n != 1 {
		t.Fatalf("forget since: n=%d err=%v", n, err)
	}
	if raw, _ = os.ReadFile(p); !bytes.Contains(raw, []byte(future)) {
		t.Fatal("since-forget dropped an unreadable newer-schema row")
	}
	n, err = Forget(p, ForgetSpec{All: true})
	if err != nil || n != 0 {
		t.Fatalf("forget all after both readable rows are gone: n=%d err=%v", n, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != 0 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("after --all want an empty 0600 file: %v %v", fi, err)
	}
	if _, err := Forget(p, ForgetSpec{}); err == nil {
		t.Fatal("an empty spec must refuse")
	}
	if _, err := Forget(p, ForgetSpec{ID: "d-nonesuch"}); err == nil {
		t.Fatal("an unknown id must say so")
	}
}

func TestForgetQuarantinesCorruptLines(t *testing.T) {
	p := newPath(t)
	a, _, _ := RecordTo(p, sample(), t0)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("{garbage\n")
	f.Close()
	before, _ := os.ReadFile(p)
	if _, err := Forget(p, ForgetSpec{ID: a.ID}); err != nil {
		t.Fatal(err)
	}
	q, err := os.ReadFile(p + ".corrupt")
	if err != nil || !bytes.Equal(q, before) {
		t.Fatalf("original not quarantined: %v", err)
	}
}

func TestRowJSONShape(t *testing.T) {
	got, _, _ := RecordTo(newPath(t), sample(), t0)
	b, _ := json.Marshal(got)
	for _, k := range []string{`"schema_version":1`, `"id":"d-`, `"ts":`, `"source":"chat_option"`, `"shell":"macos"`, `"options":[`, `"recommended":0`, `"chosen":[1]`, `"overrode_recommendation":true`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("missing %s in %s", k, b)
		}
	}
}

// The closed sets here are the wire vocabulary; contract/vocab.json carries the
// same lists for the Swift, Kotlin and web shells.
func TestVocabMatchesContract(t *testing.T) {
	b, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Sources []string `json:"decision_sources"`
		Shells  []string `json:"decision_shells"`
		Scopes  []string `json:"decision_scopes"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string][2][]string{"sources": {Sources, v.Sources}, "shells": {Shells, v.Shells}, "scopes": {Scopes, v.Scopes}} {
		if strings.Join(pair[0], ",") != strings.Join(pair[1], ",") {
			t.Errorf("%s: code %v, vocab.json %v", name, pair[0], pair[1])
		}
	}
}
