package compile

import (
	"errors"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestMarkerRoundTrip proves renderWithMarker/ParseMarker/StripMarkerLine/
// ComputeHash/ClassifyExisting form a closed loop: a freshly rendered file
// classifies as StatusCurrent, and a one-byte hand edit classifies as
// StatusDrifted. This is the mechanism TestCompileRefusesUnmarkedTarget and
// `agents --check` (A4) both depend on.
func TestMarkerRoundTrip(t *testing.T) {
	body := []byte("---\nname: x\n---\n\nhello\n")
	data, hash := renderWithMarker("x", ".commandem/agents/x.toml", 1, body)

	gotSlug, gotHash, ok := ParseMarker(data)
	if !ok || gotSlug != "x" || gotHash != hash {
		t.Fatalf("ParseMarker = (%q, %q, %v); want (\"x\", %q, true)", gotSlug, gotHash, ok, hash)
	}
	if got := ComputeHash(StripMarkerLine(data)); got != hash {
		t.Fatalf("ComputeHash(StripMarkerLine(data)) = %q; want %q (the hash renderWithMarker embedded)", got, hash)
	}
	if status := ClassifyExisting(data, true); status != StatusCurrent {
		t.Fatalf("ClassifyExisting(fresh render) = %q; want %q", status, StatusCurrent)
	}

	drifted := []byte(strings.Replace(string(data), "hello", "edited by hand", 1))
	if status := ClassifyExisting(drifted, true); status != StatusDrifted {
		t.Fatalf("ClassifyExisting(hand-edited) = %q; want %q", status, StatusDrifted)
	}

	if status := ClassifyExisting(nil, false); status != StatusNew {
		t.Fatalf("ClassifyExisting(absent) = %q; want %q", status, StatusNew)
	}
}

// TestCompileRefusesUnmarkedTarget is the named A3 acceptance test. RED
// before this package existed (nothing to call); GREEN here: a
// hand-authored file with no commandem marker classifies as StatusUnmarked,
// whose Writable(force) only permits a write when force=true -- the
// mechanism `agents --compile --apply` (A4) must consult before ever
// touching a file compile did not generate.
func TestCompileRefusesUnmarkedTarget(t *testing.T) {
	handAuthored := []byte("---\nname: hand-written-by-a-human\ndescription: not ours\n---\n\nDo not touch.\n")

	status := ClassifyExisting(handAuthored, true)
	if status != StatusUnmarked {
		t.Fatalf("ClassifyExisting(hand-authored file) = %q; want %q", status, StatusUnmarked)
	}
	if status.Writable(false) {
		t.Fatal("an unmarked (hand-authored) file must be refused without --force")
	}
	if !status.Writable(true) {
		t.Fatal("--force must still permit overwriting an unmarked file")
	}

	// A file this package DID generate is never refused, even though its
	// content looks arbitrary -- only the ABSENCE of our marker triggers the
	// refusal.
	def := blankFixture()
	plan, err := compileClaudeForTest(t, def)
	if err != nil {
		t.Fatalf("Compile(claude) = %v", err)
	}
	generated := plan.Files[0].Data
	if status := ClassifyExisting(generated, true); !status.Writable(false) {
		t.Fatalf("a freshly generated file must be writable without --force; got status %q", status)
	}
}

// TestUnverifiedCapabilityIsWarningNotName is the named A3 acceptance test:
// a capability this package did NOT verify for a given engine (section 2.3
// -- antigravity's glob, specifically, since neither the official docs nor
// the installed binary's canonical tool list name it, see caps.go) must
// surface as a Warning and must NEVER be guessed into the rendered file.
func TestUnverifiedCapabilityIsWarningNotName(t *testing.T) {
	def := blankFixture()
	def.Tools.Allow = []string{"read", "glob"}

	plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) = %v", err)
	}

	found := false
	for _, w := range plan.Warnings {
		if w.Field == "tools.allow" && strings.Contains(w.Message, `"glob"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a tools.allow warning naming glob; got %+v", plan.Warnings)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("expected exactly one compiled file, got %d", len(plan.Files))
	}
	if strings.Contains(string(plan.Files[0].Data), "glob") {
		t.Fatalf("antigravity's glob mapping is unverified; the compiler must never emit the literal word \"glob\" into the file:\n%s", plan.Files[0].Data)
	}
}

// TestCompileRefusesInvalidDefinition: Compile calls agentdef.Validate
// first, so a definition that would never have been saved in the first
// place is refused consistently across every target rather than producing
// a plausible-looking but garbage file.
func TestCompileRefusesInvalidDefinition(t *testing.T) {
	def := blankFixture()
	def.Schema = "not-commandem.agent"
	if _, err := Compile(def, agentdef.CompileClaude, t.TempDir()); err == nil {
		t.Fatal("Compile with an invalid schema must fail")
	}
}

// TestCompileManyStopsOnFirstError: a claude-model definition compiled
// across every engine must abort at codex (TestCodexRefusesClaudeModel's
// mechanism) rather than silently returning a partial result set.
func TestCompileManyStopsOnFirstError(t *testing.T) {
	def := blankFixture()
	def.Model.ID = "claude-opus-5-5"
	if _, err := CompileMany(def, nil, t.TempDir()); err == nil {
		t.Fatal("CompileMany must fail when any target refuses")
	}
}

func TestLocalCompileHasNoFiles(t *testing.T) {
	plan, err := Compile(blankFixture(), agentdef.CompileLocal, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(local) = %v", err)
	}
	if len(plan.Files) != 0 {
		t.Fatalf("local has no target file (section 2.1); got %d files", len(plan.Files))
	}
}

// compileClaudeForTest isolates policy state the way every other test here
// does, so a bare helper call never reads the real machine's policy.toml.
func compileClaudeForTest(t *testing.T, def agentdef.Definition) (Plan, error) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	return Compile(def, agentdef.CompileClaude, t.TempDir())
}

// TestCompileTolerantSkipsIncompatibleEngine: the "all engines" path compiles
// every compatible engine and reports Codex as a skip with a plain reason
// (no model id), while CompileMany stays strict and the error is typed.
func TestCompileTolerantSkipsIncompatibleEngine(t *testing.T) {
	def := blankFixture()
	def.Model.ID = "claude-opus-5-5"
	plans, skips, err := CompileTolerant(def, nil, t.TempDir())
	if err != nil {
		t.Fatalf("CompileTolerant = %v", err)
	}
	if len(skips) != 1 || skips[0].Target != agentdef.CompileCodex {
		t.Fatalf("want exactly codex skipped, got %+v", skips)
	}
	if strings.Contains(skips[0].Reason, "claude-opus") || !strings.Contains(skips[0].Reason, "Codex") {
		t.Fatalf("skip reason must be plain and model-free: %q", skips[0].Reason)
	}
	if len(plans) != len(EngineTargets())-1 {
		t.Fatalf("want every other engine compiled, got %d plans", len(plans))
	}
	_, err = CompileMany(def, nil, t.TempDir())
	var inc *IncompatibleError
	if !errors.As(err, &inc) || !strings.Contains(err.Error(), "engine mismatch") {
		t.Fatalf("CompileMany must stay strict with a typed error, got %v", err)
	}
	bad := def
	bad.Schema = "nope"
	if _, _, err := CompileTolerant(bad, nil, t.TempDir()); err == nil {
		t.Fatal("a non-compatibility failure must remain a hard error")
	}
}
