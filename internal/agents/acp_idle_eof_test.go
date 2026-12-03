package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestACPPeerIdleEOFFixture(t *testing.T) {
	kind := os.Getenv("COMMANDEM_TEST_ACP_IDLE_EOF")
	if kind == "" {
		return
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	stdoutClosed := false
	for {
		var req acpRPC
		if err := dec.Decode(&req); err != nil {
			if err == io.EOF {
				os.Exit(0)
			}
			os.Exit(2)
		}
		if req.Method == "fixture/closeStdout" && kind == "initial" {
			// Keep stdin open: the closed stream is the only evidence that
			// this otherwise live child cannot receive another owned turn.
			if os.Stdout.Close() != nil {
				os.Exit(3)
			}
			stdoutClosed = true
			continue
		}
		if stdoutClosed {
			_ = os.WriteFile(os.Getenv("COMMANDEM_TEST_ACP_STALE_WRITE"), []byte(req.Method), 0600)
			os.Exit(4)
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": 1,
				"agentCapabilities": map[string]any{
					"loadSession":        true,
					"promptCapabilities": map[string]bool{"image": kind == "initial"},
				},
			}
		case "session/new":
			if kind != "initial" {
				os.Exit(5)
			}
			result = map[string]string{"sessionId": "idle-session"}
		case "session/load":
			var params struct {
				SessionID string `json:"sessionId"`
			}
			if kind != "replacement" || json.Unmarshal(req.Params, &params) != nil || params.SessionID != "idle-session" {
				os.Exit(6)
			}
			result = map[string]any{}
		case "session/prompt":
			result = map[string]string{"stopReason": "end_turn"}
		default:
			os.Exit(7)
		}
		if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
			os.Exit(8)
		}
	}
}

func TestACPPeerIdleEOFNegotiatesReplacementBeforeNextPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	stalePath := root + "/stale-prompt"
	starts := 0
	cfg := acpConfig{
		provider: "acp:idle-fixture", display: "Idle fixture", requireLoadCapability: true,
		buildCommand: func(ctx context.Context, _ ChatOpts) (*exec.Cmd, func(), error) {
			starts++
			var kind string
			switch starts {
			case 1:
				kind = "initial"
			case 2:
				kind = "replacement"
			default:
				return nil, nil, fmt.Errorf("unexpected ACP spawn %d", starts)
			}
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestACPPeerIdleEOFFixture$")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "COMMANDEM_TEST_ACP_IDLE_EOF="+kind, "COMMANDEM_TEST_ACP_STALE_WRITE="+stalePath)
			return cmd, func() {}, nil
		},
	}
	events := make(chan ChatEvent, 8)
	owner := &acpPeerOwner{ctx: ctx}
	defer owner.close()
	opts := ChatOpts{
		WorkingDir: root, Account: "fixture", acpPeerOwner: owner,
		acpCapabilityEmit: func(e ChatEvent) { events <- e },
	}
	emit := func(ChatEvent) {}
	wantCapability := func(want bool) {
		t.Helper()
		select {
		case got := <-events:
			if got.Event != "capabilities" || got.Session != "idle-session" || got.Provider != cfg.provider ||
				got.Account != "fixture" || got.ImagesAvailable == nil || *got.ImagesAvailable != want {
				t.Fatalf("unexpected capability %+v, want images available %t", got, want)
			}
		case <-ctx.Done():
			t.Fatalf("no capability %t after peer transition", want)
		}
	}
	sid, err := runACPApprovalTurn(ctx, cfg, opts, "", "first", emit)
	if err != nil || sid != "idle-session" || owner.peer == nil {
		t.Fatalf("first prompt did not establish an owned session: %q, %v", sid, err)
	}
	wantCapability(true)
	if err := owner.peer.enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "fixture/closeStdout"}); err != nil {
		t.Fatal(err)
	}
	wantCapability(false)

	next, err := runACPApprovalTurn(ctx, cfg, opts, sid, "second", emit)
	if err != nil || next != sid || starts != 2 {
		t.Fatalf("next prompt did not renegotiate after idle EOF: session=%q, starts=%d, err=%v", next, starts, err)
	}
	wantCapability(false)
	if data, err := os.ReadFile(stalePath); err == nil || !os.IsNotExist(err) {
		t.Fatalf("request reached the old peer after EOF: %q, %v", data, err)
	}
}
