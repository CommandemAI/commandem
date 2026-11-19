package setupstate

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
)

const DefaultProbeTimeout = 3 * time.Second
const maxProbeOutput = 32 << 10

type ProbeRunner struct {
	Timeout time.Duration
	Command func(context.Context, AgentProfile) *exec.Cmd
}

// NativeStatusCommand constructs only the allowlisted free status commands.
func NativeStatusCommand(ctx context.Context, p AgentProfile) *exec.Cmd {
	home := p.Profile.RuntimeHome(p.Agent)
	switch p.Agent {
	case "claude":
		bin := claudebin.Path()
		if bin == "" {
			return nil
		}
		command := exec.CommandContext(ctx, bin, "auth", "status", "--json")
		command.Env = claudebin.StatusEnvAt(home)
		return command
	case "codex":
		bin := codexbin.Path()
		if bin == "" {
			return nil
		}
		command := exec.CommandContext(ctx, bin, "login", "status")
		command.Env = codexbin.StatusEnvAt(bin, home)
		return command
	}
	return nil
}

type boundedProbeOutput struct {
	mu       sync.Mutex
	data     []byte
	overflow bool
}

func (b *boundedProbeOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	remaining := maxProbeOutput - len(b.data)
	if len(p) > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (r ProbeRunner) Probe(parent context.Context, p AgentProfile) ProbeResult {
	unknown := ProbeResult{BillingKind: "unknown", Reason: "probe_unknown"}
	if p.Agent == "gemini" {
		if parent.Err() != nil {
			unknown.Reason = "probe_cancelled"
			return unknown
		}
		status := agentaccount.GeminiStatus(p.Profile.RuntimeHome(p.Agent))
		unknown.Configured = status.Configured
		unknown.Reason = "profile_configuration_unknown"
		if status.Configured != nil && *status.Configured {
			unknown.Reason = "profile_configured"
		}
		return unknown
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	factory := r.Command
	if factory == nil {
		factory = NativeStatusCommand
	}
	command := factory(ctx, p)
	if command == nil {
		unknown.Reason = "probe_unavailable"
		return unknown
	}
	var output boundedProbeOutput
	command.Stdout = &output
	command.Stderr = &output
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	if ctx.Err() != nil {
		unknown.Reason = "probe_timeout"
		if parent.Err() != nil {
			unknown.Reason = "probe_cancelled"
		}
		return unknown
	}
	if output.overflow || !utf8.Valid(output.data) {
		unknown.Reason = "probe_output_invalid"
		return unknown
	}
	// exec.ErrWaitDelay is returned ONLY when the process has already exited
	// successfully but the io-copy goroutine hadn't signaled completion within
	// WaitDelay (os/exec's own doc guarantee: "the process exits with a
	// successful status code but its output pipes are not closed before the
	// command's WaitDelay expires"). Under heavy CPU contention that goroutine
	// can be scheduled late even though it already drained the (small, bounded)
	// output into `output` before the deadline -- a probe that printed "Logged
	// in" and exited 0 was observed classified as probe_failed purely from
	// scheduling delay, never a real auth failure. Treat it like a clean exit;
	// the captured output is trustworthy because the data race (if any) is
	// against *signaling* done, not against writes already delivered to Write.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	// A command failure alone is not sign-out proof. Claude may explicitly
	// report false with nonzero exit; parse that core assertion before grading.
	if p.Agent == "claude" {
		status, valid := agentaccount.ParseClaudeStatus(output.data)
		if valid && (!status.LoggedIn || err == nil) {
			signedIn := status.LoggedIn
			return ProbeResult{LoggedIn: &signedIn, BillingKind: status.BillingKind}
		}
	} else if p.Agent == "codex" && err == nil {
		status := agentaccount.CodexStatus(output.data)
		if status.LoggedIn != nil {
			return ProbeResult{LoggedIn: status.LoggedIn, BillingKind: status.BillingKind}
		}
	}
	if err != nil {
		unknown.Reason = "probe_failed"
	} else {
		unknown.Reason = "probe_output_invalid"
	}
	return unknown
}
