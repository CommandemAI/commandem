package compile

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/policy"
)

// TestClaudeCarriesFloorInDisallowedTools is the named A3 acceptance test:
// RED against a stub that returned an empty disallowedTools list (or one
// missing even a single hard-floor entry); GREEN here because
// claudeDisallowedTools starts from policy.EffectiveFor's unattended deny
// set, which -- with no project policy.toml and no global unsafe_allow --
// is exactly policy.DefaultFloor(), a superset of policy.ProtectedFloor(). Every
// hard-floor entry must appear in the rendered file's disallowedTools list,
// because a compiled subagent file can be run OUTSIDE commandem (raw
// `claude --agent`), where no other enforcement exists.
func TestClaudeCarriesFloorInDisallowedTools(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	def := blankFixture()

	plan, err := Compile(def, agentdef.CompileClaude, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(claude) = %v", err)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("expected exactly one compiled file, got %d", len(plan.Files))
	}
	data := string(plan.Files[0].Data)

	for _, floorEntry := range policy.ProtectedFloor() {
		if !strings.Contains(data, floorEntry) {
			t.Errorf("compiled claude file is missing hard-floor entry %q from disallowedTools:\n%s", floorEntry, data)
		}
	}
}

// TestClaudeAllowWebLiftsOnlyWebFetch confirms allow_web drops WebFetch (and
// the curl/wget shell clients) from disallowedTools while every hard-floor
// entry remains -- the "liftable remainder only" invariant, not a blanket
// floor removal.
func TestClaudeAllowWebLiftsOnlyWebFetch(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	def := blankFixture()
	def.Permissions.AllowWeb = true

	plan, err := Compile(def, agentdef.CompileClaude, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(claude) = %v", err)
	}
	data := string(plan.Files[0].Data)

	if strings.Contains(data, "- WebFetch\n") {
		t.Error("allow_web=true must drop WebFetch from disallowedTools")
	}
	for _, floorEntry := range policy.ProtectedFloor() {
		if !strings.Contains(data, floorEntry) {
			t.Errorf("allow_web must never lift a hard-floor entry; missing %q:\n%s", floorEntry, data)
		}
	}
	if !strings.Contains(data, "allow_web: true") {
		t.Error("allow_web disclosure comment missing from the generated file")
	}
}

// TestClaudeSubagentAllowlistDisclosed: the Agent(<slugs>) allowlist is
// emitted, but ALWAYS paired with the warning explaining it has no effect
// in ordinary Task-dispatched subagent use (code.claude.com's documented
// limitation, caps.go's claudeTools doc comment).
func TestClaudeSubagentAllowlistDisclosed(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	def := deepResearcherFixture()

	plan, err := Compile(def, agentdef.CompileClaude, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(claude) = %v", err)
	}
	data := string(plan.Files[0].Data)
	if !strings.Contains(data, "Agent(sub-question-worker)") {
		t.Errorf("expected an Agent(sub-question-worker) tools entry:\n%s", data)
	}
	found := false
	for _, w := range plan.Warnings {
		if w.Field == "multiagent.subagents" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a multiagent.subagents warning disclosing the Agent(...) limitation")
	}
}

func TestClaudeBuiltinToolsKeepsExplicitBashAndSkipsAgent(t *testing.T) {
	def := agentdef.Definition{Tools: agentdef.Tools{Allow: []string{"read", "Bash(git show:*)", "bash", "bogus"}}}
	got := ClaudeBuiltinTools(def)
	if strings.Join(got, ",") != "Read,Bash" {
		t.Fatalf("got %v", got)
	}
	if len(ClaudeBuiltinTools(agentdef.Definition{})) != 0 {
		t.Fatal("no tools.allow means no limit")
	}
}

// Red control for the audit finding: a Bash(cmd:*) pattern must never be
// widened to bare Bash. Pattern-only means no Bash in the set.
func TestClaudeBuiltinToolsNeverWidensBashPattern(t *testing.T) {
	def := agentdef.Definition{Tools: agentdef.Tools{Allow: []string{"read", "Bash(git show:*)"}}}
	if got := strings.Join(ClaudeBuiltinTools(def), ","); got != "Read" {
		t.Fatalf("pattern-only Bash must not become bare Bash, got %q", got)
	}
	set := PersonaTools(def)
	if !set.Declared || len(set.BashPatterns) != 1 {
		t.Fatalf("pattern must be reported, got %+v", set)
	}
}

// A declared allow-list whose entries all fail to translate is an EMPTY set,
// distinguishable from "no limit declared".
func TestPersonaToolsDeclaredButEmptyIsNotNoLimit(t *testing.T) {
	declared := PersonaTools(agentdef.Definition{Tools: agentdef.Tools{Allow: []string{"bogus"}}})
	if !declared.Declared || len(declared.Capabilities) != 0 || len(declared.Unknown) != 1 {
		t.Fatalf("got %+v", declared)
	}
	if PersonaTools(agentdef.Definition{}).Declared {
		t.Fatal("no tools.allow must not be declared")
	}
}
