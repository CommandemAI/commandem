package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/mcpelicitation"
)

func TestCodexMCPElicitationRejectsStaleInvalidAndStandingAnswers(t *testing.T) {
	codexMCPElicitationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 8)
	confirms, notices, resolved := 0, 0, 0
	answer := ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}, "owned-thread", "fixture", func(e ChatEvent) {
		switch e.Event {
		case "confirm":
			confirms++
			if confirms != 1 {
				return
			}
			good := json.RawMessage(`{"approved":false,"detail":"summary"}`)
			decisions <- decisionLine{ConfirmID: "stale", Decision: "allow", ElicitationContent: good}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Scope: "session", ElicitationContent: good}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Pattern: "*", ElicitationContent: good}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", ElicitationContent: json.RawMessage(`{"approved":"false","detail":"summary"}`)}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", ElicitationContent: good}
		case "notice":
			if !isCodexSandboxDisclosure(e.Text) {
				notices++
			}
		case "confirm_resolved":
			resolved++
		case "message":
			answer = e.Text
		}
	})
	if err != nil || notices != 4 || confirms != 4 || resolved != 1 || !strings.Contains(answer, `"approved":false`) || !strings.Contains(answer, `"action":"accept"`) {
		t.Fatalf("stale/retained/type fences failed: confirms=%d notices=%d resolved=%d answer=%q err=%v", confirms, notices, resolved, answer, err)
	}
}

func TestCodexMCPElicitationUnsupportedRequestsStayVisible(t *testing.T) {
	for _, kind := range []string{"unsupported", "verification"} {
		t.Run(kind, func(t *testing.T) {
			codexMCPElicitationFixture(t)
			t.Setenv("COMMANDEM_MCP_CASE", kind)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			decisions := make(chan decisionLine, 4)
			confirms, notices := 0, 0
			answer := ""
			_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalDecisions: decisions}, "owned-thread", "fixture", func(e ChatEvent) {
				if e.Event == "confirm" {
					confirms++
					if e.Elicitation == nil || e.Elicitation.UnsupportedReason == "" {
						t.Error("unsupported request disappeared or became acceptable")
					}
					if confirms == 1 {
						decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", ElicitationContent: json.RawMessage(`{}`)}
						decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "cancel"}
					}
				}
				if e.Event == "notice" && !isCodexSandboxDisclosure(e.Text) {
					notices++
				}
				if e.Event == "message" {
					answer = e.Text
				}
			})
			if err != nil || confirms != 2 || notices != 1 || !strings.Contains(answer, `"action":"cancel"`) {
				t.Fatalf("unsupported accept was not refused before explicit Cancel: confirms=%d notices=%d answer=%q err=%v", confirms, notices, answer, err)
			}
		})
	}
}

func TestCodexMCPElicitationForeignAndMalformedCancelWithoutCard(t *testing.T) {
	for _, kind := range []string{"foreign", "wrong-turn", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			codexMCPElicitationFixture(t)
			t.Setenv("COMMANDEM_MCP_CASE", kind)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			confirms := 0
			answer := ""
			_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}, "owned-thread", "fixture", func(e ChatEvent) {
				if e.Event == "confirm" {
					confirms++
				}
				if e.Event == "message" {
					answer = e.Text
				}
			})
			if err != nil || confirms != 0 || !strings.Contains(answer, `"action":"cancel"`) {
				t.Fatalf("foreign/malformed request gained authority: confirms=%d answer=%q err=%v", confirms, answer, err)
			}
		})
	}
}

