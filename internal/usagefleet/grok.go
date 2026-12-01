package usagefleet

// Grok Build usage reader (Mission m-79940430, canary criterion G8).
//
// The installed Grok CLI (verified against 1.0.62's help, see
// agentaccount.GrokStatus) has no account-level usage or quota verb: its
// `usage` takes a session id and `status`/`whoami` do not exist. So by default
// this reader has nothing to read and says so. The rule it enforces is the
// fleet's own: unknown is null with a reason, never 0%. A signed-out profile
// is unknown without ever running anything. A Command can be supplied once a
// real usage source is observed; until then it stays unset.

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// GrokUsageInput selects the profile to read. Command is the argv of a usage
// source that prints either JSON ({"used_percent": 37}) or text ("37% used").
// Empty means Grok exposes none. Env is the child environment.
type GrokUsageInput struct {
	Home    string
	Command []string
	Env     []string
	Timeout time.Duration
}

// GrokUsage is one profile's usage. UsedPct is nil whenever it is unknown;
// Reason then says why. SignedIn is nil when sign-in could not be determined.
type GrokUsage struct {
	UsedPct  *float64
	SignedIn *bool
	Reason   string
}

const (
	GrokReasonSignedOut = "not signed in: Grok usage is unknown"
	GrokReasonNoCommand = "Grok exposes no account usage command (its usage verb needs a session id and it has no status verb), so usage is unknown"
)

var grokPercentText = regexp.MustCompile(`(?i)(\d{1,3}(?:\.\d+)?)\s*%\s*(?:used|of)`)

// ReadGrokUsage never reports 0% for a value it did not read.
func ReadGrokUsage(ctx context.Context, in GrokUsageInput) GrokUsage {
	status := agentaccount.GrokStatus(in.Home)
	out := GrokUsage{SignedIn: status.LoggedIn}
	switch {
	case status.LoggedIn != nil && !*status.LoggedIn:
		out.Reason = GrokReasonSignedOut
		return out
	case status.LoggedIn == nil:
		out.Reason = "sign-in could not be determined: Grok usage is unknown"
		return out
	case len(in.Command) == 0:
		out.Reason = GrokReasonNoCommand
		return out
	}
	timeout := in.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, in.Command[0], in.Command[1:]...)
	cmd.Env = in.Env
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		out.Reason = "the Grok usage command failed: usage is unknown"
		return out
	}
	pct, ok := parseGrokPercent(stdout.String())
	if !ok {
		out.Reason = "the Grok usage command printed no readable percentage: usage is unknown"
		return out
	}
	out.UsedPct = &pct
	return out
}

func parseGrokPercent(s string) (float64, bool) {
	var j struct {
		UsedPercent *float64 `json:"used_percent"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(s)), &j) == nil && j.UsedPercent != nil {
		return clampPct(*j.UsedPercent)
	}
	if m := grokPercentText.FindStringSubmatch(s); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return clampPct(v)
		}
	}
	return 0, false
}

func clampPct(v float64) (float64, bool) {
	if v < 0 || v > 100 {
		return 0, false
	}
	return v, true
}

// GrokRow folds a reading into the fleet row shape. It is not yet wired into
// Fold: the usage wire shape is frozen, so adding a Grok row is its own change.
func GrokRow(u GrokUsage, account string) Row {
	r := Row{Provider: "grok", Account: account, Kind: "subscription", Window: "plan", UsedPct: u.UsedPct}
	if u.UsedPct != nil {
		r.Evidence, r.Source = EvidenceReported, "Grok usage command"
	} else {
		r.Evidence, r.Source = EvidenceUnavailable, u.Reason
	}
	r.LimitState = LimitState(r)
	return r
}
