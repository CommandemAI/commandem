package privacygate

import (
	"os"
	"path/filepath"
	"testing"
)

// Follow-ups to the 2026-11-13 re-audit (opt-in ask and block modes).

const askOwner = "privacy_owner_messages = \"ask\"\n"

// secondProject adds another managed project beside the fixture one, under
// the same owner settings.
func secondProject(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \""+name+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func ownerAsk(t *testing.T, dir, text string) *Refusal {
	t.Helper()
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: text, Authorship: "owner_composed"})
	r := refusal(err)
	if r == nil || !r.Ackable || r.OccurrenceID == "" {
		t.Fatalf("fixture: ask must refuse with an ackable occurrence: %v %+v", err, r)
	}
	return r
}

// Item 3: a covered value belongs to the project where the owner approved it.
func TestCoveredValueDoesNotCrossProjects(t *testing.T) {
	dir := ackEnv(t, askOwner)
	other := secondProject(t, "second")
	if err := Acknowledge(ownerAsk(t, dir, ownerEmailText).OccurrenceID); err != nil {
		t.Fatal(err)
	}
	if res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "again: " + ownerEmailText, Authorship: "owner_composed"}); err != nil || res.Decision.RuleID != RowCoveredValue {
		t.Fatalf("control: the approving project must still be covered: %v %+v", err, res.Decision)
	}
	_, err := Check(Request{WorkingDir: other, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Result.Decision.RuleID != RowOwnerAsk {
		t.Fatalf("a value approved in one project was admitted in another: %v", err)
	}
	// Same project, another provider conversation: also a different chat.
	_, err = Check(Request{WorkingDir: dir, Provider: "local", Account: "work", Prompt: ownerEmailText, Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Result.Decision.RuleID != RowOwnerAsk {
		t.Fatalf("a value approved under one account was admitted under another: %v", err)
	}
}

// Item 3: a covered value answers "ask" and nothing else. It never beats a
// block, including one set for another project or for non-owner text.
func TestCoveredValueNeverOverridesBlock(t *testing.T) {
	dir := ackEnv(t, askOwner)
	if err := Acknowledge(ownerAsk(t, dir, ownerEmailText).OccurrenceID); err != nil {
		t.Fatal(err)
	}
	setOwnerSetting(t, "privacy_owner_messages = \"block\"\n")
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Ackable || r.Result.Decision.RuleID != RowOwnerBlock {
		t.Fatalf("a covered value overrode the owner's block: %v", err)
	}
	setOwnerSetting(t, askOwner+"privacy_other_messages = \"block\"\n")
	for _, claim := range []string{"relayed", "automatic", "unknown"} {
		_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim})
		if r := refusal(err); r == nil || r.Result.Decision.RuleID != RowOtherBlock {
			t.Fatalf("claim %s rode a value the owner approved past a block on non-owner text: %v", claim, err)
		}
	}
	_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: "hello", CarriedContext: ownerEmailText, Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Result.Decision.RuleID != RowOtherBlock {
		t.Fatalf("carried context rode a covered value past a block: %v", err)
	}
	// Under label the rule itself admits; the covered row is not the reason.
	setOwnerSetting(t, "")
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
	if err != nil || res.Decision.RuleID != RowOwnerLabel {
		t.Fatalf("under label the owner row must decide, not the covered value: %v %+v", err, res.Decision)
	}
}

// Item 3: nobody consumes a covered value in an unattended run or an agent
// process, and in a watched chat other text consumes it only under ask.
func TestCoveredValueIsNeverConsumedUnattended(t *testing.T) {
	dir := ackEnv(t, askOwner+"privacy_other_messages = \"ask\"\n")
	if err := Acknowledge(ownerAsk(t, dir, ownerEmailText).OccurrenceID); err != nil {
		t.Fatal(err)
	}
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "relayed"})
	if err != nil || res.Decision.RuleID != RowCoveredValue || res.Decision.Authorship != "relayed" {
		t.Fatalf("control: in the watched chat that approved it, ask is answered by the covered value: %v %+v", err, res.Decision)
	}
	for _, claim := range []string{"relayed", "owner_composed", "agent"} {
		_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: true})
		if r := refusal(err); r == nil || r.AckRequired || r.Result.Decision.RuleID != RowOtherAsk {
			t.Fatalf("claim %s: an unattended run consumed a covered value: %v", claim, err)
		}
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "relayed"})
	if r := refusal(err); r == nil || r.Result.Decision.RuleID != RowOtherAsk {
		t.Fatalf("an agent process consumed a covered value: %v", err)
	}
}
