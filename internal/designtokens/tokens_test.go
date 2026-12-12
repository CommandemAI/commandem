package designtokens

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tokensPath is the checked-in source TestGeneratedArtifactsInSync
// regenerates from. internal/designtokens's package directory is the test
// binary's working directory, so ../.. is the repo root (the same
// convention internal/agentdef's schema_test.go uses for its schema path).
const tokensPath = "../../contract/tokens.json"

// artifact pairs a generator with the checked-in file it must match.
type artifact struct {
	name     string
	path     string
	generate func(*TokenSet) []byte
}

func artifacts() []artifact {
	return []artifact{
		{"swift", "../../menubar/Sources/DesignTokens/DesignTokens.generated.swift", (*TokenSet).GenerateSwift},
		{"css", "../../contract/gen/tokens.css", (*TokenSet).GenerateCSS},
		{"kotlin", "../../contract/gen/DesignTokens.kt", (*TokenSet).GenerateKotlin},
		{"csharp", "../../contract/gen/DesignTokens.cs", (*TokenSet).GenerateCSharp},
	}
}

func TestLoadParsesAndValidatesTheRealTokensFile(t *testing.T) {
	ts, err := Load(tokensPath)
	if err != nil {
		t.Fatalf("Load(%s): %v", tokensPath, err)
	}
	if ts.Version != 1 {
		t.Errorf("version = %d, want 1", ts.Version)
	}
	if ts.Status.ColorBlind.Good != "0072B2" {
		t.Errorf("status.colorBlind.good = %q, want 0072B2 (the Okabe-Ito value both Swift apps hand-copied)", ts.Status.ColorBlind.Good)
	}
}

// TestGeneratedArtifactsInSync is Mission 817's drift gate, the same
// pattern internal/agentdef.TestAgentSchemaInSync and contract/vocab.json's
// Go+Swift tests use: every checked-in generated file must be byte-
// identical to what the generator emits from the CURRENT contract/
// tokens.json RIGHT NOW. A hand-edit to a .generated.swift file, a stale
// contract/gen/ artifact after a tokens.json change, or the two Swift
// copies (menubar vs ios) drifting apart from each other all fail here.
//
// Proven to actually catch drift (not just plumbing): see
// TestGenerateSwift_ChangesWhenATokenChanges below, which mutates a loaded
// TokenSet and asserts the output differs from the checked-in file --
// i.e. the comparison this test performs is sensitive to a real change,
// not vacuously always-equal.
func TestGeneratedArtifactsInSync(t *testing.T) {
	ts, err := Load(tokensPath)
	if err != nil {
		t.Fatalf("Load(%s): %v", tokensPath, err)
	}
	for _, a := range artifacts() {
		t.Run(a.name, func(t *testing.T) {
			want := a.generate(ts)
			got, err := os.ReadFile(a.path)
			if err != nil {
				t.Fatalf("read %s: %v (run `go generate ./internal/designtokens/...` from the repo root)", a.path, err)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("%s is stale against contract/tokens.json; run `go generate ./internal/designtokens/...` (or `go run ./gen` from internal/designtokens) and commit the result", a.path)
			}
		})
	}
}

// TestGenerateSwift_ChangesWhenATokenChanges is the discrimination check
// ("validate discrimination, not plumbing" -- a comparison that can only
// ever pass proves nothing). It loads the real tokens, generates Swift,
// mutates one in-memory hex value, regenerates, and asserts the output
// actually differs -- proving TestGeneratedArtifactsInSync's bytes.Equal
// check would catch a real drift, not just a missing file.
func TestGenerateSwift_ChangesWhenATokenChanges(t *testing.T) {
	ts, err := Load(tokensPath)
	if err != nil {
		t.Fatal(err)
	}
	before := ts.GenerateSwift()

	mutated := *ts
	mutated.Status.ColorBlind.Good = "123456"
	after := mutated.GenerateSwift()

	if bytes.Equal(before, after) {
		t.Fatal("GenerateSwift produced identical output after a token value changed; the drift gate would never fire")
	}
}

// retiredHexLiterals are every status/accent hex value AppTheme.swift and
// StatusPalette.swift used to hard-code before this change (contract/
// tokens.json's status.stoplight, status.colorBlind, and accent sections).
func retiredHexLiterals() []string {
	return []string{
		"0072B2", "D55E00", "E69F00", "56B4E9", // colorBlind (also hand-copied into ios)
		"21BA45", "DB2828", "FBBD08", "2185D0", // stoplight
		"0A84FF", "5E5CE6", "BF5AF2", "FF375F", "FF453A",
		"FF9F0A", "FFD60A", "30D158", "40C8E0", "98989D",
		"009E73", "CC79A7", // accent
	}
}

