package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func TestAuthFailureNoticeAttributionAndOneSink(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	p, err := agentaccount.Add("claude", "work.B")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("claude", "work.C")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, profile, source, home, want string }{
		{"bound", "work.B", "flag", p.Home, "work.B"},
		{"other-profile", "work.C", "flag", other.Home, "work.C"},
		{"wrong-profile-home", "work.B", "flag", other.Home, ""},
		{"registry-proof-selector-unknown", "work.B", "registry_home", p.Home, "work.B"},
		{"same-clean-different-string", "work.B", "flag", p.Home + "/.", ""},
		{"inherited-named", "default", "env", p.Home, "work.B"},
		{"otherhome", "work.B", "flag", t.TempDir(), ""},
		{"legacy", "work.B", "", p.Home, ""},
		{"future", "work.B", "future", p.Home, ""},
		{"literalenv", "env", "env", p.Home, ""},
		{"defaultoverride", "default", "default", p.Home, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := authFailureNotice("claude", tc.profile, tc.source, tc.home)
			if tc.source == "registry_home" && n.Source != "unknown" {
				t.Fatalf("invented selector: %+v", n)
			}
			if n.Profile != tc.want {
				t.Fatalf("%+v want %q", n, tc.want)
			}
			if tc.want != "" && !strings.Contains(n.Remedy(), "--account "+tc.want) {
				t.Fatal(n.Remedy())
			}
			if tc.want == "" && !strings.Contains(n.Remedy(), "unknown") {
				t.Fatal(n.Remedy())
			}
		})
	}
	old, typed := OnAuthFailure, OnAuthFailureNotice
	defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
	legacy, calls := 0, 0
	OnAuthFailure = func(string, string) { legacy++ }
	OnAuthFailureNotice = func(n AuthFailureNotice) {
		calls++
		b, _ := json.Marshal(n)
		if strings.Contains(string(b), "sk-secret") {
			t.Fatal(string(b))
		}
	}
	emitFinalAuthFailure("claude", ChatOpts{Account: "work.B", AccountSource: "flag", AgentHome: p.Home}, "authentication_error sk-secret user@example.test")
	if calls != 1 || legacy != 0 {
		t.Fatalf("typed %d legacy %d", calls, legacy)
	}
}

func TestAuthFailureFinalDiagnosticOpposites(t *testing.T) {
	old, typed := OnAuthFailure, OnAuthFailureNotice
	defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
	OnAuthFailure = nil
	for _, tc := range []struct {
		agent, detail string
		want          bool
	}{
		{"codex", "authentication_error: expired", true},
		{"gemini", "Authentication required.", true},
		{"gemini", "unauthorized_client", true},
		{"gemini", "unsupported_client", true},
		{"gemini", "API key is missing", true},
		{"claude", "connection reset", false},
		{"claude", "quota: authentication_error", false},
		{"codex", "rate limit: authentication_error", false},
		{"claude", "overloaded", false},
		{"future", "authentication_error", false},
	} {
		t.Run(tc.agent+tc.detail, func(t *testing.T) {
			calls := 0
			OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
			n := emitFinalAuthFailure(tc.agent, ChatOpts{}, tc.detail)
			if (n != nil) != tc.want || calls != btoiAuth(tc.want) {
				t.Fatalf("notice=%+v calls=%d", n, calls)
			}
			if n != nil && n.Reason == "oauth_client_unsupported" && strings.Contains(n.Remedy(), "--sign-in") {
				t.Fatal(n.Remedy())
			}
		})
	}
}
func btoiAuth(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestAuthFailureFinalNativeCauseIgnoresOuterCapacityText(t *testing.T) {
	old, typed := OnAuthFailure, OnAuthFailureNotice
	defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
	OnAuthFailure = nil
	for _, state := range []codexTurnAdmission{codexTurnRejected, codexTurnAdmitted} {
		calls := 0
		OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
		var cause error = &codexRPCRejection{message: "Codex turn/start: authentication_error: final credential expired"}
		if state == codexTurnAdmitted {
			cause = fmt.Errorf("Codex turn failed: authentication_error: final credential expired")
		}
		native := &codexTurnAdmissionFailure{state: state, cause: cause}
		outer := fmt.Errorf("earlier recovered model overloaded capacity diagnostic; final: %w", native)
		detail := finalProviderDiagnostic(outer)
		if detail != cause.Error() {
			t.Fatalf("wrong final cause %q want %q", detail, cause.Error())
		}
		emitFinalAuthFailure("codex", ChatOpts{}, detail)
		if calls != 1 {
			t.Fatalf("earlier outer capacity hid final native auth: %d", calls)
		}
	}
	for _, err := range []error{fmt.Errorf("local path authentication_error"), fmt.Errorf("local wrapper: %w", &ErrBusy{Project: "authentication_error"})} {
		if detail := finalProviderDiagnostic(err); detail != "" {
			t.Fatalf("local diagnostic acquired native proof: %q", detail)
		}
	}
}

func TestAuthFailurePrivateOriginPreservesWireAndCause(t *testing.T) {
	before := ChatEvent{Event: "error", Message: "authentication_error"}
	after := before
	after.providerTerminal = true
	after.ownerTerminal = true
	b1, _ := json.Marshal(before)
	b2, _ := json.Marshal(after)
	if string(b1) != string(b2) {
		t.Fatalf("private metadata changed public JSON: %s %s", b1, b2)
	}
	cause := errors.New("fixed native diagnostic")
	wrapped := nativeProviderFailure(cause, "native detail")
	if wrapped.Error() != cause.Error() || !errors.Is(wrapped, cause) {
		t.Fatal("diagnostic/cause changed")
	}
}
