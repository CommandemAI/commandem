package agents

// localAgent (roadmap phase 412): open-source models on a LOCAL
// OpenAI-compatible server (ollama / LM Studio / vLLM / llama.cpp) as a
// first-class chat agent, riding the SAME resume-per-turn TurnAgent seam as
// codex/gemini. The subprocess is commandem ITSELF -- the hidden `local-turn`
// verb (internal/localchat.RunTurn) does the HTTP call and prints
// ChatEvent-shaped JSONL -- so ChatViaAgent's locking, control reading and
// event plumbing are reused wholesale, and MapEvent is a passthrough decode.
//
// CHAT-ONLY by design in this phase: the engine executes no tools, so `mode`
// is accepted and ignored (plan vs default is a distinction about execution
// authority, and this agent has none). The gated tool loop is phase 413.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"time"
)

type localAgent struct{}

func (localAgent) Name() string { return "local" }

// selfExe resolves the commandem binary for the turn subprocess. The env
// override keeps tests hermetic (a `go test` process is not commandem).
func selfExe() string {
	if p := os.Getenv("COMMANDEM_SELF_BIN"); p != "" {
		return p
	}
	exe, err := os.Executable()
	if err != nil {
		return "commandem"
	}
	return exe
}

func (localAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	_ = mode   // no execution authority to scope; see the package comment
	_ = effort // refused upstream by cmdChat for non-codex agents
	args := []string{"local-turn"}
	if resumeID != "" {
		args = append(args, "--resume", resumeID)
	}
	if model != "" && model != "default" {
		args = append(args, "--model", model)
	}
	args = append(args, prompt)
	cmd := exec.CommandContext(ctx, selfExe(), args...)
	cmd.Dir = workingDir
	return cmd
}

// MapEvent decodes what local-turn printed: already ChatEvent-shaped, so this
// is a passthrough plus the session-id pluck the proxy chains resumes on.
func (localAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e ChatEvent
	if json.Unmarshal(line, &e) != nil || e.Event == "" {
		return nil, ""
	}
	if e.Ts == "" {
		e.Ts = now.UTC().Format(time.RFC3339)
	}
	return []ChatEvent{e}, e.Session
}
