package templates

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Stage 6 (Mission m-004f079c), owner decision 2026-12-03: Commander merges
// into the Admiral. ONE persona definition (.claude/agents/admiral.md) backs
// the Admiral chat, the in-place summon and the "commander" sub-agent alias.

func agentFile(t *testing.T, name string) (front map[string]string, tools []string, body string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".claude", "agents", name))
	if os.IsNotExist(err) {
		t.Skipf("%s: the repo's own .claude/agents files are withheld from the public export", name)
	}
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	parts := strings.SplitN(string(b), "---\n", 3)
	if len(parts) != 3 {
		t.Fatalf("%s: no frontmatter", name)
	}
	front = map[string]string{}
	inTools := false
	for _, line := range strings.Split(parts[1], "\n") {
		switch {
		case strings.HasPrefix(line, "  - ") && inTools:
			tools = append(tools, strings.TrimSpace(strings.TrimPrefix(line, "  - ")))
		case strings.HasPrefix(line, "tools:"):
			inTools = true
		case !strings.HasPrefix(line, " ") && strings.Contains(line, ":"):
			inTools = false
			k, v, _ := strings.Cut(line, ":")
			front[k] = strings.TrimSpace(v)
		}
	}
	return front, tools, strings.TrimSpace(parts[2])
}

func TestAdmiralIsTheOnePersonaDefinition(t *testing.T) {
	front, tools, body := agentFile(t, "admiral.md")
	if front["name"] != "admiral" {
		t.Fatalf("admiral.md name = %q", front["name"])
	}
	for _, want := range []string{"Bash", "Read", "Grep", "Glob", "Edit", "Write", "Task"} {
		found := false
		for _, g := range tools {
			found = found || g == want
		}
		if !found {
			t.Errorf("admiral.md lost the commander tool %q: %v", want, tools)
		}
	}
	for _, w := range dispatchTriggerWant {
		if !strings.Contains(body, w) {
			t.Errorf("admiral.md missing %q", w)
		}
	}
	for _, w := range admiralInlineWant {
		if !strings.Contains(body, w) {
			t.Errorf("admiral.md missing the keep-context-small text %q", w)
		}
	}
}

// The "commander" sub-agent name stays only as an alias: it carries the same
// tools, and its body points at admiral.md instead of repeating it.
func TestCommanderAgentFileIsAnAliasOfTheAdmiral(t *testing.T) {
	front, tools, body := agentFile(t, "commander.md")
	_, adTools, adBody := agentFile(t, "admiral.md")
	if front["name"] != "commander" {
		t.Fatalf("commander.md name = %q (the alias keeps its name)", front["name"])
	}
	if strings.Join(tools, ",") != strings.Join(adTools, ",") {
		t.Errorf("alias tools %v differ from the Admiral's %v", tools, adTools)
	}
	if !strings.Contains(body, ".claude/agents/admiral.md") {
		t.Errorf("alias body must point at admiral.md: %q", body)
	}
	if len(body) >= len(adBody)/4 {
		t.Errorf("alias body repeats the persona (%d vs %d bytes); it must only point at it", len(body), len(adBody))
	}
}

// The shipped template is the same single definition (slug stays commander:
// stored keys are not renamed; only the display name changes).
func TestCommanderTemplateCarriesTheAdmiralDefinition(t *testing.T) {
	_, _, body := agentFile(t, "admiral.md")
	doc, err := Store().LoadTemplate("commander")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Definition.Name != "Admiral" {
		t.Errorf("template display name = %q, want Admiral", doc.Definition.Name)
	}
	if strings.TrimSpace(doc.Definition.System) != body {
		t.Errorf("commander.toml system differs from .claude/agents/admiral.md: two definitions")
	}
}

// Mission m-d7edd14b, owner 2026-12-08: the Coordinator is a sub-agent the
// Admiral starts and joins to a visible squadron (a lane-held Coordinator kept
// changing addresses and being unavailable). Every copy of the Admiral persona
// (the agent file, the alias and the shipped template) says so in the same words.
const coordinatorRoleWant = "The Coordinator is a sub-agent you start, not a separate chat. " +
	"Start it for landing, merge batches and lane assignment, and join it to a visible squadron as the Coordinator, " +
	"so the owner can see it on the Bridge. You stay above the work (owner decisions, approvals, the fleet view)."

func TestAdmiralCopiesAgreeOnTheCoordinatorRole(t *testing.T) {
	_, _, admiral := agentFile(t, "admiral.md")
	_, _, alias := agentFile(t, "commander.md")
	doc, err := Store().LoadTemplate("commander")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"admiral.md":     admiral,
		"commander.md":   alias,
		"commander.toml": doc.Definition.System,
	} {
		if !strings.Contains(strings.Join(strings.Fields(text), " "), coordinatorRoleWant) {
			t.Errorf("%s does not carry the Coordinator role statement", name)
		}
	}
}

// Owner 2026-12-08: the Admiral speaks to the user in the first person and
// names each sub-agent by its role or job, in every copy of the persona.
var admiralVoiceWant = []string{
	"Speak to the user in the first person",
	"Never refer to yourself as \"the Admiral\" in a reply to the user",
	"A note addressed to another chat may still name the Admiral.",
	"name it by its role or job",
	"never just \"my sub-agent\" or \"a sub-agent\"",
	"join it to the squadron under the same name",
	// Owner 2026-12-11: the Admiral chat was sent "Use the admiral subagent to
	// handle this request:" on every turn, and the session spawned a second
	// Admiral and narrated it in the third person.
	admiralDelegationLeadWant,
}

const admiralDelegationLeadWant = "A turn that starts \"Use the admiral subagent\" or \"Use the commander subagent\" is addressed to you: " +
	"do the work yourself, and never start an Admiral or Commander sub-agent."

// admiralSelfNarration matches the persona describing the Admiral in the third
// person ("the Admiral relays ..."), the wording a model copies into replies.
// Text inside double quotes is an example of what not to say and is skipped.
var admiralSelfNarration = regexp.MustCompile(`(?i)\bthe (admiral|commander) (is|will|does|did|has|asks|relays|keeps|stays|takes|owns|hands|decides|sees|reads|handles|starts|runs|says)\b`)
var quotedSpan = regexp.MustCompile(`"[^"]*"`)

func TestAdmiralPersonaDoesNotNarrateItselfInThirdPerson(t *testing.T) {
	_, _, admiral := agentFile(t, "admiral.md")
	_, _, alias := agentFile(t, "commander.md")
	doc, err := Store().LoadTemplate("commander")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"admiral.md":     admiral,
		"commander.md":   alias,
		"commander.toml": doc.Definition.System,
	} {
		bare := quotedSpan.ReplaceAllString(strings.Join(strings.Fields(text), " "), `""`)
		if m := admiralSelfNarration.FindAllString(bare, -1); len(m) > 0 {
			t.Errorf("%s narrates the Admiral in the third person (say \"you\"): %q", name, m)
		}
	}
}

func TestAdmiralCopiesSpeakInFirstPersonAndNameHelpers(t *testing.T) {
	_, _, admiral := agentFile(t, "admiral.md")
	_, _, alias := agentFile(t, "commander.md")
	doc, err := Store().LoadTemplate("commander")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"admiral.md":     admiral,
		"commander.md":   alias,
		"commander.toml": doc.Definition.System,
	} {
		flat := strings.Join(strings.Fields(text), " ")
		for _, want := range admiralVoiceWant {
			if !strings.Contains(flat, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}
