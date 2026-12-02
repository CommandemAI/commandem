package share

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/asknote"
	"github.com/CommandemAI/commandem/internal/loadout"
)

const tmplBody = `name = "probe"
description = "A probe squadron"

[caps]
max_turns = 5

[[worker]]
project = "{{repo}}"
account = "work-account"
task = "Read /Users/fixture/Code/secret-project/notes.md and report."

[params]
repo = { required = true, description = "project" }
`

func TestSanitizeTemplateStripsAccountAndPath(t *testing.T) {
	body, stripped, err := SanitizeTemplate([]byte(tmplBody))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "work-account") || strings.Contains(body, "/Users/fixture") {
		t.Fatalf("account or path survived:\n%s", body)
	}
	if !strings.Contains(body, "<path>") {
		t.Fatalf("path not replaced by a marker:\n%s", body)
	}
	joined := strings.Join(stripped, "|")
	if !strings.Contains(joined, "removed worker[0].account") || !strings.Contains(joined, "absolute path") {
		t.Fatalf("strip report incomplete: %v", stripped)
	}
}

func TestSanitizeTemplateUntouchedKeepsBytes(t *testing.T) {
	src := "name = \"plain\"\n\n[caps]\nmax_turns = 3\n\n[[worker]]\nproject = \"a\"\ntask = '''line one\nline two'''\n"
	body, stripped, err := SanitizeTemplate([]byte(src))
	if err != nil || len(stripped) != 0 || body != src {
		t.Fatalf("want identical bytes, got %q %v %v", body, stripped, err)
	}
}

func TestSecretHitsDoNotEchoTheValue(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	hits := SecretHits("task = \"use " + token + " to push\"")
	if len(hits) == 0 {
		t.Fatal("planted token was not found")
	}
	if strings.Contains(strings.Join(hits, " "), token) {
		t.Fatal("hit report echoes the secret")
	}
}

func goodLoadout() loadout.Loadout {
	return loadout.Loadout{ID: "x1", Name: "reviewer", Agent: "claude", Model: "sonnet", Account: "personal",
		Ask: &asknote.AskNote{When: "audits", NeverAsk: []string{"write code in /Users/me/proj"}}}
}

func TestSanitizeLoadout(t *testing.T) {
	body, stripped, err := SanitizeLoadout(goodLoadout())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "personal") || strings.Contains(body, "/Users/me") || strings.Contains(body, `"x1"`) {
		t.Fatalf("not stripped:\n%s", body)
	}
	if len(stripped) < 2 {
		t.Fatalf("report: %v", stripped)
	}
}

func fileWith(t *testing.T, mutate func(*File)) File {
	t.Helper()
	tb, _, err := SanitizeTemplate([]byte(tmplBody))
	if err != nil {
		t.Fatal(err)
	}
	lb, _, _ := SanitizeLoadout(goodLoadout())
	def := agentdef.New("Probe def")
	def.Delegation = &asknote.AskNote{When: "reviews"}
	enc, err := agentdef.Encode(def, agentdef.FormatTOML)
	if err != nil {
		t.Fatal(err)
	}
	f := NewFile("test", time.Unix(0, 0))
	f.Templates = []Item{{Name: "probe", Version: 1, SHA256: Sum(tb), Body: tb}}
	f.Definitions = []Item{{Name: def.Slug, SHA256: Sum(string(enc)), Body: string(enc)}}
	f.Loadouts = []Item{{Name: "reviewer", SHA256: Sum(lb), Body: lb}}
	if mutate != nil {
		mutate(&f)
	}
	return f
}

