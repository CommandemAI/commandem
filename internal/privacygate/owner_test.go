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
	return writeManifest(t, "")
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

// CONTROL: an unattended request refuses the same text under every authorship
// claim, with no ack possible. Mutating applyOwnerContent to ignore Unattended
// and the agent-process check turns this red (verified, see the slice report).
func TestUnattendedSoftFindingStillRefuses(t *testing.T) {
	dir := ownerEnv(t)
	for _, claim := range []string{"owner_composed", "owner_relayed", "automatic", "agent", "unknown", ""} {
		for _, ack := range []bool{false, true} {
			_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: true, Acknowledged: ack})
			r := refusal(err)
			if r == nil || r.AckRequired {
				t.Fatalf("unattended claim=%q ack=%v: want a refusal with AckRequired=false, got %v", claim, ack, err)
			}
		}
	}
}

func TestAgentProcessCannotClaimOwnerOrAck(t *testing.T) {
	dir := ownerEnv(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "1")
			res, err := Decide(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
			if err != nil || res.Decision.Decision == "allow" || res.Decision.Labelled || res.Decision.Authorship != "agent" {
				t.Fatalf("agent process got owner treatment: err=%v %+v", err, res.Decision)
			}
			_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", Acknowledged: true})
			if refusal(err) == nil {
				t.Fatalf("an agent process must not be able to acknowledge: %v", err)
			}
		})
	}
}

func TestNonOwnerAuthorshipNeverGetsTheLabelPath(t *testing.T) {
	dir := ownerEnv(t)
	for _, claim := range []string{"automatic", "relayed", "agent", "unknown", "", "owner", "OWNER_COMPOSED", "root"} {
		res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim})
		r := refusal(err)
		if r == nil || !r.AckRequired || res.Decision.Labelled {
			t.Fatalf("claim %q: want require_ack refusal, got err=%v labelled=%v", claim, err, res.Decision.Labelled)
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

func TestOwnerLabelDoesNotWeakenStrictIncognitoOrCarriedContext(t *testing.T) {
	dir := ownerEnv(t)
	// strict: provider claude has an unknown consumer posture -> block.
	if _, err := Check(Request{WorkingDir: dir, Provider: "claude", Prompt: ownerEmailText, Authorship: "owner_composed", PrivacyMode: "strict"}); refusal(err) == nil || refusal(err).AckRequired {
		t.Fatalf("strict must still block: %v", err)
	}
	// incognito keeps today's reviewable refusal (standard mode only).
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", PrivacyMode: "incognito"}); refusal(err) == nil || !refusal(err).AckRequired {
		t.Fatalf("incognito must keep require_ack: %v", err)
	}
	// an email only in carried context is not the owner's text.
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "hello", CarriedContext: ownerEmailText, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("carried context must not be labelled away: %v", err)
	}
	// an email in both: still not admitted (one finding is not the owner's).
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, CarriedContext: ownerEmailText, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatalf("mixed owner and carried findings must refuse: %v", err)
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
