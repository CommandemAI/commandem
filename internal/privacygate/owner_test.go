package privacygate

import (
	"errors"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

const ownerEmailText = "please email jane.doe@gmail.com about the invoice"

func ownerEnv(t *testing.T) string {
	t.Helper()
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	ownerSeam(t)
	return writeManifest(t, "")
}

// ownerSeam declares the owner app's stdio for one test: where an
// acknowledgement line is accepted. Tests of the other seams set their own.
func ownerSeam(t *testing.T) {
	t.Helper()
	SetInputSeam(SeamStdio)
	t.Cleanup(func() { SetInputSeam(SeamOther) })
}

func refusal(err error) *Refusal {
	var r *Refusal
	if errors.As(err, &r) {
		return r
	}
	return nil
}

func TestOwnerComposedPersonalDataAllowsWithLabel(t *testing.T) {
	dir := ownerEnv(t)
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", TriggerKind: TriggerChatTurn})
	if err != nil {
		t.Fatalf("owner-composed email must be admitted: %v", err)
	}
	d := res.Decision
	if d.Decision != "allow" || !d.Labelled || d.InsertedContent || d.RuleID != RowOwnerLabel || d.RuleSource != SourceDefault {
		t.Fatalf("decision = %+v", d)
	}
	if len(res.Categories) != 1 || res.Categories[0] != "email_address" {
		t.Fatalf("categories = %v", res.Categories)
	}
	rec, _ := privacyreceipt.Recent(1)
	if len(rec) != 1 || !rec[0].Labelled || rec[0].Authorship != "owner_composed" || rec[0].RuleID != RowOwnerLabel {
		t.Fatalf("receipt = %+v", rec)
	}
	for _, v := range []string{"jane.doe", "gmail"} {
		if strings.Contains(strings.Join(res.Categories, ","), v) {
			t.Fatal("label must be content-free")
		}
	}
}

func TestOwnerRelayedLabelsAsInsertedContent(t *testing.T) {
	dir := ownerEnv(t)
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_relayed"})
	if err != nil || !res.Decision.Labelled || !res.Decision.InsertedContent {
		t.Fatalf("owner_relayed: err=%v decision=%+v", err, res.Decision)
	}
}

// An agent process (agent run or plugin) is never the owner: whatever it
// claims it resolves to agent, takes the non-owner rule, and its --privacy-ack
// is ignored when that rule asks.
func TestAgentProcessCannotClaimOwnerOrAck(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			dir := logOnlyEnv(t, "", "")
			t.Setenv(env, "1")
			res, err := Decide(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_relayed"})
			if err != nil || res.Decision.Authorship != "agent" || res.Decision.RuleID != RowLogOnly || res.Decision.InsertedContent {
				t.Fatalf("agent process got owner treatment: err=%v %+v", err, res.Decision)
			}
			setOwnerSetting(t, "privacy_owner_messages = \"label\"\nprivacy_other_messages = \"ask\"\n")
			_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", Acknowledged: true})
			if r := refusal(err); r == nil || r.Ackable {
				t.Fatalf("an agent process must not be able to acknowledge: %v", err)
			}
		})
	}
}

// A claim that is not exactly an owner value never takes the owner rule: it is
// logged under the non-owner default, and refused when that rule is stricter
// even while the owner rule is label.
func TestNonOwnerAuthorshipNeverTakesTheOwnerRule(t *testing.T) {
	for _, claim := range []string{"automatic", "relayed", "agent", "unknown", "", "owner", "OWNER_COMPOSED", "root"} {
		dir := logOnlyEnv(t, "", "")
		res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim})
		if err != nil || res.Decision.RuleID != RowLogOnly || res.Decision.InsertedContent {
			t.Fatalf("claim %q: want the non-owner log-only rule, got err=%v %+v", claim, err, res.Decision)
		}
		setOwnerSetting(t, "privacy_owner_messages = \"label\"\nprivacy_other_messages = \"block\"\n")
		if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim}); refusal(err) == nil {
			t.Fatalf("claim %q slipped past a block on non-owner text", claim)
		}
	}
}

func TestCredentialInOwnerTextStillRefuses(t *testing.T) {
	dir := ownerEnv(t)
	secret := "AKIA" + strings.Repeat("7", 16)
	for _, claim := range []string{"owner_composed", "owner_relayed"} {
		_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText + " token=" + secret, Authorship: claim, Acknowledged: true})
		r := refusal(err)
		if r == nil || r.AckRequired || r.Result.Decision.Decision != "block" {
			t.Fatalf("credential must stay a hard block (claim %s): %v", claim, err)
		}
	}
}

func TestLabelDoesNotWeakenStrictAndCarriedContextIsNotOwnerText(t *testing.T) {
	dir := logOnlyEnv(t, "", "")
	// strict: provider claude has an unknown consumer posture -> block.
	if _, err := Check(Request{WorkingDir: dir, Provider: "claude", Prompt: ownerEmailText, Authorship: "owner_composed", PrivacyMode: "strict"}); refusal(err) == nil || refusal(err).AckRequired {
		t.Fatalf("strict must still block: %v", err)
	}
	// An email only in carried context is not the owner's text: with a stricter
	// rule for non-owner text it refuses even though the owner rule is label.
	setOwnerSetting(t, "privacy_owner_messages = \"label\"\nprivacy_other_messages = \"ask\"\n")
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "hello", CarriedContext: ownerEmailText, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("carried context must not be labelled away as the owner's: %v", err)
	}
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, CarriedContext: "cc sam.lee@outlook.com", Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("mixed owner and carried findings must take the stricter rule: %v", err)
	}
}

func TestOwnerLabelNeverCoversHardFindingsOrDeclaredCategories(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	declared := writeManifest(t, "[privacy]\ncategories = [\"customer_data\"]\n")
	if _, err := Check(Request{WorkingDir: declared, Provider: "local", Prompt: "hi", Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("declared categories keep their refusal: %v", err)
	}
	pat := writeManifest(t, "[privacy]\nsensitive_patterns = [\"projectx-[0-9]+\"]\n")
	if _, err := Check(Request{WorkingDir: pat, Provider: "local", Prompt: "see projectx-42 and " + ownerEmailText, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("operator patterns keep their refusal: %v", err)
	}
}

func init() {
	// Default every test in this package to a clean owner setting; individual
	// tests that exercise settings write their own file.
}
