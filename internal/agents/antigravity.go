package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/CommandemAI/commandem/internal/agymodel"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// Antigravity's headless stream has no interactive permission protocol.
// Never translate Guarded auto into its blanket permission bypass.
type antigravityAgent struct{}

func (*antigravityAgent) Name() string { return "antigravity" }
func (a *antigravityAgent) Command(ctx context.Context, dir, resume, prompt, model, mode, effort string) *exec.Cmd {
	return a.commandAt(ctx, "", dir, resume, prompt, model, mode, effort)
}

func (*antigravityAgent) commandAt(ctx context.Context, home, dir, resume, prompt, model, mode, effort string) *exec.Cmd {
	if capped := capUnattendedMode(mode); mode != capped {
		var roots []string
		profile := "seatbelt"
		if sb, ok := ctx.Value(antigravitySeatbeltKey{}).(antigravitySeatbelt); ok {
			roots = sb.writable
		} else {
			profile = "native-sandbox"
		}
		disc := sandbox.SpawnDisclosure{
			Mode:          capped,
			Profile:       profile,
			WritableRoots: roots,
			ApprovalGate:  "none",
		}
		fmt.Fprintln(os.Stderr, disc.Notice())
		mode = capped
	}
	args := []string{"--output-format", "stream-json", "--disable-slash-commands"}
	if mode == "" || mode == "default" || mode == "plan" || mode == "acceptEdits" {
		worktree.MarkConfined(dir) // --sandbox: capture git runs confined too
	}
	switch mode {
	case "", "default":
		args = append(args, "--sandbox")
	case "plan":
		// agy's own --mode plan is inert while slash commands are disabled
		// (live retest 2026-11-10), so it is NOT passed and never counts as
		// the enforcement: Commandem's PreToolUse gate (runAntigravityPlanTurn)
		// denies every mutation. --sandbox stays as a second layer.
		args = append(args, "--sandbox")
	case "acceptEdits":
		args = append(args, "--sandbox", "--mode", "accept-edits")
	case "bypassPermissions":
		// Explicit Full access is Antigravity's only headless posture that can
		// answer every native tool confirmation. It is never inferred from
		// Commandem's autonomy tier: the user must select this mode directly.
		args = append(args, "--dangerously-skip-permissions")
	default:
		cmd := antigravitybin.CommandAt(ctx, home)
		cmd.Err = fmt.Errorf("Antigravity supports default, plan, acceptEdits, or bypassPermissions; %q cannot be enforced by its headless interface", mode)
		return cmd
	}
	if resume != "" {
		args = append(args, "--conversation", resume)
	} else {
		// Print mode otherwise opens Antigravity's global scratch project even
		// though the process cwd is the registered repository. Create the native
		// project from cwd so its file tools operate on the Commandem project.
		args = append(args, "--new-project")
	}
	if model != "" && model != "default" {
		args = append(args, "--model", model)
	}
	if effort != "" && effort != "default" {
		args = append(args, "--effort", effort)
	}
	args = antigravityPrintArgs(args, prompt)
	cmd := antigravitybin.CommandAt(ctx, home, args...)
	cmd.Dir = dir
	return confineAntigravityCommand(ctx, cmd)
}

func (*antigravityAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var v struct {
		Event        string `json:"event"`
		Conversation string `json:"conversation_id"`
		Step         struct {
			Conversation string `json:"conversation_id"`
			Index        int    `json:"step_index"`
			State        string `json:"state"`
			Type         string `json:"step_type"`
			Delta        string `json:"text_delta"`
			Tool         string `json:"tool_name"`
			Info         struct {
				Name       string          `json:"name"`
				Parameters json.RawMessage `json:"parameters"`
				Output     string          `json:"output"`
				Error      json.RawMessage `json:"error"`
			} `json:"tool_info"`
		} `json:"step_update"`
		Result struct {
			Conversation string `json:"conversation_id"`
			Status       string `json:"status"`
			Response     string `json:"response"`
			Error        string `json:"error"`
		} `json:"result"`
	}
	if json.Unmarshal(line, &v) != nil {
		return nil, ""
	}
	ts := now.UTC().Format(time.RFC3339)
	switch v.Event {
	case "init":
		return nil, v.Conversation
	case "step_update":
		s := v.Step
		if s.Type == "agent_response" && s.Delta != "" {
			return []ChatEvent{{Event: "delta", Ts: ts, Text: s.Delta}}, s.Conversation
		}
		if s.Type == "tool" {
			name := s.Tool
			if name == "" {
				name = s.Info.Name
			}
			id := fmt.Sprintf("agy-%s-%d", s.Conversation, s.Index)
			if s.State != "DONE" {
				if name == "" {
					return nil, s.Conversation
				}
				return []ChatEvent{{Event: "tool_attempt", Ts: ts, Tool: name, ToolID: id,
					ToolInput: cappedToolText(string(s.Info.Parameters))}}, s.Conversation
			}
			failed := len(s.Info.Error) > 0 && string(s.Info.Error) != "null"
			output := s.Info.Output
			if failed {
				output += "\n" + string(s.Info.Error)
			}
			return []ChatEvent{
				{Event: "tool", Ts: ts, Tool: name, ToolID: id, ToolInput: cappedToolText(string(s.Info.Parameters))},
				{Event: "tool_result", Ts: ts, Tool: name, ToolID: id, Text: cappedToolText(output), ToolError: failed},
			}, s.Conversation
		}
	case "result":
		r := v.Result
		if r.Status != "SUCCESS" {
			return []ChatEvent{{Event: "error", Ts: ts, Message: fmt.Sprintf("Antigravity ended with %s: %s", r.Status, r.Error)}}, r.Conversation
		}
		// Native usage is conversation-cumulative, not the turn/context usage the
		// shared meter expects. Do not manufacture a context size or double count.
		reported := false
		events := []ChatEvent{}
		if r.Response != "" {
			events = append(events, ChatEvent{Event: "message", Ts: ts, Role: "assistant", Text: r.Response})
		}
		events = append(events, ChatEvent{Event: "result", Ts: ts, Session: r.Conversation, UsageReported: &reported})
		return events, r.Conversation
	}
	return nil, ""
}

// The live canary uses a fixed, preregistered wall-clock bound.
func antigravityPrintArgs(args []string, prompt string) []string {
	if os.Getenv("COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT") == "1" {
		args = append(args, "--print-timeout", "180s")
	}
	return append(args, "-p", prompt)
}

var antigravityTurnSelector = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,127}$`)

func validAntigravityModelChoice(choice agymodel.AntigravityModelChoice) bool {
	return antigravityTurnSelector.MatchString(choice.Selector) &&
		(choice.RequestedEffort == "" || agymodel.IsAntigravityModelEffort(choice.RequestedEffort)) &&
		(choice.AppliedEffort == "" || agymodel.IsAntigravityModelEffort(choice.AppliedEffort))
}