func TestRoundTripAllFormats(t *testing.T) {
	for _, format := range []agentdef.Format{agentdef.FormatTOML, agentdef.FormatYAML, agentdef.FormatJSON} {
		f := fileWith(t, nil)
		raw, err := Encode(f, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		back, err := Decode(raw, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		ok, bad := Validate(back)
		if len(bad) != 0 || len(ok) != 3 {
			t.Fatalf("%s: ok=%d bad=%v", format, len(ok), bad)
		}
	}
}

func TestNewerVersionRefused(t *testing.T) {
	f := fileWith(t, func(f *File) { f.Version = 2 })
	raw, err := Encode(f, agentdef.FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(raw, agentdef.FormatJSON); err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("want newer-version refusal, got %v", err)
	}
}

func TestUnknownItemListRefused(t *testing.T) {
	raw := []byte(`{"schema":"commandem.share","version":1,"pools":[{"name":"x"}]}`)
	if _, err := Decode(raw, agentdef.FormatJSON); err == nil || !strings.Contains(err.Error(), "pools") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateNamesEveryBadItem(t *testing.T) {
	f := fileWith(t, func(f *File) {
		f.Templates[0].Body = strings.Replace(f.Templates[0].Body, "max_turns = 5", "max_turns = 6", 1) // sha now stale
		bad := "name = \"broken\"\n[caps]\nmax_turns = \"lots\"\n"
		f.Templates = append(f.Templates, Item{Name: "broken", SHA256: Sum(bad), Body: bad})
		f.Loadouts[0].Body = strings.Replace(f.Loadouts[0].Body, `"claude"`, `""`, 1)
		f.Loadouts[0].SHA256 = Sum(f.Loadouts[0].Body)
	})
	_, bad := Validate(f)
	var got []string
	for _, p := range bad {
		got = append(got, p.String())
	}
	text := strings.Join(got, "\n")
	for _, want := range []string{`template "probe": sha256`, `template "broken"`, `loadout "reviewer": agent is required`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestValidateRefusesCredentialAndBadAskNote(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	f := fileWith(t, func(f *File) {
		b := strings.Replace(f.Templates[0].Body, "report.", "report with "+token+".", 1)
		f.Templates[0].Body, f.Templates[0].SHA256 = b, Sum(b)
		l := loadout.Loadout{Name: "reviewer", Agent: "claude", Ask: &asknote.AskNote{When: ""}}
		lb, _, _ := SanitizeLoadout(l)
		f.Loadouts[0].Body, f.Loadouts[0].SHA256 = lb, Sum(lb)
	})
	_, bad := Validate(f)
	text := ""
	for _, p := range bad {
		text += p.String() + "\n"
	}
	if !strings.Contains(text, "credential") || strings.Contains(text, token) {
		t.Fatalf("credential not refused safely:\n%s", text)
	}
	if !strings.Contains(text, "ask note") {
		t.Fatalf("ask note not validated:\n%s", text)
	}
}

func TestDelegationNoteValidatedOnDefinitions(t *testing.T) {
	f := fileWith(t, func(f *File) {
		b := strings.Replace(f.Definitions[0].Body, "when = \"reviews\"", "when = \""+strings.Repeat("w", 300)+"\"", 1)
		f.Definitions[0].Body, f.Definitions[0].SHA256 = b, Sum(b)
	})
	_, bad := Validate(f)
	if len(bad) != 1 || bad[0].Kind != KindDefinition {
		t.Fatalf("over-long delegation note not refused: %v", bad)
	}
}

func TestInboxRoundTripAndReplace(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	path := InboxPath()
	in, err := ReadInbox(path)
	if err != nil || len(in.Loadouts) != 0 {
		t.Fatal(err)
	}
	in.Add(InboxEntry{Loadout: loadout.Loadout{Name: "a", Agent: "claude"}})
	in.Add(InboxEntry{Loadout: loadout.Loadout{Name: "A", Agent: "codex"}})
	if err := WriteInbox(path, in); err != nil {
		t.Fatal(err)
	}
	back, err := ReadInbox(path)
	if err != nil || len(back.Loadouts) != 1 || back.Loadouts[0].Agent != "codex" || !back.Waiting("a") {
		t.Fatalf("%+v %v", back, err)
	}
}
