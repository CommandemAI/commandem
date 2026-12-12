package agentcapabilities

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

// repoRoot walks up from the test's working dir until it finds go.mod.
// Mirrors internal/rules/vocab_lint_test.go's helper of the same name (each
// package keeps its own copy rather than taking a cross-package test dep).
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found walking up from test dir")
		}
		dir = parent
	}
}

func readRepoFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(b)
}

// TestFrozenMatrixDeclarationsValidate is the structural floor: every frozen
// Declaration must pass the same admission the pure contract already proves
// (C1-C6 in the 753 capability contract design note (internal)), and no two Declarations
// in this freeze may share a Scope (that would make Resolve ambiguous about
// which one a caller gets).
func TestFrozenMatrixDeclarationsValidate(t *testing.T) {
	matrix := FrozenMatrix()
	if len(matrix) == 0 {
		t.Fatal("FrozenMatrix returned no declarations")
	}
	seen := map[Scope]bool{}
	for _, d := range matrix {
		if err := d.Validate(); err != nil {
			t.Errorf("declaration %+v failed Validate: %v", d.Scope, err)
		}
		if seen[d.Scope] {
			t.Errorf("duplicate scope in frozen matrix: %+v", d.Scope)
		}
		seen[d.Scope] = true
	}
}

// TestFrozenMatrixResolvesEveryDeclaredClaim proves Resolve returns exactly
// the claim that was frozen, for every (scope, capability) pair -- the same
// property a consumer relies on, exercised here against real data instead of
// a synthetic fixture.
func TestFrozenMatrixResolvesEveryDeclaredClaim(t *testing.T) {
	for _, d := range FrozenMatrix() {
		for _, want := range d.Claims {
			got, err := d.Resolve(d.Scope, want.Capability)
			if err != nil {
				t.Errorf("%s/%s: Resolve: %v", d.Scope.Engine, want.Capability, err)
				continue
			}
			if got != want {
				t.Errorf("%s/%s: Resolve returned %+v, want %+v", d.Scope.Engine, want.Capability, got, want)
			}
		}
	}
}

// fixtureEvidenceRef matches a "path/file.go:TestName" (optionally more than
// one, separated by "; ", with a trailing "(...)" aside) token inside an
// Evidence.Reference string, the format every fixtureEvidence call in
// matrix.go uses. It is deliberately permissive about the parenthetical
// aside and strict about the file:Test token, since that token is the part
// a future rename/deletion would actually break.
var fixtureEvidenceRef = regexp.MustCompile(`([\w./]+\.go):([A-Za-z0-9_]+)`)

