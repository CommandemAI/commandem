package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/localchat"
)

func TestInspectLocalToolGateUsesLiveValidationAndMatchers(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		call localchat.ToolCall
		want string
	}{
		{"floor", localchat.ToolCall{Name: "shell", Arguments: `{"command":"ssh host"}`}, "floor"},
		{"elevated", localchat.ToolCall{Name: "shell", Arguments: `{"command":"curl https://example.com"}`}, "elevated"},
		{"approval", localchat.ToolCall{Name: "shell", Arguments: `{"command":"go test ./..."}`}, "approval"},
		{"invalid", localchat.ToolCall{Name: "shell", Arguments: `{"command":""}`}, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := InspectLocalToolGate(root, tc.call)
			switch tc.want {
			case "floor":
				if !got.Valid || !got.Floor {
					t.Fatalf("got %+v", got)
				}
			case "elevated":
				if !got.Valid || !got.Elevated {
					t.Fatalf("got %+v", got)
				}
			case "approval":
				if !got.Valid || !got.RequiresApproval {
					t.Fatalf("got %+v", got)
				}
			case "invalid":
				if got.Valid {
					t.Fatalf("got %+v", got)
				}
			}
		})
	}
}
