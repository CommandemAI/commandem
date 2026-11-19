package privacygate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

// Owner decision 2026-11-13: "Log-only everywhere for personal data; refuse
// only credentials and projects I marked restricted". These tests pin both
// halves: what is now admitted with a label and a receipt, and what the owner's
// explicit markings still refuse.

var everyAuthorship = []string{"owner_composed", "owner_relayed", "automatic", "relayed", "agent", "unknown", ""}

// Constructed, Luhn-valid test number and an SSN-shaped value; not real data.
var softTexts = map[string]string{
	"email_address": ownerEmailText,
	"us_ssn":        "the form lists 536-90-4399 for the applicant",
	"payment_card":  "bill 4242424242424242 this month",
}

func logOnlyEnv(t *testing.T, manifest, setting string) string {
	t.Helper()
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	ownerSeam(t)
	dir := writeManifest(t, manifest)
	t.Setenv("COMMANDEM_SUPPORT_DIR", os.Getenv("COMMANDEM_HOME"))
	ResetAckMemory()
	t.Cleanup(ResetAckMemory)
	if setting != "" {
		setOwnerSetting(t, setting)
	}
	return dir
}

func TestLogOnlyAdmitsPersonalDataFromEveryAuthorshipWatchedOrUnattended(t *testing.T) {
	for kind, text := range softTexts {
		for _, claim := range everyAuthorship {
			for _, unattended := range []bool{false, true} {
				name := fmt.Sprintf("%s/%q/unattended=%v", kind, claim, unattended)
				dir := logOnlyEnv(t, "", "")
				res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: text, Authorship: claim, Unattended: unattended})
				if err != nil {
					t.Fatalf("%s: personal data must be admitted and logged, got %v", name, err)
				}
				d := res.Decision
				wantRule := RowLogOnly
				if !unattended && (claim == "owner_composed" || claim == "owner_relayed") {
					wantRule = RowOwnerLabel
				}
				if d.Decision != "allow" || !d.Labelled || d.RuleID != wantRule || d.RuleSource != SourceDefault {
					t.Fatalf("%s: decision = %+v, want labelled %s", name, d, wantRule)
				}
				if len(res.Categories) != 1 || res.Categories[0] != kind {
					t.Fatalf("%s: categories = %v", name, res.Categories)
				}
				rec, _ := privacyreceipt.Recent(1)
				if len(rec) != 1 || !rec[0].Labelled || rec[0].RuleID != wantRule || rec[0].Unattended != unattended ||
					rec[0].Authorship != string(ResolveAuthorship(claim, unattended)) ||
					len(rec[0].Categories) != 1 || rec[0].Categories[0] != kind {
					t.Fatalf("%s: every admitted finding needs a full receipt, got %+v", name, rec)
				}
			}
		}
	}
}

func TestLogOnlyAppliesInIncognitoAndToCarriedContext(t *testing.T) {
	dir := logOnlyEnv(t, "", "")
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", PrivacyMode: "incognito"})
	if err != nil || !res.Decision.Labelled {
		t.Fatalf("incognito must label, not refuse: err=%v %+v", err, res.Decision)
	}
	res, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: "hello", CarriedContext: ownerEmailText, Authorship: "owner_composed"})
	if err != nil || !res.Decision.Labelled || res.Decision.RuleID != RowLogOnly {
		t.Fatalf("carried context must be labelled under the non-owner rule: err=%v %+v", err, res.Decision)
	}
}

func TestLogOnlyReceiptFailureStillRefuses(t *testing.T) {
	dir := logOnlyEnv(t, "", "")
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(blocker, "under-a-file"))
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "relayed"}); err == nil {
		t.Fatal("an admitted finding with no receipt has no record at all; it must refuse")
	}
}

func TestCredentialRefusesForEveryAuthorshipAndSetting(t *testing.T) {
	secret := "AKIA" + strings.Repeat("7", 16)
	settings := []string{"", "privacy_owner_messages = \"label\"\nprivacy_other_messages = \"label\"\n",
		"privacy_owner_messages = \"ask\"\nprivacy_other_messages = \"ask\"\n",
		"privacy_owner_messages = \"block\"\nprivacy_other_messages = \"block\"\n"}
	for _, setting := range settings {
		for _, claim := range everyAuthorship {
			for _, unattended := range []bool{false, true} {
				dir := logOnlyEnv(t, "", setting)
				_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText + " token=" + secret,
					Authorship: claim, Unattended: unattended, Acknowledged: true})
				r := refusal(err)
				if r == nil || r.AckRequired || r.Ackable || r.OccurrenceID != "" || r.Result.Decision.Decision != "block" {
					t.Fatalf("setting %q claim %q unattended=%v: a credential must stay a hard block: %v", setting, claim, unattended, err)
				}
			}
		}
	}
}

func TestOwnerMarkedProjectsRefuseForEveryAuthorship(t *testing.T) {
	cases := []struct{ name, manifest, mode string }{
		{"restricted", "[privacy]\nclassification = \"restricted\"\n", ""},
		{"confidential", "[privacy]\nclassification = \"confidential\"\n", ""},
		{"minimum_posture", "[privacy]\nminimum_posture = \"attested_no_training\"\n", ""},
		{"strict_mode", "", "strict"},
	}
	for _, tc := range cases {
		for _, claim := range everyAuthorship {
			for _, unattended := range []bool{false, true} {
				dir := logOnlyEnv(t, tc.manifest, "")
				// provider claude: a consumer posture of unknown, so the marking bites.
				_, err := Check(Request{WorkingDir: dir, Provider: "claude", Prompt: ownerEmailText, Authorship: claim,
					Unattended: unattended, PrivacyMode: tc.mode})
				r := refusal(err)
				if r == nil || r.AckRequired || r.Result.Decision.Decision != "block" || r.Result.Decision.Labelled {
					t.Fatalf("%s claim %q unattended=%v: the owner's marking must still refuse: %v", tc.name, claim, unattended, err)
				}
			}
		}
	}
}

