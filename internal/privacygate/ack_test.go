package privacygate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setOwnerSetting(t *testing.T, body string) {
	t.Helper()
	home := os.Getenv("COMMANDEM_HOME")
	if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ackEnv(t *testing.T, setting string) string {
	t.Helper()
	dir := ownerEnv(t) // sets COMMANDEM_HOME via writeManifest
	t.Setenv("COMMANDEM_SUPPORT_DIR", os.Getenv("COMMANDEM_HOME"))
	ResetAckMemory()
	t.Cleanup(ResetAckMemory)
	if setting != "" {
		setOwnerSetting(t, setting)
	}
	return dir
}

func TestOwnerRuleAskRequiresOneAckPerMatchedValue(t *testing.T) {
	dir := ackEnv(t, "privacy_owner_messages = \"ask\"\n")
	req := Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"}
	_, err := Check(req)
	r := refusal(err)
	if r == nil || !r.AckRequired || !r.Ackable || r.OccurrenceID == "" || r.Result.Decision.RuleID != RowOwnerAsk {
		t.Fatalf("ask must refuse with an ackable occurrence: %v %+v", err, r)
	}
	if len(r.Categories) != 1 || r.Categories[0] != "email_address" {
		t.Fatalf("categories = %v", r.Categories)
	}
	if err := Acknowledge(r.OccurrenceID); err != nil {
		t.Fatal(err)
	}
	// resend, and the same value moved to line 16 of a longer message, is covered
	moved := strings.Repeat("filler line\n", 15) + ownerEmailText
	for _, text := range []string{ownerEmailText, moved} {
		res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: text, Authorship: "owner_composed"})
		if err != nil || !res.Decision.Labelled || res.Decision.RuleID != RowCoveredValue {
			t.Fatalf("acknowledged value must be covered (err=%v %+v)", err, res.Decision)
		}
	}
	// a different address is not covered
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "write to someone.else@gmail.com", Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatal("a different value must prompt again")
	}
	// the same occurrence cannot be reused
	if err := Acknowledge(r.OccurrenceID); err != ErrAckUsed {
		t.Fatalf("reuse = %v", err)
	}
}

func TestAckRejectsForeignAndAgentProcess(t *testing.T) {
	dir := ackEnv(t, "privacy_owner_messages = \"ask\"\n")
	if err := Acknowledge("po-doesnotexist"); err != ErrAckUnknown {
		t.Fatalf("foreign id = %v", err)
	}
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
	id := refusal(err).OccurrenceID
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if err := Acknowledge(id); err != ErrAckNotAllowed {
		t.Fatalf("an agent process must not acknowledge: %v", err)
	}
}

func TestOwnerRuleBlockIsNotAnswerableOverTheProtocol(t *testing.T) {
	dir := ackEnv(t, "privacy_owner_messages = \"block\"\n")
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"})
	r := refusal(err)
	if r == nil || r.Ackable || r.Result.Decision.RuleID != RowOwnerBlock {
		t.Fatalf("block: %v %+v", err, r)
	}
	if r.OccurrenceID != "" {
		if e := Acknowledge(r.OccurrenceID); e != ErrAckNotAllowed {
			t.Fatalf("block ack = %v", e)
		}
	}
}

func TestOwnerRuleSourcesAndProjectBeatsGlobal(t *testing.T) {
	ackEnv(t, "privacy_owner_messages = \"block\"\n[privacy_owner_messages_projects]\nfixture = \"label\"\n")
	if rule, src := ownerRule("fixture"); rule != "label" || src != SourceProject {
		t.Fatalf("project = %s/%s", rule, src)
	}
	if rule, src := ownerRule("other"); rule != "block" || src != SourceGlobal {
		t.Fatalf("global = %s/%s", rule, src)
	}
	setOwnerSetting(t, "")
	if rule, src := ownerRule("other"); rule != "label" || src != SourceDefault {
		t.Fatalf("default = %s/%s", rule, src)
	}
	setOwnerSetting(t, "privacy_owner_messages = [oops\n")
	if rule, _ := ownerRule("other"); rule != "ask" {
		t.Fatalf("a corrupt settings file must fail to ask, got %s", rule)
	}
}

// An unattended request follows privacy_other_messages only: logged by
// default, refused with no occurrence under ask or block. The owner-text
// setting and an owner authorship claim change nothing for it.
func TestUnattendedFollowsOnlyTheOtherMessagesRule(t *testing.T) {
	for _, owner := range []string{"", "privacy_owner_messages = \"label\"\n", "privacy_owner_messages = \"ask\"\n", "privacy_owner_messages = \"block\"\n"} {
		for _, other := range []string{"", "label", "ask", "block"} {
			setting := owner
			if other != "" {
				setting += "privacy_other_messages = \"" + other + "\"\n"
			}
			dir := ackEnv(t, setting)
			for _, claim := range []string{"owner_composed", "owner_relayed"} {
				res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: true, Acknowledged: true})
				if other == "ask" || other == "block" {
					r := refusal(err)
					if r == nil || r.AckRequired || r.Ackable || r.OccurrenceID != "" {
						t.Fatalf("setting %q claim %s: unattended must refuse with no ack: %v", setting, claim, err)
					}
					continue
				}
				if err != nil || !res.Decision.Labelled || res.Decision.RuleID != RowLogOnly || res.Decision.Authorship != "agent" {
					t.Fatalf("setting %q claim %s: unattended must be logged under the non-owner rule: %v %+v", setting, claim, err, res.Decision)
				}
			}
		}
	}
}

func TestCredentialStillRefusesUnderEverySetting(t *testing.T) {
	secret := "AKIA" + strings.Repeat("7", 16)
	for _, setting := range []string{"", "privacy_owner_messages = \"label\"\n", "privacy_owner_messages = \"ask\"\n", "privacy_owner_messages = \"block\"\n"} {
		dir := ackEnv(t, setting)
		_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText + " " + secret, Authorship: "owner_composed"})
		if r := refusal(err); r == nil || r.AckRequired || r.OccurrenceID != "" {
			t.Fatalf("credential must stay a hard block: %v", err)
		}
	}
}
