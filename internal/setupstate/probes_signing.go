package setupstate

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---- Code-signing identities (macOS Keychain) ----

// SigningStatusEvidence is content-free in-memory evidence for roadmap 778
// G9's `security find-identity` probe. It carries only how many valid
// code-signing identities the Keychain reports, never a certificate name,
// team id or hash.
type SigningStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

func signingUnknown(reason string) SigningStatusEvidence {
	return SigningStatusEvidence{State: "unknown", Reason: reason}
}

var (
	signingSummary = regexp.MustCompile(`^\s*(\d+) valid identit(?:y|ies) found$`)
	signingRow     = regexp.MustCompile(`^\s*\d+\) [0-9A-F]{40} "`)
)

// ParseSigningIdentities reads `security find-identity -v -p codesigning`.
// Shape verified 2026-12-09 on macOS 27.2 (output redacted before reading):
// one numbered row per valid identity, `  N) <40-hex SHA-1> "<name>"`, then a
// final summary line `     N valid identities found` (`identity` when N is 1),
// exit 0 even when N is 0. The summary count must equal the number of rows,
// so a truncated or reshaped listing reads as unknown rather than a count.
func ParseSigningIdentities(data []byte) SigningStatusEvidence {
	invalid := signingUnknown("signing_status_invalid")
	if len(data) > maxProbeOutput || !utf8.Valid(data) {
		return invalid
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) == 0 {
		return invalid
	}
	m := signingSummary.FindStringSubmatch(lines[len(lines)-1])
	if m == nil {
		return invalid
	}
	count, err := strconv.Atoi(m[1])
	if err != nil {
		return invalid
	}
	rows := 0
	for _, line := range lines[:len(lines)-1] {
		if signingRow.MatchString(line) {
			rows++
		} else if strings.TrimSpace(line) != "" {
			return invalid
		}
	}
	if rows != count {
		return invalid
	}
	if count == 0 {
		return SigningStatusEvidence{State: "needs_attention", Reason: "signing_identity_missing"}
	}
	return SigningStatusEvidence{State: "ok", Reason: "signing_identity_found", Count: count}
}

// SigningProbeRunner has no implicit PATH lookup or inherited environment,
// matching the other probe runners. It only lists identities: it never
// imports, creates or unlocks anything, and its output stays in memory.
type SigningProbeRunner struct {
	Binary  string
	Env     []string
	Timeout time.Duration
}

func (r SigningProbeRunner) Probe(parent context.Context) SigningStatusEvidence {
	if parent.Err() != nil {
		return signingUnknown("signing_probe_cancelled")
	}
	if !filepath.IsAbs(r.Binary) || r.Env == nil {
		return signingUnknown("signing_probe_unavailable")
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	command := exec.CommandContext(ctx, r.Binary, "find-identity", "-v", "-p", "codesigning")
	command.Env = r.Env
	var output boundedProbeOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	if ctx.Err() != nil {
		if parent.Err() != nil {
			return signingUnknown("signing_probe_cancelled")
		}
		return signingUnknown("signing_probe_timeout")
	}
	// ErrWaitDelay only fires after a successful exit (see probes_infra.go).
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if output.overflow {
		return signingUnknown("signing_status_invalid")
	}
	if err != nil {
		return signingUnknown("signing_probe_failed")
	}
	return ParseSigningIdentities(output.data)
}
