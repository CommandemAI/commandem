//go:build !darwin

package watermarkhook

import "context"

const outputLimit = 64 << 10

type runOutcome struct {
	stdout string
	reason string
	err    error
}

func runDriver(context.Context, configuration, string, []byte) runOutcome {
	return runOutcome{err: ErrUnavailable, reason: "required macOS network-denial sandbox is unavailable"}
}
