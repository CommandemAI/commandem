package main

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
)

const ownedNotificationChildBudget = 10 * time.Second

// One factory supplies both owned and legacy wrappers after qualification.
// It constructs argv, never a shell command or an additional delivery channel.
type desktopNotificationCommand struct {
	program string
	args    []string
}

func desktopNotificationCommandFor(platform, project, reason string) (desktopNotificationCommand, error) {
	body := project + ": " + reason
	switch platform {
	case "darwin":
		return desktopNotificationCommand{"osascript", []string{"-e", `display notification "` + escapeAppleScript(body) + `" with title "Commandem"`}}, nil
	case "linux":
		return desktopNotificationCommand{"notify-send", []string{"Commandem", body}}, nil
	case "windows":
		return desktopNotificationCommand{}, errors.New("desktop notification: not supported on Windows yet")
	default:
		return desktopNotificationCommand{}, agentreminders.ErrNotificationUnavailable
	}
}

// Moved unchanged from the Darwin adapter so the shared argv factory compiles
// on every Go target; the legacy Darwin caller retains the same function/body.
func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

type notificationInvocation struct {
	ResolverCalls   int
	Starts          int
	Waits           int
	PID             int
	AdapterAccepted bool
}

// The preparation seam is private and nil in production. Tests attach only
// fixture environment/owned pipes, never replace Start/Wait or an OS notifier.
type ownedNotificationTransport struct {
	resolve func(string) (string, error)
	prepare func(context.Context, *exec.Cmd) error
}

var errNotificationInvocation = errors.New("notification adapter invocation failed")

func (t ownedNotificationTransport) invoke(parent context.Context, spec desktopNotificationCommand) (notificationInvocation, error) {
	var result notificationInvocation
	if parent == nil {
		return result, errNotificationInvocation
	}
	ctx, cancel := context.WithTimeout(parent, ownedNotificationChildBudget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	resolve := t.resolve
	if resolve == nil {
		resolve = exec.LookPath
	}
	result.ResolverCalls++
	path, err := resolve(spec.program)
	if err != nil {
		return result, agentreminders.ErrNotificationUnavailable
	}
	cmd := exec.CommandContext(ctx, path, spec.args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	if t.prepare != nil {
		if err := t.prepare(ctx, cmd); err != nil {
			return result, errNotificationInvocation
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, errNotificationInvocation
	}
	result.Starts = 1
	result.PID = cmd.Process.Pid
	err = cmd.Wait()
	result.Waits = 1
	if ctx.Err() != nil {
		return result, errors.Join(agentreminders.ErrNotificationOutcomeUnknown, ctx.Err())
	}
	if err != nil {
		return result, errNotificationInvocation
	}
	result.AdapterAccepted = true
	return result, nil
}

// Owned callers capture the watcher context; legacy attention notifications
// retain their platform entry point and prior skip/error behavior.
func sendOwnedNotification(ctx context.Context, project, reason string) error {
	spec, err := desktopNotificationCommandFor(runtime.GOOS, project, reason)
	if err != nil {
		return agentreminders.ErrNotificationUnavailable
	}
	_, err = (ownedNotificationTransport{}).invoke(ctx, spec)
	return err
}
