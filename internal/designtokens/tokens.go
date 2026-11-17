// Package designtokens is the typed model + per-language generator for
// contract/tokens.json, Commandem's single checked-in source of truth for
// cross-medium design tokens (roadmap Mission 817: one shared source for
// Swift, CSS, Kotlin, and C#). It mirrors internal/agentdef's JSON-Schema
// generator: a committed source feeds a `go generate`-able tool, and a test
// (TestGeneratedArtifactsInSync) fails the build the moment a checked-in
// generated file drifts from what this package would emit today.
//
// The Swift output is ONE file (menubar/Sources/DesignTokens), the source
// for a real shared SwiftPM product (menubar/Package.swift's DesignTokens
// library) both the menubar and iOS app targets depend on -- the
// CommandemKit follow-up to Mission 817's original two-generated-copies
// approach (owner decision).
//
// This package is a DEV-TIME tool only. Nothing in cmd/commandem imports
// it -- generated artifacts are committed files, not something the shipped
// CLI binary reads or embeds at runtime.
//
//go:generate go run ./gen -tokens ../../contract/tokens.json -swift ../../menubar/Sources/DesignTokens/DesignTokens.generated.swift -css ../../contract/gen/tokens.css -kotlin ../../contract/gen/DesignTokens.kt -csharp ../../contract/gen/DesignTokens.cs
package designtokens

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// ColorPair is a light/dark hex pair (no leading '#'), matching the
// convention already used by every Color(hex:) call site in the Swift apps.
type ColorPair struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// StatusStyle is one status-palette variant's four semantic hues.
type StatusStyle struct {
	Good string `json:"good"`
	Bad  string `json:"bad"`
	Warn string `json:"warn"`
	Info string `json:"info"`
}

// StatusStandard is the "standard" status style: unlike stoplight/colorBlind
// it varies by appearance (it exists to give non-Apple targets a concrete
// value; the Swift apps keep rendering native system colors for it).
type StatusStandard struct {
	Good ColorPair `json:"good"`
	Bad  ColorPair `json:"bad"`
	Warn ColorPair `json:"warn"`
	Info ColorPair `json:"info"`
}

// StatusTokens is every status-palette style Commandem ships.
type StatusTokens struct {
	Standard   StatusStandard `json:"standard"`
	Stoplight  StatusStyle    `json:"stoplight"`
	ColorBlind StatusStyle    `json:"colorBlind"`
}

// TextRole is a semantic text color: a light/dark base plus a fixed alpha
// over the background (Apple's label/secondaryLabel/... model).
type TextRole struct {
	Light string  `json:"light"`
	Dark  string  `json:"dark"`
	Alpha float64 `json:"alpha"`
}

// TokenSet is the full contract/tokens.json document.
type TokenSet struct {
	Notes            map[string]string    `json:"_notes"`
	Version          int                  `json:"version"`
	Status           StatusTokens         `json:"status"`
	Bucket           map[string]string    `json:"bucket"`
	Neutral          ColorPair            `json:"neutral"`
	Provider         map[string]ColorPair `json:"provider"`
	ProviderGradient map[string][]string  `json:"providerGradient,omitempty"`
	Accent           map[string]string    `json:"accent"`
	Text             map[string]TextRole  `json:"text"`
}

// AccentOrder, BucketOrder, ProviderOrder, and TextOrder fix the iteration order for the
// map-typed sections above. Go map order is randomized, so generation would
// be non-deterministic (and the sync test would flap) without an explicit,
// hand-maintained order here. Load validates the complete solid provider table;
// optional providerGradient entries are a validated subset emitted in the same
// provider order. The other ordered maps retain their complete key contracts.
var (
	AccentOrder = []string{
		"blue", "indigo", "purple", "pink", "red", "orange", "yellow",
		"green", "teal", "graphite",
		"cbBlue", "cbSky", "cbGreen", "cbVermilion", "cbPurple",
	}
	BucketOrder   = []string{"attention", "active", "idle"}
	ProviderOrder = []string{"claude", "codex", "gemini", "antigravity", "copilot", "other"}
	TextOrder     = []string{"primary", "secondary", "tertiary", "disabled"}
)

// A gradient is a finite ordered paint input, not an unbounded colour list.
// The current owner-selected fill has four stops; the additive format admits
// ordinary two-stop fills without requiring one provider-specific schema.
const maxProviderGradientStops = 16

