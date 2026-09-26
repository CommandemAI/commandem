package capbroker

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const defaultPageTTL = 15 * time.Minute

// PendingRequest is an in-memory request for a live human ceremony. It is not
// a Grant and cannot authorize execution. The durable approvals projection may
// copy its display fields, but authority exists only after the run supervisor
// performs a factor ceremony and mints the exact Card returned by Card.
type PendingRequest struct {
	ID        string
	RunID     string
	Project   string
	WorkDir   string
	Argv      []string
	ArgvHash  string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// NewPendingRequest validates the exact argv with the same static checks used
// at mint/exec time, then binds it to one run. Repeating the same request in a
// run produces the same id so concurrent retries cannot create an approval
// flood; a page-budget/cooldown policy is layered on by the broker.
func NewPendingRequest(runID, project, workDir string, argv []string, now time.Time, ttl time.Duration) (PendingRequest, error) {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(workDir) == "" {
		return PendingRequest{}, errors.New("capbroker: pending request needs run id and work directory")
	}
	if len(argv) == 0 {
		return PendingRequest{}, errors.New("capbroker: pending request needs exact argv")
	}
	exact := strings.Join(argv, "\x00")
	if allow, reason := Inspect(exact, argv); !allow {
		return PendingRequest{}, errors.New("capbroker: command cannot be paged: " + reason)
	}
	if ttl <= 0 {
		ttl = defaultPageTTL
	}
	argvCopy := append([]string(nil), argv...)
	hash := sha256.Sum256([]byte(exact))
	identity := sha256.Sum256([]byte(runID + "\x00" + hex.EncodeToString(hash[:])))
	return PendingRequest{
		ID: "cap-" + hex.EncodeToString(identity[:8]), RunID: runID,
		Project: project, WorkDir: workDir, Argv: argvCopy,
		ArgvHash: hex.EncodeToString(hash[:]), CreatedAt: now.UTC(),
		ExpiresAt: now.Add(ttl).UTC(),
	}, nil
}

func (p PendingRequest) Expired(now time.Time) bool {
	return p.ExpiresAt.IsZero() || !now.Before(p.ExpiresAt)
}

func (p PendingRequest) MatchesRetry(argv []string, now time.Time) bool {
	if p.Expired(now) {
		return false
	}
	hash := sha256.Sum256([]byte(strings.Join(argv, "\x00")))
	return p.ArgvHash == hex.EncodeToString(hash[:])
}

// Card returns the only capability shape a pending request may mint: exact
// argv, this run/workdir, one use, and no longer than the pending window.
func (p PendingRequest) Card(now time.Time) (Card, error) {
	if p.Expired(now) {
		return Card{}, errors.New("capbroker: pending request expired")
	}
	return Card{
		Pattern: strings.Join(p.Argv, "\x00"), RunID: p.RunID,
		WorkDir: p.WorkDir, Uses: 1, TTL: p.ExpiresAt.Sub(now),
		Provenance: "pause-and-page:" + p.ID,
		Effects:    ResolveEffects(p.WorkDir, strings.Join(p.Argv, " ")),
	}, nil
}
