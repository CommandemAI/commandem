package usagefleet

// Grok Build usage reader (Mission m-79940430, canary criterion G8).
//
// The installed Grok CLI (verified against 1.0.62's help, see
// agentaccount.GrokStatus) has no account-level usage or quota verb: its
// `usage` takes a session id and `status`/`whoami` do not exist. The account
// dashboard shows subscription usage, but no machine-readable command has
// been verified. Unknown usage is null with a reason. A signed-out profile
// is unknown without running anything.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// GrokUsageInput selects the profile to read. Command is the argv of a usage
// source that prints either JSON ({"used_percent": 37}) or text ("37% used").
// Leave Command empty until an account-level source is verified. Env is the
// child environment.
type GrokUsageInput struct {
	Home    string
	Command []string
	Env     []string
	Timeout time.Duration
	// Panel reads the plan limit from Grok's own /usage panel. It is used
	// only when Command is empty.
	Panel func(ctx context.Context, home string) (GrokPanelReading, error)
}

// GrokUsage is one profile's usage. UsedPct is nil whenever it is unknown;
// Reason then says why. SignedIn is nil when sign-in could not be determined.
type GrokUsage struct {
	UsedPct  *float64
	SignedIn *bool
	Reason   string
	// Panel is set when UsedPct came from the /usage panel.
	Panel *GrokPanelReading
}

const (
	GrokReasonSignedOut = "not signed in: Grok usage is unknown"
	GrokReasonNoCommand = "no account usage command is verified for Grok; subscription usage is unknown"
)

var grokPercentText = regexp.MustCompile(`(?i)^(\d{1,3}(?:\.\d+)?)\s*%\s*used$`)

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
	case len(in.Command) == 0 && in.Panel == nil:
		out.Reason = GrokReasonNoCommand
		return out
	case len(in.Command) == 0:
		reading, err := in.Panel(ctx, in.Home)
		if err != nil {
			out.Reason = "the Grok /usage panel could not be read (" + err.Error() + "): usage is unknown"
			return out
		}
		out.UsedPct, out.Panel = &reading.UsedPct, &reading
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
	s = strings.TrimSpace(s)
	if json.Unmarshal([]byte(s), &j) == nil && j.UsedPercent != nil {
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

// GrokRow folds a reading into the fleet row shape.
func GrokRow(u GrokUsage, account string) Row {
	r := Row{Provider: "grok", Account: account, Kind: "subscription", Window: "plan", UsedPct: u.UsedPct}
	switch {
	case u.UsedPct != nil && u.Panel != nil:
		r.Evidence, r.Source, r.Window, r.Plan = EvidenceReported, GrokPanelSource, "weekly", u.Panel.Plan
		r.ResetsAt, r.AsOf = Stamp(u.Panel.ResetsAt), Stamp(u.Panel.AsOf)
		r.Freshness = Age(time.Now(), u.Panel.AsOf)
	case u.UsedPct != nil:
		r.Evidence, r.Source = EvidenceReported, "Grok usage command"
	default:
		r.Evidence, r.Source = EvidenceUnavailable, u.Reason
	}
	r.LimitState = LimitState(r)
	return r
}

// GrokLimitRows returns one extra row per labeled Weekly limit when the panel
// showed more than one (additive: the headline row from GrokRow is the binding
// one). A single limit, or no panel reading, adds nothing.
func GrokLimitRows(u GrokUsage, account string) []Row {
	if u.UsedPct == nil || u.Panel == nil || len(u.Panel.Limits) < 2 {
		return nil
	}
	rows := make([]Row, 0, len(u.Panel.Limits))
	for _, l := range u.Panel.Limits {
		pct := l.UsedPct
		r := Row{Provider: "grok", Account: account, Kind: "subscription", Window: "weekly " + l.Label, UsedPct: &pct,
			Evidence: EvidenceReported, Source: GrokPanelSource, Plan: l.Label,
			ResetsAt: Stamp(l.ResetsAt), AsOf: Stamp(u.Panel.AsOf), Freshness: Age(time.Now(), u.Panel.AsOf)}
		r.LimitState = LimitState(r)
		rows = append(rows, r)
	}
	return rows
}

// readGrokFleetRows keeps plan quota unknown and reports observed session
// counters separately. Cached readers never start the provider executable.
func readGrokFleetRows(ctx context.Context, noProbe, cacheOnly bool) []Row {
	profiles, err := agentaccount.List("grok")
	if err != nil {
		row := GrokRow(GrokUsage{Reason: "Grok account profiles could not be read; usage is unknown"}, "")
		if noProbe {
			row.CacheState = CacheEmpty
		}
		return []Row{row}
	}
	// The registry lists named roots and an explicit GROK_HOME. The provider
	// also uses its documented default when a physical state directory exists.
	if len(profiles) == 0 || profiles[0].Name != agentaccount.DefaultName {
		if profile, err := agentaccount.Resolve("grok", agentaccount.DefaultName); err == nil {
			if _, err := os.Stat(profile.Home); err == nil {
				profiles = append([]agentaccount.Profile{profile}, profiles...)
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	sessions := grokSessionsByAccount()
	now := time.Now()
	rows := make([]Row, 0, len(profiles))
	for _, profile := range profiles {
		usage := readGrokPlanUsage(ctx, profile, now, noProbe || cacheOnly)
		row := GrokRow(usage, profile.Name)
		if usage.SignedIn != nil && *usage.SignedIn {
			row.SessionTotals = readGrokSessionTotals(ctx, profile, sessions[profile.Name], noProbe, now)
		}
		if noProbe {
			row.CacheState = CacheEmpty
		}
		rows = append(rows, row)
		for _, extra := range GrokLimitRows(usage, profile.Name) {
			if noProbe {
				extra.CacheState = CacheEmpty
			}
			rows = append(rows, extra)
		}
	}
	return rows
}

// readGrokPlanUsage reads sign-in first (no process), then the cached or live
// /usage panel. A missing CLI or an unsupported platform is unknown with the
// reason, never a number.
func readGrokPlanUsage(ctx context.Context, profile agentaccount.Profile, now time.Time, noProbe bool) GrokUsage {
	base := ReadGrokUsage(ctx, GrokUsageInput{Home: profile.Home})
	if base.SignedIn == nil || !*base.SignedIn || base.Reason != GrokReasonNoCommand {
		return base
	}
	// COMMANDEM_GROK_PANEL_PROBE=0 turns the live /usage read off, so a harness
	// that fakes the grok CLI (or an owner who never wants it started by a
	// listing) gets the cached value only.
	noProbe = noProbe || os.Getenv(GrokPanelProbeEnv) == "0"
	return readGrokPanelCached(ctx, profile.Home, now, noProbe, grokPanelProbe)
}

// GrokPanelProbeEnv set to "0" keeps usage reads from starting the Grok CLI.
const GrokPanelProbeEnv = "COMMANDEM_GROK_PANEL_PROBE"

// grokPanelProbe is the live /usage read; a var so tests can count calls.
var grokPanelProbe = probeGrokPanel
