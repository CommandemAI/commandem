package agents

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestSingleInvocationPostureHasNoTurnCap(t *testing.T) {
	if got := PostureFor("codex", false, "").SingleInvocation().OperativeCap; got != "none" {
		t.Errorf("codex runner posture cap = %q, want none (the runner has no turn cap)", got)
	}
	if got := PostureFor("codex", false, "").OperativeCap; got != "turns" {
		t.Errorf("autopilot/fan-out posture keeps turns (--max-turns), got %q", got)
	}
	if got := PostureFor("claude", false, "acceptEdits").SingleInvocation().OperativeCap; got != "budget" {
		t.Errorf("claude keeps its budget cap, got %q", got)
	}
}

func TestWindowsSandboxDimensionsRemainUnknownWithoutNativeEvidence(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "gemini", "antigravity"} {
		t.Run(agent, func(t *testing.T) {
			posture := postureForPlatform("windows", agent, false, "acceptEdits")
			receipt := Receipt{Posture: &posture}
			data, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			var view struct {
				Posture struct {
					Enforcement string            `json:"enforced_by"`
					Dimensions  map[string]string `json:"sandbox_dimensions"`
				}
			}
			if err := json.Unmarshal(data, &view); err != nil {
				t.Fatal(err)
			}
			for _, dimension := range []string{"filesystem_read", "filesystem_write", "network", "process_tree", "peer_processes"} {
				if got := view.Posture.Dimensions[dimension]; got != "unknown" {
					t.Errorf("%s = %q, want unknown until the Windows launcher is canaried", dimension, got)
				}
			}
			wantEnforcement := "unknown"
			if agent == "claude" {
				wantEnforcement = "deny_list"
			}
			if view.Posture.Enforcement != wantEnforcement {
				t.Errorf("enforced_by = %q, want %q", view.Posture.Enforcement, wantEnforcement)
			}
		})
	}
}

func TestNonWindowsReceiptsOmitSandboxDimensions(t *testing.T) {
	data, err := json.Marshal(postureForPlatform("darwin", "codex", false, ""))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, added := fields["sandbox_dimensions"]; added {
		t.Fatal("Windows-only dimensions unexpectedly changed the macOS receipt")
	}
	if got := string(fields["enforced_by"]); got != `"agent_sandbox"` {
		t.Errorf("macOS enforced_by = %s, want agent_sandbox", got)
	}
}

func TestAntigravityPostureKeepsDarwinSeatbeltOffLinux(t *testing.T) {
	if got := postureForPlatform("linux", "antigravity", false, ""); got.Enforcement != "unknown" || got.SandboxDimensions != nil {
		t.Fatalf("Linux Antigravity posture inherited host seatbelt: %+v", got)
	}
	want := "unknown"
	if sandbox.Available() {
		want = "kernel_sandbox"
	}
	if got := postureForPlatform("darwin", "antigravity", false, ""); got.Enforcement != want || got.SandboxDimensions != nil {
		t.Fatalf("Darwin Antigravity posture = %+v, want %s and no Windows dimensions", got, want)
	}
}