func TestCodexMCPElicitationURLExplicitAcknowledgment(t *testing.T) {
	codexMCPElicitationFixture(t)
	t.Setenv("COMMANDEM_MCP_CASE", "url")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	answer := ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}, "owned-thread", "fixture", func(e ChatEvent) {
		if e.Event == "confirm" {
			if e.Elicitation == nil || e.Elicitation.URL != "https://example.invalid/approval" {
				t.Error("URL request lost its address")
			}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow"}
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || !strings.Contains(answer, `"action":"accept","content":null`) {
		t.Fatalf("URL acknowledgement wrong: %q %v", answer, err)
	}
}

func TestCodexMCPElicitationTimeoutCancelsAndResumesProvider(t *testing.T) {
	codexMCPElicitationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	confirms, resolved := 0, 0
	answer := ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalTimeout: time.Millisecond}, "owned-thread", "fixture", func(e ChatEvent) {
		if e.Event == "confirm" {
			confirms++
		}
		if e.Event == "confirm_resolved" {
			resolved++
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || confirms != 1 || resolved != 1 || !strings.Contains(answer, `"action":"cancel"`) {
		t.Fatalf("MCP timeout did not cancel/balance: confirms=%d resolved=%d answer=%q err=%v", confirms, resolved, answer, err)
	}
}

func TestCodexMCPElicitationProviderResolutionBalancesWithoutReply(t *testing.T) {
	codexMCPElicitationFixture(t)
	t.Setenv("COMMANDEM_MCP_CASE", "resolved")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	confirms, resolved := 0, 0
	answer := ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, "owned-thread", "fixture", func(e ChatEvent) {
		if e.Event == "confirm" {
			confirms++
		}
		if e.Event == "confirm_resolved" {
			resolved++
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || confirms != 1 || resolved != 1 || answer != `fixture-response:{"provider_resolved":true}` {
		t.Fatalf("provider resolution failed: confirms=%d resolved=%d answer=%q err=%v", confirms, resolved, answer, err)
	}
}

func TestCodexMCPElicitationDuplicateIDsFailBeforeAnyMethodReply(t *testing.T) {
	for _, kind := range []string{"duplicate-mcp", "duplicate-command", "duplicate-unknown"} {
		t.Run(kind, func(t *testing.T) {
			codexMCPElicitationFixture(t)
			t.Setenv("COMMANDEM_MCP_CASE", kind)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			confirms, resolved := 0, 0
			_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, "owned-thread", "fixture", func(e ChatEvent) {
				if e.Event == "confirm" {
					confirms++
				}
				if e.Event == "confirm_resolved" {
					resolved++
				}
			})
			if err == nil || !strings.Contains(err.Error(), "repeated a pending approval request ID") || confirms != 1 || resolved != 1 {
				t.Fatalf("duplicate escaped fence: confirms=%d resolved=%d err=%v", confirms, resolved, err)
			}
		})
	}
}

func TestCodexMCPElicitationNotMirroredAsCommandGrant(t *testing.T) {
	codexMCPElicitationFixture(t)
	b, err := newProviderApprovalBridge("fixture-project", false, time.Second, make(chan decisionLine, 1))
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	b.observe(ChatEvent{Event: "confirm", ConfirmID: "mcp", Elicitation: &mcpelicitation.Request{Mode: "form"}})
	b.observe(ChatEvent{Event: "confirm_resolved", ConfirmID: "mcp"})
	b.mu.Lock()
	if len(b.seen) != 0 || len(b.nonces) != 0 || len(b.ops) != 0 {
		t.Error("typed MCP response entered command grant registry")
	}
	b.mu.Unlock()
	b.observe(ChatEvent{Event: "confirm", ConfirmID: "command", Tool: "Bash"})
	b.mu.Lock()
	if len(b.seen) != 1 || b.nonces["command"] == "" {
		t.Error("ordinary command lost registry routing")
	}
	b.mu.Unlock()
}

func TestCodexMCPElicitationMixedQueuePreservesResponseKinds(t *testing.T) {
	codexMCPElicitationFixture(t)
	t.Setenv("COMMANDEM_MCP_CASE", "mixed")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 4)
	var tools []string
	resolved := 0
	answer := ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}, "owned-thread", "fixture", func(e ChatEvent) {
		if e.Event == "confirm" {
			tools = append(tools, e.Tool)
			if e.Elicitation != nil {
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "cancel"}
			} else {
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
			}
		}
		if e.Event == "confirm_resolved" {
			resolved++
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || strings.Join(tools, ",") != "MCP,Bash" || resolved != 2 || !strings.Contains(answer, `"action":"cancel"`) || !strings.Contains(answer, `"decision":"decline"`) {
		t.Fatalf("mixed queue lost ordering or response kinds: tools=%v resolved=%d answer=%q err=%v", tools, resolved, answer, err)
	}
}

func TestCodexMCPElicitationPendingLimitIsFinite(t *testing.T) {
	codexMCPElicitationFixture(t)
	t.Setenv("COMMANDEM_MCP_CASE", "batch")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	confirms, resolved := 0, 0
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, "owned-thread", "fixture", func(e ChatEvent) {
		if e.Event == "confirm" {
			confirms++
		}
		if e.Event == "confirm_resolved" {
			resolved++
		}
	})
	if err == nil || !strings.Contains(err.Error(), "pending approval limit exceeded") || confirms != 1 || resolved != 16 {
		t.Fatalf("pending queue was not bounded/retired: confirms=%d resolved=%d err=%v", confirms, resolved, err)
	}
}
