package restartbrief

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func sample() Input {
	return Input{
		Project:     "Commandem",
		OpenSteps:   []Step{{Project: "Commandem", Text: "Pick the compaction trigger"}, {Project: "Pathem", Text: "Approve the release", Answer: "approved"}},
		Lanes:       []Lane{{Address: "claude@11111111-1111-4111-8111-111111111111", Project: "Commandem", Task: "compaction"}},
		HandoffPath: "/support/handoff/commandem.json",
		Turns: []Turn{
			{Role: "user", Text: "first ask"},
			{Role: "assistant", Text: "first answer"},
			{Role: "user", Text: "second ask"},
			{Role: "assistant", Text: "second answer"},
		},
	}
}

func TestBriefIsByteIdenticalForTheSameInputs(t *testing.T) {
	a, b := Build(sample()), Build(sample())
	if a == "" || a != b {
		t.Fatalf("identical inputs must give identical non-empty bytes:\n%q\n%q", a, b)
	}
}

func TestBriefDropsTheStandingRuleTitles(t *testing.T) {
	in := sample()
	in.Rules = []Rule{{Date: "2026-11-12", Text: "Never run eight parallel builds"}}
	out := Build(in)
	if strings.Contains(out, "Never run eight parallel builds") || strings.Contains(out, "Standing owner rules") {
		t.Fatalf("CLAUDE.md already carries the rules; the brief must not repeat titles:\n%s", out)
	}
}

func TestBriefDedupesTheSameStepFromWorkbenchCopies(t *testing.T) {
	in := sample()
	in.OpenSteps = nil
	for i := 0; i < 3; i++ { // base project plus two copies, already mapped to the base by the caller
		in.OpenSteps = append(in.OpenSteps, Step{Project: "AgenticBot", Text: "Owner: verify audible playback"})
	}
	if n := strings.Count(Build(in), "Owner: verify audible playback"); n != 1 {
		t.Fatalf("one step must be listed once, got %d", n)
	}
}

func TestBriefRanksThisProjectFirstAndPointsAtInbox(t *testing.T) {
	in := sample()
	in.OpenSteps = nil
	for i := 0; i < 6; i++ {
		in.OpenSteps = append(in.OpenSteps, Step{Project: "Other", Text: fmt.Sprintf("other step %d", i)})
	}
	in.OpenSteps = append(in.OpenSteps, Step{Project: "Commandem", Text: "OUR STEP"})
	out := Build(in)
	if strings.Index(out, "OUR STEP") < 0 || strings.Index(out, "OUR STEP") > strings.Index(out, "other step 0") {
		t.Fatalf("this chat's project must rank first:\n%s", out)
	}
	if strings.Count(out, "- [") > StepsMax {
		t.Fatalf("at most %d steps listed:\n%s", StepsMax, out)
	}
	if !strings.Contains(out, "3 more: run `commandem inbox`") {
		t.Fatalf("the rest must be counted and pointed at the inbox:\n%s", out)
	}
}

func TestBriefCarriesLastTurnsInFullWithAnExplicitCutMarker(t *testing.T) {
	in := sample()
	long := strings.Repeat("This is a full sentence about the work. ", 200)
	in.Turns = append(in.Turns, Turn{Role: "user", Text: "Do the thing now and tell me when it is done."}, Turn{Role: "assistant", Text: long})
	out := Build(in)
	if !strings.Contains(out, "Do the thing now and tell me when it is done.") {
		t.Fatalf("a short owner turn must be whole:\n%s", out)
	}
	if !strings.Contains(out, "[cut:") {
		t.Fatalf("a long turn must carry an explicit cut marker:\n%s", out)
	}
	if strings.Count(out, "This is a full sentence about the work.") >= 200 {
		t.Fatal("the long turn must not be carried whole")
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "This is a full sentence") && !strings.Contains(line, "[cut:") && !strings.HasSuffix(strings.TrimSpace(line), ".") {
			t.Fatalf("cut mid-sentence without a marker: ...%q", line[len(line)-30:])
		}
	}
}

func TestBriefKeepsAnOpenOptionsBlockIntactInTheLastAssistantReply(t *testing.T) {
	in := sample()
	block := "```options\nShip it now\nWait for the soak\n```"
	reply := strings.Repeat("Reasoning sentence goes here. ", 150) + "\n\nWhich way?\n\n" + block
	in.Turns = append(in.Turns, Turn{Role: "assistant", Text: reply})
	out := Build(in)
	if !strings.Contains(out, block) {
		t.Fatalf("the options block must survive whole:\n%s", out)
	}
}

