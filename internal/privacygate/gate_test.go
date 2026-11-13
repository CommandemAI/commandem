package privacygate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \"fixture\"\n"+body), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheckBlocksBeforeCredentialEgressWithoutLeakingValue(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	secret := "AKIA" + strings.Repeat("7", 16)
	_, err := Check(Request{WorkingDir: t.TempDir(), Provider: "claude", Prompt: "token=" + secret, Unattended: true, OpaqueWorkspace: true})
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("expected refusal, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("refusal leaked matched credential")
	}
	if refusal.Result.Decision.FindingCount != 1 || refusal.AckRequired {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
	receipts, readErr := privacyreceipt.Recent(1)
	if readErr != nil || len(receipts) != 1 {
		t.Fatalf("read privacy receipt: count=%d err=%v", len(receipts), readErr)
	}
	receiptJSON, marshalErr := json.Marshal(receipts[0])
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if strings.Contains(string(receiptJSON), secret) || len(receipts[0].FindingDigests) != 1 {
		t.Fatalf("receipt must contain one digest and no matched value: %s", receiptJSON)
	}
	if receipts[0].Decision != "block" || receipts[0].FindingCounts["credential"] != 1 {
		t.Fatalf("receipt did not preserve the content-free decision: %+v", receipts[0])
	}
}

func TestCheckRequiresHumanAckButNeverAcceptsUnattendedAck(t *testing.T) {
	dir := writeManifest(t, "[privacy]\ncategories = [\"customer_data\"]\n")
	for _, tc := range []struct {
		name, provider                    string
		unattended, acknowledged, allowed bool
	}{
		{name: "interactive review", provider: "local", acknowledged: false},
		{name: "interactive acknowledged", provider: "local", acknowledged: true, allowed: true},
		{name: "unattended cannot ack", provider: "local", unattended: true, acknowledged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Check(Request{WorkingDir: dir, Provider: tc.provider, Unattended: tc.unattended, Acknowledged: tc.acknowledged})
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v err=%v", tc.allowed, err)
			}
		})
	}
}

func TestOpaqueRestrictedWorkspaceRequiresVerifiedPosture(t *testing.T) {
	dir := writeManifest(t, "[privacy]\nclassification = \"restricted\"\nrestricted_paths = [\"private/**\"]\n")
	result, err := Check(Request{WorkingDir: dir, Provider: "local", OpaqueWorkspace: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Scan.RestrictedContext || result.Decision.Decision != "allow" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestStrictPrivacyRequiresNoTrainingOrLocalPosture(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := writeManifest(t, "")
	_, err := Check(Request{WorkingDir: dir, Provider: "claude", PrivacyMode: "strict"})
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("unknown consumer Profile should be refused in strict mode: %v", err)
	}
	if refusal.Result.Decision.RequiredPosture != "attested_no_training" ||
		!strings.Contains(refusal.Result.Decision.Reason, "Strict Privacy") {
		t.Fatalf("strict refusal did not explain its stronger floor: %+v", refusal.Result.Decision)
	}
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", PrivacyMode: "strict"}); err != nil {
		t.Fatalf("local provider should satisfy strict mode: %v", err)
	}
}

func TestUnknownPrivacyModeFailsClosedBeforeLaunch(t *testing.T) {
	if _, err := Decide(Request{Provider: "local", PrivacyMode: "optimistic"}); err == nil || !strings.Contains(err.Error(), "invalid privacy mode") {
		t.Fatalf("unknown privacy mode accepted: %v", err)
	}
}

// 2026-09-24 mission 559: an unattended run's own APPROVED PLAN text quoted
// this repo's commit-trailer convention ("Co-Authored-By: ... <noreply@
// anthropic.com>"), and the local scan flagged that address as personal
// data, so the privacy gate refused to launch the run over its own approved
// plan. A bot's noreply address is not an individual's personal data.
func TestCheckAllowsAPlanQuotingItsOwnNoReplyCommitTrailer(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	plan := "Implement the feature.\n\nCo-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>\n"
	_, err := Check(Request{
		WorkingDir: t.TempDir(), Provider: "claude", Account: "default",
		Prompt: plan, Unattended: true,
	})
	if err != nil {
		t.Fatalf("plan quoting a noreply commit trailer was refused: %v", err)
	}
}

// Slice 1 instrument: the receipt records the real trigger and the resolved
// authorship, and an unattended or agent-process caller cannot claim owner.
func TestReceiptRecordsTriggerAndResolvedAuthorship(t *testing.T) {
	for _, tc := range []struct {
		name, declared, want string
		unattended           bool
		agentEnv             bool
	}{
		{name: "owner composed", declared: "owner_composed", want: "owner_composed"},
		{name: "missing is unknown", declared: "", want: "unknown"},
		{name: "garbage is unknown", declared: "root", want: "unknown"},
		{name: "unattended forced to agent", declared: "owner_composed", want: "agent", unattended: true},
		{name: "agent env forced to agent", declared: "owner_composed", want: "agent", agentEnv: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			if tc.agentEnv {
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			} else {
				t.Setenv("COMMANDEM_AGENT_RUN", "")
				t.Setenv("COMMANDEM_PLUGIN", "")
			}
			if _, err := Check(Request{WorkingDir: t.TempDir(), Provider: "local", Prompt: "hello",
				TriggerKind: TriggerChatTurn, Authorship: tc.declared, Unattended: tc.unattended}); err != nil {
				t.Fatal(err)
			}
			got, _ := privacyreceipt.Recent(1)
			if len(got) != 1 || got[0].TriggerKind != TriggerChatTurn || got[0].Authorship != tc.want {
				t.Fatalf("receipt trigger/authorship = %+v, want chat_turn/%s", got, tc.want)
			}
		})
	}
}
