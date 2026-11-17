package designtokens

// Owner-selected provider seeds and additive fill data are received through the
// existing JSON loader and generators. Missing future fields are semantic RED,
// not missing-type/compiler errors. Gemini's solid seed is deliberately unpinned
// until the owner chooses between the two prepared candidates.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func OwnerProviderDocument(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(tokensPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func OwnerProviderWriteFixture(t *testing.T, doc map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func OwnerProviderGenericStops() []string {
	// Unique values, deliberately in neither lexical nor numeric order. They
	// cannot be supplied accidentally by the source's other token sections.
	return []string{"97531F", "13579B", "86420E", "2468AC"}
}

func OwnerProviderGradientFixture(t *testing.T) map[string]any {
	t.Helper()
	doc := OwnerProviderDocument(t)
	doc["providerGradient"] = map[string]any{"gemini": OwnerProviderGenericStops()}
	return doc
}

func OwnerProviderRequireStopOrder(t *testing.T, name string, output []byte, want []string) {
	t.Helper()
	text := strings.ToUpper(string(output))
	previous := -1
	for _, hex := range want {
		index := strings.Index(text, hex)
		if index < 0 {
			t.Errorf("%s generator dropped declared provider gradient stop %s", name, hex)
			continue
		}
		if index <= previous {
			t.Errorf("%s generator reordered provider gradient stops; want %q", name, want)
		}
		previous = index
	}
}

func TestOwnerProviderFixedIdentitySeeds(t *testing.T) {
	providers, ok := OwnerProviderDocument(t)["provider"].(map[string]any)
	if !ok {
		t.Fatal("canonical provider identity source is missing")
	}
	for id, want := range map[string]map[string]string{
		"claude":      {"light": "9F5034", "dark": "D89573"},
		"codex":       {"light": "10A37F", "dark": "10A37F"},
		"antigravity": {"light": "537FC4", "dark": "537FC4"},
		"copilot":     {"light": "8534F3", "dark": "8534F3"},
	} {
		t.Run(id, func(t *testing.T) {
			pair, ok := providers[id].(map[string]any)
			if !ok {
				t.Fatalf("owner-selected provider %s is missing from the canonical source", id)
			}
			for appearance, hex := range want {
				if pair[appearance] != hex {
					t.Errorf("provider %s %s seed = %v, want owner-selected %s", id, appearance, pair[appearance], hex)
				}
			}
		})
	}
}

func TestOwnerProviderCanonicalGeminiFillStopOrder(t *testing.T) {
	gradients, ok := OwnerProviderDocument(t)["providerGradient"].(map[string]any)
	if !ok {
		t.Fatal("canonical providerGradient fill source is missing")
	}
	got, ok := gradients["gemini"].([]any)
	if !ok {
		t.Fatalf("Gemini fill must declare ordered gradient stops, got %T", gradients["gemini"])
	}
	want := []any{"4285F4", "EA4335", "FBBC04", "34A853"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Gemini gradient stops = %v, want owner-selected order %v", got, want)
	}
}

func TestOwnerProviderGradientIsAdditiveForDocumentsWithoutFills(t *testing.T) {
	doc := OwnerProviderDocument(t)
	delete(doc, "providerGradient")
	ts, err := Load(OwnerProviderWriteFixture(t, doc))
	if err != nil {
		t.Fatalf("healthy document without additive gradient data refused: %v", err)
	}
	// The opposite is real output through all four generators, rather than a
	// fixture that merely parses but cannot be used by existing clients.
	for _, a := range artifacts() {
		output := strings.ToUpper(string(a.generate(ts)))
		for _, hex := range []string{"9F5034", "D89573"} {
			if !strings.Contains(output, hex) {
				t.Errorf("%s generator lost unchanged Claude seed %s for the healthy legacy document", a.name, hex)
			}
		}
	}
}

func TestOwnerProviderGradientGeneratorsPreserveDeclaredOrder(t *testing.T) {
	doc := OwnerProviderGradientFixture(t)
	ts, err := Load(OwnerProviderWriteFixture(t, doc))
	if err != nil {
		t.Fatalf("healthy generic gradient refused: %v", err)
	}
	stops := OwnerProviderGenericStops()
	reversed := make([]string, len(stops))
	for i := range stops {
		reversed[len(stops)-1-i] = stops[i]
	}
	doc["providerGradient"] = map[string]any{"gemini": reversed}
	opposite, err := Load(OwnerProviderWriteFixture(t, doc))
	if err != nil {
		t.Fatalf("healthy reordered gradient refused: %v", err)
	}
	for _, a := range artifacts() {
		t.Run(a.name, func(t *testing.T) {
			before, after := a.generate(ts), a.generate(opposite)
			OwnerProviderRequireStopOrder(t, a.name, before, stops)
			OwnerProviderRequireStopOrder(t, a.name+" reordered opposite", after, reversed)
			if bytes.Equal(before, after) {
				t.Error("changing the declared gradient order did not change generated output")
			}
		})
	}
}

func TestOwnerProviderGradientAcceptsTwoStops(t *testing.T) {
	doc := OwnerProviderDocument(t)
	stops := OwnerProviderGenericStops()[:2]
	doc["providerGradient"] = map[string]any{"gemini": stops}
	ts, err := Load(OwnerProviderWriteFixture(t, doc))
	if err != nil {
		t.Fatalf("healthy two-stop additive gradient refused: %v", err)
	}
	for _, a := range artifacts() {
		OwnerProviderRequireStopOrder(t, a.name, a.generate(ts), stops)
	}
}

func TestOwnerProviderGradientRefusesMalformedStopsAndNonProviderKeys(t *testing.T) {
	// Prove the same loader accepts the healthy form before asking it to
	// discriminate malformed data or a status role posing as a provider.
	if _, err := Load(OwnerProviderWriteFixture(t, OwnerProviderGradientFixture(t))); err != nil {
		t.Fatalf("healthy gradient opposite refused: %v", err)
	}
	tooManyStops := make([]string, 17)
	for index := range tooManyStops {
		tooManyStops[index] = "97531F"
	}
	for _, tc := range []struct {
		name string
		data any
	}{
		{"empty_stops", map[string]any{"gemini": []string{}}},
		{"one_stop", map[string]any{"gemini": []string{"97531F"}}},
		{"seventeen_stops", map[string]any{"gemini": tooManyStops}},
		{"invalid_hex", map[string]any{"gemini": []string{"97531F", "NOTHEX", "86420E", "2468AC"}}},
		{"hash_prefixed_hex", map[string]any{"gemini": []string{"97531F", "#13579B", "86420E", "2468AC"}}},
		{"non_string_stop", map[string]any{"gemini": []any{"97531F", 123, "86420E", "2468AC"}}},
		{"scalar_instead_of_stops", map[string]any{"gemini": "97531F"}},
		{"object_instead_of_stops", map[string]any{"gemini": map[string]any{"first": "97531F", "last": "13579B"}}},
		{"non_provider_key", map[string]any{"not-a-provider": OwnerProviderGenericStops()}},
		{"status_role_is_not_provider", map[string]any{"good": OwnerProviderGenericStops()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := OwnerProviderDocument(t)
			doc["providerGradient"] = tc.data
			_, err := Load(OwnerProviderWriteFixture(t, doc))
			if err == nil {
				t.Fatal("loader accepted malformed or non-provider gradient data")
			}
			if !strings.Contains(strings.ToLower(err.Error()), "gradient") {
				t.Errorf("refusal does not identify provider gradient data: %v", err)
			}
		})
	}
}
