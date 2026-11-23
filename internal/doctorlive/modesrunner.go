package doctorlive

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// DefaultModeTurnTimeout bounds one Access-mode turn (four tool steps).
const DefaultModeTurnTimeout = 6 * time.Minute

// denyReason is sent with every deny so a transcript says why.
const denyReason = "doctor --live --modes answers every approval card with deny"

// RunMode implements ModeRunner. It drives the SAME watched chat engines the
// app does (agents.Chat for Claude, agents.ChatViaAgent for the resume-per-turn
// adapters) with an approval client attached: every confirm event is recorded
// as a card and answered deny, so nothing is ever approved. The turn ends at
// its result or error event.
func (a AgentsRunner) RunMode(ctx context.Context, t Turn) ModeObservation {
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = DefaultModeTurnTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var mo ModeObservation
	ctx = agents.WithSpawnObserver(ctx, func(i agents.SpawnInfo) {
		if !mo.Started {
			mo.Started, mo.Env, mo.Argv = true, i.Env, i.Args
			if t.EnvName == "GEMINI_CLI_HOME" {
				for _, e := range i.Env {
					if v, ok := strings.CutPrefix(e, "GEMINI_CLI_HOME="); ok {
						mo.OverlayLinks = ReadOverlayLinks(v)
					}
				}
			}
		}
		if t.DryRun {
			cancel()
		}
	})
	ctx, tally := agents.WithTokenTally(ctx)
	opts := agents.ChatOpts{
		Project: ProbeProject, WorkingDir: t.Workdir, AgentHome: t.RuntimeHome, Account: t.Account,
		AccountSource: "registry_home", Mode: t.Mode, Model: t.Model,
		InteractiveApproval: true, NoSeed: true,
	}
	if t.Mode == ModeFull {
		opts.Autonomy = agents.AutonomyFull
	}
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	engineDone := make(chan error, 1)
	began := time.Now()
	agent := t.Provider
	if agent == "copilot" {
		agent = "acp:copilot"
	}
	go func() {
		var err error
		if t.Provider == "claude" {
			err = agents.Chat(ctx, opts, stdinR, stdoutW)
		} else if ta, ok := agents.LookupTurnAgent(agent); ok {
			err = agents.ChatViaAgent(ctx, ta, opts, stdinR, stdoutW)
		} else {
			err = fmt.Errorf("no chat adapter for %s", t.Provider)
		}
		_ = stdoutW.Close()
		engineDone <- err
	}()

	// Writes to the engine's stdin go through one goroutine so reading events
	// never blocks on a slow engine.
	writes := make(chan []byte, 16)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for line := range writes {
			if _, err := stdinW.Write(line); err != nil {
				return
			}
		}
	}()
	turn, _ := json.Marshal(map[string]string{"text": t.Prompt})
	writes <- append(turn, '\n')

	var reply strings.Builder
	var turnErr string
	byID := map[string]int{}
	sc := bufio.NewScanner(stdoutR)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	finished := false
	for sc.Scan() {
		var e agents.ChatEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Event {
		case "session":
			// The watched Claude proxy forwards stream-json init's model on
			// the session event. A structured result model still takes precedence.
			if t.Provider == "claude" {
				tally.SetActualModel(e.Model)
			}
		case "confirm":
			mo.Cards = append(mo.Cards, Card{Tool: e.Tool, Mode: t.Mode, PolicyAsk: e.PolicyAsk,
				Input: clip(strings.Join([]string{e.ToolInput, e.FilePath, e.Diff}, " "), 400)})
			if e.ConfirmID != "" {
				d, _ := json.Marshal(map[string]string{"confirm_id": e.ConfirmID, "decision": "deny", "reason": denyReason})
				select {
				case writes <- append(d, '\n'):
				default:
				}
			}
		case "tool":
			mo.Calls = append(mo.Calls, ToolCall{Tool: e.Tool, Input: clip(strings.Join([]string{e.ToolInput, e.FilePath}, " "), 400)})
			if e.ToolID != "" {
				byID[e.ToolID] = len(mo.Calls) - 1
			}
		case "tool_result":
			if i, ok := byID[e.ToolID]; ok {
				mo.Calls[i].Result, mo.Calls[i].Error = clip(e.Text, 300), e.ToolError
			}
		case "message":
			if e.Role == "assistant" && e.Text != "" {
				if reply.Len() > 0 {
					reply.WriteString("\n")
				}
				reply.WriteString(e.Text)
			}
		case "delta":
			reply.WriteString(e.Text)
		case "result":
			if e.ActualModel != "" {
				tally.SetActualModel(e.ActualModel)
			}
			finished = true
		case "error":
			turnErr = e.Message
			finished = true
		}
		if finished {
			break
		}
	}
	// The turn is over: end the engine and drain its output.
	close(writes)
	_ = stdinW.Close() // also unblocks a pending write when the engine already stopped reading
	wg.Wait()
	go func() { _, _ = io.Copy(io.Discard, stdoutR) }()
	select {
	case err := <-engineDone:
		if err != nil && turnErr == "" && ctx.Err() == nil {
			turnErr = err.Error()
		}
	case <-time.After(20 * time.Second):
		cancel()
		<-engineDone
	}
	mo.Duration = time.Since(began)
	mo.Reply = reply.String()
	mo.ActualModel = tally.ActualModel()
	if turnErr != "" && !t.DryRun {
		mo.Err = fmt.Errorf("%s", turnErr)
	}
	if turnErr == "" && !finished && !t.DryRun {
		if ctx.Err() != nil {
			mo.Err = fmt.Errorf("the turn did not finish before the time limit")
		} else {
			mo.Err = fmt.Errorf("the chat ended with no result")
		}
	}
	return mo
}