// TestHandCopiedHexLiteralsRemoved is the exact acceptance bar
// the 2026 10 14 ios macos note (internal) wrote for this Mission before it was
// scheduled (the "One shared design-token source" proposal): "a test
// asserts the Mac's and iOS's status-color hex strings are read from
// (equal to) the one shared source, and fails if either file contains a
// literal hex string instead." It reads the two hand-authored Swift
// sources as plain text and asserts none of the retired literals remain --
// proving the duplication was actually REMOVED, not merely superseded by
// code added alongside it.
func TestHandCopiedHexLiteralsRemoved(t *testing.T) {
	files := []string{
		"../../menubar/Sources/CommandemMenuBar/AppTheme.swift",
		"../../ios/Sources/StatusPalette.swift",
	}
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, hex := range retiredHexLiterals() {
			if containsQuoted(src, hex) {
				t.Errorf("%s still hard-codes %q as a literal; it should read DesignTokens instead", path, hex)
			}
		}
	}
}

func containsQuoted(src, hex string) bool {
	return bytes.Contains([]byte(src), []byte(`"`+hex+`"`))
}

// tokenSourceRoots + tokenSourceExclusions bound the repo-wide scan
// TestTokenHexDefinedOnlyInDesignTokensTarget performs: the app targets
// that actually render the palette (menubar's CommandemMenuBar, the
// shared DesignTokens target itself, and the iOS app's Sources), not
// every menubar sub-package (RelaunchSupport/GestureSupport/etc. never
// touched this palette) or vendored third-party code.
var tokenSourceRoots = []string{
	"../../menubar/Sources/CommandemMenuBar",
	"../../menubar/Sources/DesignTokens",
	"../../ios/Sources",
}

// tokenSourceExclusions names files that legitimately contain one of the
// retired hex strings for reasons UNRELATED to the design-token palette
// (coincidental value collisions), so a bare substring scan would
// false-positive on them. Snapshot.swift is the dev-only off-screen
// rendering harness (CLAUDE.md "How the app is tested visually") that
// uses arbitrary fixture/demo data, not production tokens: it has a
// fixture project icon color "21BA45" (unrelated to the stoplight-good
// status hue) and a demo accent tint "D55E00" (unrelated to the
// colorBlind/accent palette) that happen to match by coincidence.
var tokenSourceExclusions = map[string]bool{
	"Snapshot.swift": true,
}

// TestTokenHexDefinedOnlyInDesignTokensTarget is the CommandemKit
// follow-up's acceptance bar (owner decision: a real shared DesignTokens
// SwiftPM product, not two generated file copies): every token hex
// literal must be DEFINED exactly once across the menubar and iOS Swift
// source trees, and that definition must live inside the DesignTokens
// target (menubar/Sources/DesignTokens). A hex literal reappearing
// anywhere else in menubar/Sources/CommandemMenuBar or ios/Sources is a
// new hand-copy -- exactly the class of duplication this Mission exists
// to prevent. (Two token hexes are intentionally reused WITHIN
// DesignTokens itself -- e.g. accent.cbBlue and status.colorBlind.good
// share a value by design -- so this asserts "zero copies outside the
// target", not "exactly one textual occurrence total".)
//
// Proven to actually catch a reintroduced hand-copy, not just a missing
// file: see the RED/GREEN record in the commit body (a hex literal was
// temporarily reintroduced into AppTheme.swift, observed to fail this
// test, then removed).
func TestTokenHexDefinedOnlyInDesignTokensTarget(t *testing.T) {
	designTokensDir, err := filepath.Abs("../../menubar/Sources/DesignTokens")
	if err != nil {
		t.Fatal(err)
	}
	hexes := retiredHexLiterals()
	found := make(map[string]bool, len(hexes))

	for _, root := range tokenSourceRoots {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			t.Fatal(err)
		}
		walkErr := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || filepath.Ext(path) != ".swift" {
				return nil
			}
			if tokenSourceExclusions[filepath.Base(path)] {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			src := string(b)
			insideDesignTokens := strings.HasPrefix(path, designTokensDir+string(filepath.Separator)) || path == designTokensDir
			for _, hex := range hexes {
				if !containsQuoted(src, hex) {
					continue
				}
				found[hex] = true
				if !insideDesignTokens {
					t.Errorf("%s defines %q outside the DesignTokens target; it should read DesignTokens.*Hex instead", path, hex)
				}
			}
			return nil
		})
		if walkErr != nil {
			t.Fatal(walkErr)
		}
	}
	for _, hex := range hexes {
		if !found[hex] {
			t.Errorf("hex %q was not found anywhere under %v; expected it defined in DesignTokens.generated.swift", hex, tokenSourceRoots)
		}
	}
}

// TestValidateRejectsAMissingAccentKey proves Load's key-set validation
// actually rejects a real mismatch (the same discrimination standard as
// above), rather than only ever accepting well-formed input.
func TestValidateRejectsAMissingAccentKey(t *testing.T) {
	ts, err := Load(tokensPath)
	if err != nil {
		t.Fatal(err)
	}
	delete(ts.Accent, "blue")
	if err := ts.validate(); err == nil {
		t.Fatal("validate() accepted a token set missing a declared accent key")
	}
}