func TestOwnerConfiguredPatternsAndCategoriesStillRefuseForEveryAuthorship(t *testing.T) {
	for _, manifest := range []string{"[privacy]\ncategories = [\"customer_data\"]\n", "[privacy]\nsensitive_patterns = [\"projectx-[0-9]+\"]\n"} {
		for _, claim := range everyAuthorship {
			for _, unattended := range []bool{false, true} {
				dir := logOnlyEnv(t, manifest, "")
				res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "see projectx-42 and " + ownerEmailText, Authorship: claim, Unattended: unattended})
				if refusal(err) == nil || res.Decision.Labelled {
					t.Fatalf("%q claim %q unattended=%v: the owner's own configuration must still refuse: %v", manifest, claim, unattended, err)
				}
			}
		}
	}
}

// The opt-in stricter mode for text the owner did not write.
func TestOtherMessagesAskIsAckableOnlyInAWatchedChat(t *testing.T) {
	const ask = "privacy_other_messages = \"ask\"\n"
	for _, claim := range []string{"automatic", "relayed", "unknown", ""} {
		dir := logOnlyEnv(t, "", ask)
		req := Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim}
		_, err := Check(req)
		r := refusal(err)
		if r == nil || !r.AckRequired || !r.Ackable || r.OccurrenceID == "" || r.Result.Decision.RuleID != RowOtherAsk ||
			r.Result.Decision.RuleSource != SourceGlobal {
			t.Fatalf("claim %q: ask must refuse with an ackable occurrence in a watched chat: %v %+v", claim, err, r)
		}
		if err := Acknowledge(r.OccurrenceID); err != nil {
			t.Fatalf("claim %q: the owner's ack was refused: %v", claim, err)
		}
		res, err := Check(req)
		if err != nil || !res.Decision.Labelled || res.Decision.Authorship != string(ResolveAuthorship(claim, false)) {
			t.Fatalf("claim %q: the acknowledged resend must be admitted with its authorship unchanged: %v %+v", claim, err, res.Decision)
		}
		// Unattended: nobody is there to click.
		ResetAckMemory()
		_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: true})
		if r := refusal(err); r == nil || r.AckRequired || r.Ackable || r.OccurrenceID != "" {
			t.Fatalf("claim %q unattended: ask must refuse with no ack offered: %v %+v", claim, err, r)
		}
	}
	// The owner's own text is governed by privacy_owner_messages, not this key.
	dir := logOnlyEnv(t, "", ask)
	if res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed"}); err != nil || res.Decision.RuleID != RowOwnerLabel {
		t.Fatalf("owner text must keep its own rule: %v %+v", err, res.Decision)
	}
}

func TestOtherMessagesAskIsNotAckableFromAnAgentProcess(t *testing.T) {
	dir := logOnlyEnv(t, "", "privacy_other_messages = \"ask\"\n")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "owner_composed", Acknowledged: true})
	if r := refusal(err); r == nil || r.Ackable || r.OccurrenceID != "" || r.Result.Decision.Authorship != "agent" {
		t.Fatalf("an agent process must be refused under ask with no ack: %v %+v", err, r)
	}
}

func TestOtherMessagesBlockIsNeverAckable(t *testing.T) {
	for _, claim := range []string{"automatic", "relayed", "unknown", "agent"} {
		for _, unattended := range []bool{false, true} {
			dir := logOnlyEnv(t, "", "privacy_other_messages = \"block\"\n")
			_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: unattended})
			r := refusal(err)
			if r == nil || r.Ackable || r.Result.Decision.RuleID != RowOtherBlock {
				t.Fatalf("claim %q unattended=%v: block must refuse with no ack: %v %+v", claim, unattended, err, r)
			}
			if r.OccurrenceID != "" {
				if e := Acknowledge(r.OccurrenceID); e != ErrAckNotAllowed {
					t.Fatalf("block ack = %v", e)
				}
			}
		}
	}
}

func TestOtherMessagesProjectSettingBeatsGlobal(t *testing.T) {
	dir := logOnlyEnv(t, "", "privacy_other_messages = \"block\"\n[privacy_other_messages_projects]\nfixture = \"label\"\n")
	res, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: "relayed"})
	if err != nil || res.Decision.RuleID != RowLogOnly || res.Decision.RuleSource != SourceProject {
		t.Fatalf("project setting: %v %+v", err, res.Decision)
	}
}

// Owner text that also carries context the owner did not write takes the
// stricter of the two rules.
func TestMixedOwnerAndCarriedFindingsTakeTheStricterRule(t *testing.T) {
	dir := logOnlyEnv(t, "", "privacy_owner_messages = \"block\"\n")
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, CarriedContext: "cc sam.lee@outlook.com", Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Ackable || r.Result.Decision.RuleID != RowOwnerBlock {
		t.Fatalf("owner block must win over the default for carried context: %v %+v", err, r)
	}
	dir = logOnlyEnv(t, "", "privacy_other_messages = \"block\"\n")
	_, err = Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, CarriedContext: "cc sam.lee@outlook.com", Authorship: "owner_composed"})
	if r := refusal(err); r == nil || r.Ackable || r.Result.Decision.RuleID != RowOtherBlock {
		t.Fatalf("a block on non-owner text must win when carried context has a finding: %v %+v", err, r)
	}
}