// Load reads and validates contract/tokens.json (or an equivalent fixture
// path, e.g. in a test).
func Load(path string) (*TokenSet, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("designtokens: read %s: %w", path, err)
	}
	var ts TokenSet
	if err := json.Unmarshal(b, &ts); err != nil {
		return nil, fmt.Errorf("designtokens: parse %s: %w", path, err)
	}
	if err := ts.validate(); err != nil {
		return nil, fmt.Errorf("designtokens: %s: %w", path, err)
	}
	return &ts, nil
}

func (ts *TokenSet) validate() error {
	if err := checkKeysMatch("provider", ts.Provider, ProviderOrder); err != nil {
		return err
	}
	for _, name := range ProviderOrder {
		pair := ts.Provider[name]
		for _, appearance := range []struct{ name, hex string }{{"light", pair.Light}, {"dark", pair.Dark}} {
			if err := validateHex(appearance.hex); err != nil {
				return fmt.Errorf("provider %q %s: %w", name, appearance.name, err)
			}
		}
	}
	gradientNames := make([]string, 0, len(ts.ProviderGradient))
	for name := range ts.ProviderGradient {
		gradientNames = append(gradientNames, name)
	}
	sort.Strings(gradientNames)
	for _, name := range gradientNames {
		if _, ok := ts.Provider[name]; !ok {
			return fmt.Errorf("providerGradient %q names an unknown provider", name)
		}
		stops := ts.ProviderGradient[name]
		if len(stops) < 2 || len(stops) > maxProviderGradientStops {
			return fmt.Errorf("providerGradient %q must contain 2..%d ordered hex stops", name, maxProviderGradientStops)
		}
		for index, hex := range stops {
			if err := validateHex(hex); err != nil {
				return fmt.Errorf("providerGradient %q stop %d: %w", name, index, err)
			}
		}
	}
	if err := checkKeysMatch("accent", ts.Accent, AccentOrder); err != nil {
		return err
	}
	if err := checkKeysMatch("bucket", ts.Bucket, BucketOrder); err != nil {
		return err
	}
	if err := checkKeysMatchText(ts.Text, TextOrder); err != nil {
		return err
	}
	for _, name := range BucketOrder {
		role := ts.Bucket[name]
		if role == "neutral" {
			continue
		}
		if _, ok := statusHex(ts.Status.Stoplight, role); !ok {
			return fmt.Errorf("bucket %q names unknown status role %q (want good/bad/warn/info/neutral)", name, role)
		}
	}
	for name, hex := range ts.Accent {
		if err := validateHex(hex); err != nil {
			return fmt.Errorf("accent %q: %w", name, err)
		}
	}
	return nil
}

func checkKeysMatch[T any](section string, m map[string]T, order []string) error {
	want := append([]string(nil), order...)
	sort.Strings(want)
	got := make([]string, 0, len(m))
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		return fmt.Errorf("%s keys %v don't match the declared order %v", section, got, want)
	}
	return nil
}

func checkKeysMatchText(m map[string]TextRole, order []string) error {
	want := append([]string(nil), order...)
	sort.Strings(want)
	got := make([]string, 0, len(m))
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		return fmt.Errorf("text keys %v don't match the declared order %v", got, want)
	}
	return nil
}

func statusHex(s StatusStyle, role string) (string, bool) {
	switch role {
	case "good":
		return s.Good, true
	case "bad":
		return s.Bad, true
	case "warn":
		return s.Warn, true
	case "info":
		return s.Info, true
	}
	return "", false
}

func validateHex(hex string) error {
	if len(hex) != 6 {
		return fmt.Errorf("hex %q must be 6 characters (no '#')", hex)
	}
	if _, err := strconv.ParseUint(hex, 16, 32); err != nil {
		return fmt.Errorf("hex %q is not valid hex: %w", hex, err)
	}
	return nil
}

// hexBytes parses a 6-char hex string into its R, G, B components.
func hexBytes(hex string) (r, g, b byte) {
	v, _ := strconv.ParseUint(hex, 16, 32)
	return byte(v >> 16), byte(v >> 8), byte(v)
}

// formatAlpha renders an alpha value with the minimal digits needed, so
// 1.0 -> "1" and 0.6 -> "0.6" rather than a fixed, noisier precision.
func formatAlpha(a float64) string {
	return strconv.FormatFloat(a, 'g', -1, 64)
}
