package designtokens

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// These receiving tests use the existing JSON loader and generators. They
// compile before a Provider field exists; missing data is semantic RED, not a
// missing-type error. No candidate hex choice is encoded in the assertions.
func providerDocument(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(tokensPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func providerFixture() map[string]any {
	return map[string]any{
		"claude":      map[string]any{"light": "123456", "dark": "ABCDEF"},
		"codex":       map[string]any{"light": "555555", "dark": "BBBBBB"},
		"gemini":      map[string]any{"light": "234567", "dark": "BCDEF0"},
		"antigravity": map[string]any{"light": "456789", "dark": "DEF012"},
		"copilot":     map[string]any{"light": "56789A", "dark": "EF0123"},
		"other":       map[string]any{"light": "345678", "dark": "CDEF01"},
	}
}

func providerFixturePath(t *testing.T, providers map[string]any) string {
	t.Helper()
	doc := providerDocument(t)
	if providers == nil {
		delete(doc, "provider")
	} else {
		doc["provider"] = providers
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProviderIdentityTableIsFiniteAndKeepsUnchangedSeeds(t *testing.T) {
	raw, ok := providerDocument(t)["provider"].(map[string]any)
	if !ok {
		t.Fatal("provider identity seed section is absent from the canonical tokens.json")
	}
	got := make([]string, 0, len(raw))
	for id := range raw {
		got = append(got, id)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"antigravity", "claude", "codex", "copilot", "gemini", "other"}) {
		t.Fatalf("provider identities = %v, want exactly claude/codex/gemini/antigravity/copilot/other", got)
	}
	for id, value := range raw {
		pair, ok := value.(map[string]any)
		if !ok {
			t.Errorf("provider %q is not a light/dark pair", id)
			continue
		}
		for _, appearance := range []string{"light", "dark"} {
			hex, ok := pair[appearance].(string)
			if !ok || len(hex) != 6 {
				t.Errorf("provider %s %s has no finite six-digit seed", id, appearance)
				continue
			}
			n, err := strconv.ParseUint(hex, 16, 24)
			if err != nil {
				t.Errorf("provider %s %s invalid: %v", id, appearance, err)
				continue
			}
			if id == "claude" && !((n>>16) > ((n>>8)&255) && ((n>>8)&255) > (n&255)) {
				t.Errorf("Claude %s must be warm orange, got %s", appearance, hex)
			}
		}
	}
	for id, pairs := range map[string]map[string]string{
		"gemini": {"light": "4285F4", "dark": "4285F4"},
		"other":  {"light": "A6A49E", "dark": "6B6963"},
	} {
		pair, ok := raw[id].(map[string]any)
		if !ok {
			continue
		}
		for appearance, want := range pairs {
			if pair[appearance] != want {
				t.Errorf("provider %s %s seed differs from the owner-selected pair: %v, want %s", id, appearance, pair[appearance], want)
			}
		}
	}
}

func TestProviderIdentityLoaderRefusesMissingExtraAndInvalidSeeds(t *testing.T) {
	// The same current loader must first accept a well-formed fixture.
	if _, err := Load(providerFixturePath(t, providerFixture())); err != nil {
		t.Fatalf("healthy provider fixture: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(map[string]any) map[string]any
	}{
		{"missing_section", func(map[string]any) map[string]any { return nil }},
		{"missing_id", func(p map[string]any) map[string]any { delete(p, "codex"); return p }},
		{"extra_id", func(p map[string]any) map[string]any { p["invented"] = p["other"]; return p }},
		{"missing_light", func(p map[string]any) map[string]any { delete(p["claude"].(map[string]any), "light"); return p }},
		{"invalid_dark", func(p map[string]any) map[string]any { p["claude"].(map[string]any)["dark"] = "NOTHEX"; return p }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(providerFixturePath(t, c.mutate(providerFixture())))
			if err == nil {
				t.Fatal("loader accepted an invalid provider identity table")
			}
			if !strings.Contains(strings.ToLower(err.Error()), "provider") {
				t.Fatalf("refusal does not identify provider tokens: %v", err)
			}
		})
	}
}

func TestProviderIdentityGeneratorsEmitEveryPairFromTheOneSource(t *testing.T) {
	fixture := providerFixture()
	ts, err := Load(providerFixturePath(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range artifacts() {
		t.Run(a.name, func(t *testing.T) {
			generated := strings.ToLower(string(a.generate(ts)))
			for id, value := range fixture {
				if !strings.Contains(generated, id) {
					t.Errorf("%s missing provider id %s", a.name, id)
				}
				for _, appearance := range []string{"light", "dark"} {
					seed := value.(map[string]any)[appearance].(string)
					if !strings.Contains(generated, strings.ToLower(seed)) {
						t.Errorf("%s missing source %s %s seed %s", a.name, id, appearance, seed)
					}
				}
			}
		})
	}
}

func TestProviderIdentityConsumersHaveNoPrivateHueCopies(t *testing.T) {
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("../..", rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	transcript := read("menubar/Sources/CommandemMenuBar/ChatTranscriptPalette.swift")
	provider := read("menubar/Sources/CommandemMenuBar/ProviderIdentityPalette.swift")
	usage := read("menubar/Sources/CommandemMenuBar/UsageDashboard.swift")
	graph := read("menubar/Sources/CommandemMenuBar/SessionGraphView.swift")
	for _, literal := range []string{"3987E5", "2A78D6", "D95926", "EB6834", "199E70", "1BAF7A"} {
		for name, source := range map[string]string{"TranscriptPalette": transcript, "UsagePalette": usage} {
			if strings.Contains(strings.ToUpper(source), literal) {
				t.Errorf("%s retains private provider seed %s", name, literal)
			}
		}
	}
	if !strings.Contains(provider, "DesignTokens.Provider.") || !strings.Contains(provider, "DesignTokens.ProviderGradient.") {
		t.Error("shared provider adapter does not consume generated provider pairs and gradients")
	}
	if !strings.Contains(transcript, "ProviderIdentityPalette.solidSeed") {
		t.Error("transcript does not consume the shared generated provider adapter")
	}
	if !strings.Contains(usage, "ProviderIdentityPalette") {
		t.Error("Usage keeps a private provider palette instead of the shared adapter")
	}
	if !strings.Contains(graph, "ProviderIdentityPalette") {
		t.Error("SessionGraph keeps its private provider mapping")
	}
	if strings.Contains(graph, "case \"codex\": return .green") || strings.Contains(graph, "case \"gemini\": return .blue") {
		t.Error("SessionGraph retains the contradicted Codex-green/Gemini-blue switch")
	}

}
