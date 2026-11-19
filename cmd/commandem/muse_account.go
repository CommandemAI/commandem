package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/musebin"
)

// museAccountStatus runs `muse usage --json` (no model turn) and classifies it
// without retaining the body. See agentaccount.MuseStatus for the evidence
// limits; an unrunnable binary or timeout is an error, which callers report as
// unknown rather than signed out.
func museAccountStatus(ctx context.Context) (agentaccount.StatusEvidence, error) {
	bin := musebin.Path()
	if bin == "" {
		return agentaccount.StatusEvidence{}, errors.New(musebin.NotFoundMsg)
	}
	command := exec.CommandContext(ctx, bin, "usage", "--json")
	command.Env = childenv.WithoutServerTokens(os.Environ())
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	code := 0
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || ctx.Err() != nil {
			return agentaccount.StatusEvidence{}, err
		}
		code = exit.ExitCode()
	}
	return agentaccount.MuseStatus(code, stdout.Bytes(), stderr.Bytes(), strings.TrimSpace(os.Getenv("META_API_KEY")) != ""), nil
}
