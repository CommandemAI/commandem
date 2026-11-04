package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/claudebin"
)

// Identity (plan, auth stamp) reaches the window-shape evidence ONLY from the
// observation path below, which is already a writer. The public status and
// account-check handlers are read-only by contract and never touch it.
//
// The probe runs `claude auth status --json` for the observed profile, off the
// stream goroutine, at most once per windowShapeIdentityEvery per account per
// process. A plan or login change is therefore noticed at the first observation
// after the probe interval, not at the next check-account.

const windowShapeIdentityEvery = time.Hour

// windowShapeIdentityProbe returns the verbatim plan and a non-secret auth
// stamp for an account. Tests replace it; the default never runs under `go test`.
var windowShapeIdentityProbe = defaultWindowShapeIdentityProbe

var (
	identityProbeMu   sync.Mutex
	identityProbeLast = map[string]time.Time{}
	// identityProbeDone, when non-nil, receives after each completed probe (tests).
	identityProbeDone chan struct{}
)

func defaultWindowShapeIdentityProbe(account string) (plan, auth string, ok bool) {
	if testing.Testing() {
		return "", "", false
	}
	bin := claudebin.Path()
	if bin == "" {
		return "", "", false
	}
	home := ""
	if !strings.EqualFold(account, agentaccount.DefaultName) {
		p, err := agentaccount.Resolve("claude", account)
		if err != nil {
			return "", "", false
		}
		home = p.RuntimeHome("claude")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "auth", "status", "--json")
	cmd.Env = claudebin.StatusEnvAt(home)
	out, err := cmd.Output()
	if err != nil {
		return "", "", false
	}
	s, ok := agentaccount.ClaudeStatus(out)
	if !ok {
		return "", "", false
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{s.Method, s.Plan, s.BillingKind, s.OrgName}, "\x00")))
	return s.Plan, hex.EncodeToString(sum[:8]), true
}

// refreshWindowShapeIdentity starts a throttled, non-blocking identity probe.
func refreshWindowShapeIdentity(account string, now time.Time) {
	probe := windowShapeIdentityProbe
	if probe == nil {
		return
	}
	identityProbeMu.Lock()
	if last, ok := identityProbeLast[account]; ok && now.Sub(last) < windowShapeIdentityEvery {
		identityProbeMu.Unlock()
		return
	}
	identityProbeLast[account] = now
	identityProbeMu.Unlock()
	go func() {
		if plan, auth, ok := probe(account); ok {
			NoteClaudeAccountIdentity(account, plan, auth, time.Now())
		}
		if identityProbeDone != nil {
			identityProbeDone <- struct{}{}
		}
	}()
}