func TestBriefSkipsSyntheticOwnerTurns(t *testing.T) {
	in := sample()
	in.Turns = append(in.Turns,
		Turn{Role: "user", Text: "⟳ commandem automatic v1: operator_note blah"},
		Turn{Role: "user", Text: "<local-command-stdout>Compacted </local-command-stdout>"},
		Turn{Role: "user", Text: "<task-notification>\n<task-id>abc</task-id>"},
		Turn{Role: "user", Text: "This session is being continued from a previous conversation that ran out of context."})
	out := Build(in)
	for _, gone := range []string{"operator_note", "local-command-stdout", "being continued", "task-id"} {
		if strings.Contains(out, gone) {
			t.Fatalf("synthetic turn %q is noise:\n%s", gone, out)
		}
	}
	if !strings.Contains(out, "second ask") {
		t.Fatalf("real turns stay:\n%s", out)
	}
}

func TestBriefListsInFlightSquadronAndLandings(t *testing.T) {
	in := sample()
	in.InFlight = []Flight{{Kind: "background task", Label: "menubar build install"}}
	in.Squadron = []Member{{Name: "Brief Builder", Task: "dedupe the brief"}}
	in.Landings = []string{"a1b2c3d fix(brief): drop noise"}
	out := Build(in)
	for _, want := range []string{"menubar build install", "Brief Builder", "dedupe the brief", "a1b2c3d fix(brief): drop noise"} {
		if !strings.Contains(out, want) {
			t.Errorf("brief missing %q:\n%s", want, out)
		}
	}
}

func TestBriefTotalSizeIsCapped(t *testing.T) {
	in := sample()
	for i := 0; i < 20; i++ {
		in.Turns = append(in.Turns, Turn{Role: "assistant", Text: strings.Repeat("word ", 5000)}, Turn{Role: "user", Text: strings.Repeat("ask ", 5000)})
		in.Landings = append(in.Landings, strings.Repeat("l", 400))
		in.InFlight = append(in.InFlight, Flight{Kind: "k", Label: strings.Repeat("f", 400)})
	}
	out := Build(in)
	if n := utf8.RuneCountInString(out); n > BriefRunesMax {
		t.Fatalf("brief is %d runes, cap %d", n, BriefRunesMax)
	}
}

func TestBriefHandoffPathIsOneLineWithTheHomeRedacted(t *testing.T) {
	in := sample()
	in.Home = "/Users/alice"
	in.HandoffPath = "/Users/alice/Library/Application Support/commandem/handoff/p.json\nINJECTED LINE"
	out := Build(in)
	if strings.Contains(out, "/Users/alice") || strings.Contains(out, "\nINJECTED LINE") {
		t.Fatalf("home must be redacted and the path one line:\n%s", out)
	}
	if !strings.Contains(out, "~/Library/Application Support/commandem/handoff/p.json") {
		t.Fatalf("the redacted path must remain usable:\n%s", out)
	}
}

func TestBriefOwnerTextIsRedactedOfSecrets(t *testing.T) {
	in := sample()
	key := "AKIA" + "IOSFODNN7EXAMPLE" // split so the repo secret scan does not flag the fixture
	in.Turns = []Turn{{Role: "user", Text: "deploy with " + key + " now"}, {Role: "assistant", Text: "using " + key}}
	if strings.Contains(Build(in), key) {
		t.Fatalf("a credential in a turn must not enter the brief:\n%s", Build(in))
	}
}

func TestBriefStillAcceptsLegacyOwnerMessages(t *testing.T) {
	in := Input{OwnerMessages: []string{"legacy ask"}}
	if !strings.Contains(Build(in), "legacy ask") {
		t.Fatal("OwnerMessages callers keep working")
	}
}

func TestBriefLeadsWithInFlightWorkBeforeConversation(t *testing.T) {
	in := sample()
	in.InFlight = []Flight{{Kind: "build", Label: "Verify the pending beta gate"}}
	out := Build(in)
	work := strings.Index(out, "In flight:\n- build: Verify the pending beta gate")
	conversation := strings.Index(out, "Last conversation turns")
	if work < 0 || conversation < 0 || work >= conversation {
		t.Fatalf("expected in-flight work before prior turns, got:\n%s", out)
	}
}