// TestFrozenMatrixFixtureEvidenceNamesRealTests is the "code doesn't route
// what the matrix claims" drift catcher, direction one: every Supported or
// Degraded claim backed by Fixture OR Live evidence names a real
// "func TestXxx(" inside the real file it cites. If that test is renamed,
// deleted, or the claim is edited to cite a file/test that was never run,
// this test goes red -- the declaration and the implementation cannot
// silently diverge. Live was added to the scope 2026-10-13 alongside this
// freeze's first Live-basis claim (claude's corrected ActiveSteering cell):
// a Live claim's Reference still names real go test functions (the probe
// that established the negative condition, the unit test proving the
// proxy's write-through), even though the POSITIVE half of that claim is a
// real-account session, not a go test -- so the same drift protection
// applies to whichever test names a Live Reference happens to cite.
func TestFrozenMatrixFixtureEvidenceNamesRealTests(t *testing.T) {
	root := repoRoot(t)
	fileCache := map[string]string{}
	readCached := func(rel string) string {
		if src, ok := fileCache[rel]; ok {
			return src
		}
		src := readRepoFile(t, root, rel)
		fileCache[rel] = src
		return src
	}
	checked := 0
	for _, d := range FrozenMatrix() {
		for _, claim := range d.Claims {
			if claim.Evidence.Basis != Fixture && claim.Evidence.Basis != Live {
				continue
			}
			matches := fixtureEvidenceRef.FindAllStringSubmatch(claim.Evidence.Reference, -1)
			if len(matches) == 0 {
				t.Errorf("%s/%s: Fixture evidence reference %q names no file.go:TestName token",
					d.Scope.Engine, claim.Capability, claim.Evidence.Reference)
				continue
			}
			for _, m := range matches {
				rel, testName := m[1], m[2]
				src := readCached(rel)
				if !strings.Contains(src, "func "+testName+"(") {
					t.Errorf("%s/%s: Fixture evidence cites %s:%s, but no \"func %s(\" exists in that file",
						d.Scope.Engine, claim.Capability, rel, testName, testName)
				}
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("no Fixture-backed claims were checked; the regex or the matrix data is broken")
	}
	t.Logf("verified %d fixture evidence test-name citations resolve to real \"func TestXxx(\" definitions", checked)
}

// anchorCheck is one hand-written binding between a frozen claim and the
// EXACT source literal that makes it true today. Unlike the generic fixture
// check above (which only proves a cited test still exists), this proves the
// specific ROUTING PREDICATE or refusal the claim's Detail describes has not
// silently changed shape -- direction two of "fails if the matrix claims a
// capability the code doesn't route (or vice versa)".
type anchorCheck struct {
	name        string
	file        string
	mustContain string
}

func capabilityAnchors() []anchorCheck {
	return []anchorCheck{
		{
			name:        "codex-only active-turn steering predicate (gates ActiveSteering for every scope in this freeze)",
			file:        "internal/agents/agentproxy.go",
			mustContain: `steering := agent.Name() == "codex" && !opts.Unattended && CodexApprovalEnabled(opts)`,
		},
		{
			name:        "watched-interactive predicate (gates Approvals for codex/gemini's watched transports)",
			file:        "internal/agents/agentproxy.go",
			mustContain: `interactive := (agent.Name() == "codex" && CodexApprovalEnabled(opts)) ||`,
		},
		{
			name:        "antigravity usage is never reported (gates UsageReport=Unavailable for antigravity)",
			file:        "internal/agents/antigravity.go",
			mustContain: `reported := false`,
		},
		{
			name:        "antigravity named profiles replace HOME (gates NamedProfiles=Unknown for antigravity)",
			file:        "internal/agentaccount/accounts.go",
			mustContain: `Name: "antigravity", Environment: "HOME", DefaultHome: homeDir,`,
		},
		{
			name:        "privacygate's Unsupported-profile posture gate (gates StrictPrivacy=Unavailable for goose; antigravity stays Unknown for lack of data-use evidence)",
			file:        "internal/privacygate/gate.go",
			mustContain: `if !agentaccount.Supports(provider) {`,
		},
		{
			name:        "incognito's generic refusal branch (gates Incognito=Unavailable for antigravity/goose)",
			file:        "internal/incognito/incognito.go",
			mustContain: `adapter has no verified ephemeral conversation mechanism`,
		},
		{
			name:        "providerparity's closed four-provider list (gates HistoryList/HistoryView=Unavailable for antigravity/goose, since they are absent)",
			file:        "internal/providerparity/contract.go",
			mustContain: `var Providers = []string{"claude", "codex", "gemini", "local"}`,
		},
	}
}

// TestFrozenMatrixAnchorsMatchRoutingSource is drift direction two: each
// anchor above names an EXACT literal the frozen matrix's claims depend on.
// If a future change to agentproxy.go, antigravity.go, account.go,
// gate.go, incognito.go, or providerparity's provider list alters or removes
// one of these literals, this test fails -- the matrix and the routing code
// it describes cannot silently diverge. See TestAnchorsCatchRealDrift for a
// demonstration that this actually fires red on a real change.
func TestFrozenMatrixAnchorsMatchRoutingSource(t *testing.T) {
	root := repoRoot(t)
	for _, a := range capabilityAnchors() {
		src := readRepoFile(t, root, a.file)
		if !strings.Contains(src, a.mustContain) {
			t.Errorf("%s: expected %s to contain %q (this literal backs one or more frozen claims in matrix.go); it is missing or changed shape -- update both the source-of-truth code review AND matrix.go's claim together",
				a.name, a.file, a.mustContain)
		}
	}
}

// TestFrozenMatrixCoversExactlyTheTaskNamedCapabilities pins the capability
// set this freeze declares, per scope, to the Mission 753 task's named
// columns (streaming/approval/cancel/steer/history/resume/Profiles/privacy/
// usage), mapped onto the existing 16-capability vocabulary. A silent
// addition or removal of a declared capability for any scope -- without
// touching this test -- means the freeze's shape itself drifted.
func TestFrozenMatrixCoversExactlyTheTaskNamedCapabilities(t *testing.T) {
	want := []Capability{
		Streaming, Approvals, Cancellation, ActiveSteering,
		HistoryList, HistoryView, NativeResume, NamedProfiles,
		Incognito, StrictPrivacy, UsageReport,
	}
	for _, d := range FrozenMatrix() {
		if len(d.Claims) != len(want) {
			t.Errorf("%s/%s (%s): declared %d claims, want exactly %d",
				d.Scope.Engine, d.Scope.Transport, d.Scope.VendorVersion, len(d.Claims), len(want))
			continue
		}
		seen := map[Capability]bool{}
		for _, c := range d.Claims {
			seen[c.Capability] = true
		}
		for _, w := range want {
			if !seen[w] {
				t.Errorf("%s/%s: missing declared capability %s", d.Scope.Engine, d.Scope.Transport, w)
			}
		}
	}
}

// TestFrozenMatrixSupportedOrDegradedClaimsAreQualified re-asserts, over the
// real frozen data, the one admission rule most load-bearing for this
// freeze: Declaration.Validate already refuses an unqualified Supported/
// Degraded claim, but this spells out WHICH claims in the real matrix rely
// on that refusal having stayed strict, so a future relaxation of
// Validate's qualification rule would be caught here even if it were missed
// in internal/agentcapabilities' own contract tests.
func TestFrozenMatrixSupportedOrDegradedClaimsAreQualified(t *testing.T) {
	for _, d := range FrozenMatrix() {
		for _, c := range d.Claims {
			if c.Level != providerparity.Supported && c.Level != providerparity.Degraded {
				continue
			}
			if !c.Evidence.qualified() {
				t.Errorf("%s/%s: %s claim is not backed by qualified (delivered fixture/live) evidence: %+v",
					d.Scope.Engine, c.Capability, c.Level, c.Evidence)
			}
		}
	}
}
