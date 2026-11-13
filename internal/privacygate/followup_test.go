package privacygate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyreceipt"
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

// F2: an acknowledgement line is the owner's action in the app. A process
// whose chat input is not the owner's own stdio (shared-session transport,
// web) is offered no acknowledgement and cannot record one.
func TestAcknowledgeRequiresTheOwnerStdioSeam(t *testing.T) {
	dir := ackEnv(t, askOwner)
	onSeam := ownerAsk(t, dir, ownerEmailText)

	SetInputSeam(SeamOther)
	if err := Acknowledge(onSeam.OccurrenceID); err != ErrAckNotAllowed {
		t.Fatalf("an occurrence must not be acknowledged off the owner's stdio: %v", err)
	}
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "write to sam.lee@outlook.com", Authorship: "owner_composed"})
	off := refusal(err)
	if off == nil || off.Ackable {
		t.Fatalf("a refusal off the owner's stdio must not offer an acknowledgement: %v %+v", err, off)
	}
	if off.OccurrenceID != "" {
		if e := Acknowledge(off.OccurrenceID); e != ErrAckNotAllowed {
			t.Fatalf("off-seam ack = %v", e)
		}
	}

	for _, seam := range []Seam{SeamStdio, SeamTerminal} {
		SetInputSeam(seam)
		r := ownerAsk(t, dir, "ping pat.kim@yahoo.com please")
		if err := Acknowledge(r.OccurrenceID); err != nil {
			t.Fatalf("seam %d: the owner's own stdio must be able to acknowledge: %v", seam, err)
		}
		ResetAckMemory()
	}
}

// F2, legacy half: the chat verb's --privacy-ack (Request.ProcessAck) used to
// admit every reviewable decision of any text for the life of the process. It
// now needs a terminal on the chat's own stdin and covers ONE refused request:
// the first it admits, and that same request again.
func TestProcessAckNeedsATerminalAndCoversOneRequest(t *testing.T) {
	dir := ackEnv(t, askOwner)
	req := Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", ProcessAck: true}
	for _, seam := range []Seam{SeamOther, SeamStdio} {
		SetInputSeam(seam)
		if _, err := Check(req); refusal(err) == nil {
			t.Fatalf("seam %d: a process-scope ack was honoured without a terminal", seam)
		}
	}
	SetInputSeam(SeamTerminal)
	for i := 0; i < 2; i++ {
		if _, err := Check(req); err != nil {
			t.Fatalf("pass %d: a terminal's process-scope ack must admit its one request: %v", i, err)
		}
		rec, _ := privacyreceipt.Recent(1)
		if len(rec) != 1 || !rec[0].Acknowledged || rec[0].AckScope != "process" {
			t.Fatalf("pass %d: receipt must say ack_scope=process: %+v", i, rec)
		}
	}
	other := req
	other.Prompt = "now write to sam.lee@outlook.com"
	if _, err := Check(other); refusal(err) == nil {
		t.Fatal("the process-scope ack admitted a second, different request")
	}
	relayed := req
	relayed.Authorship = "relayed"
	setOwnerSetting(t, askOwner+"privacy_other_messages = \"ask\"\n")
	if _, err := Check(relayed); refusal(err) == nil {
		t.Fatal("the process-scope ack admitted the same text under another authorship")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	ResetAckMemory()
	if _, err := Check(req); refusal(err) == nil {
		t.Fatal("an agent process must never use the process-scope ack")
	}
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

// Item 4 (F3): in a confidential or restricted project whose posture is
// satisfied the posture rule admits the request. Personal data in the text
// that is sent must still be labelled and receipted (the disclosure
// invariant), for every authorship, whatever the two message settings say.
func TestSatisfiedPostureProjectStillLabelsPersonalDataSent(t *testing.T) {
	for _, class := range []string{"confidential", "restricted"} {
		for _, setting := range []string{"", "privacy_owner_messages = \"block\"\nprivacy_other_messages = \"block\"\n"} {
			for _, claim := range []string{"owner_composed", "relayed", "unknown"} {
				for _, unattended := range []bool{false, true} {
					dir := logOnlyEnv(t, "[privacy]\nclassification = \""+class+"\"\n", setting)
					// A workspace file with personal data is NOT text that was sent.
					if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("contact sam.lee@outlook.com\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					req := Request{WorkingDir: dir, Provider: "local", Prompt: "bill 4242424242424242 and " + ownerEmailText, Authorship: claim, Unattended: unattended}
					res, err := Check(req)
					if err != nil {
						t.Fatalf("%s: a satisfied posture admits the request: %v", class, err)
					}
					d := res.Decision
					if d.Decision != "allow" || !d.Labelled || d.RuleID != RowPostureLabel || d.RuleSource != SourceClassification ||
						d.Authorship != string(ResolveAuthorship(claim, unattended)) {
						t.Fatalf("%s %q claim %s unattended=%v: personal data went unlabelled: %+v", class, setting, claim, unattended, d)
					}
					if len(res.Categories) != 2 || res.Categories[0] != "email_address" || res.Categories[1] != "payment_card" {
						t.Fatalf("%s: categories must name what was sent, kinds only: %v", class, res.Categories)
					}
					rec, _ := privacyreceipt.Recent(1)
					if len(rec) != 1 || !rec[0].Labelled || rec[0].RuleID != RowPostureLabel || len(rec[0].Categories) != 2 {
						t.Fatalf("%s: the receipt must carry the label: %+v", class, rec)
					}
					// Clean text: the workspace file alone labels nothing.
					req.Prompt = "nothing personal here"
					res, err = Check(req)
					if err != nil || res.Decision.Labelled || len(res.Categories) != 0 {
						t.Fatalf("%s: a clean message was labelled for a workspace file: %v %+v", class, err, res.Decision)
					}
					// Carried context is text that is sent.
					req.CarriedContext = ownerEmailText
					res, err = Check(req)
					if err != nil || !res.Decision.Labelled || res.Decision.RuleID != RowPostureLabel {
						t.Fatalf("%s: carried personal data went unlabelled: %v %+v", class, err, res.Decision)
					}
				}
			}
		}
	}
}
