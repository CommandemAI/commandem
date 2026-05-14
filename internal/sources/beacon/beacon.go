// Package beacon adapts `beacon status --json` into polaris's
// project.Project view. It is the canonical project-registry source
// today; polaris's working set is whatever beacon tracks.
package beacon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/example-org/private-repo/internal/project"
)

// Fetch shells out to `beacon status --json` and decodes the response
// into project.Project rows. The raw bytes are returned alongside the
// decoded slice so callers can pass beacon's payload through verbatim
// (e.g. for `polaris status --json` which preserves unknown future
// fields without re-marshaling).
func Fetch(ctx context.Context) ([]project.Project, []byte, error) {
	raw, err := run(ctx, "status", "--json")
	if err != nil {
		return nil, nil, err
	}
	var projects []project.Project
	if err := json.Unmarshal(raw, &projects); err != nil {
		return nil, raw, fmt.Errorf("beacon emitted unparseable JSON: %w", err)
	}
	return projects, raw, nil
}

// FetchProjects shells out to `beacon projects --json` for the cheap
// lookup path used by dispatch verbs (open, ack, snooze, log) that
// only need name + working_dir, not attention state.
func FetchProjects(ctx context.Context) ([]project.Project, error) {
	raw, err := run(ctx, "projects", "--json")
	if err != nil {
		return nil, err
	}
	var projects []project.Project
	if err := json.Unmarshal(raw, &projects); err != nil {
		return nil, fmt.Errorf("beacon emitted unparseable JSON: %w", err)
	}
	return projects, nil
}

// Available reports whether the beacon binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("beacon")
	return err == nil
}

func run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "beacon", args...)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("`beacon %s` failed (exit %d): %s",
				strings.Join(args, " "), exitErr.ExitCode(),
				strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("`beacon %s` failed: %v", strings.Join(args, " "), err)
	}
	return out, nil
}
