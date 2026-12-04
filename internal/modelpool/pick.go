package modelpool

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// Candidate states.
const (
	StateKnown      = "known"
	StateUnknown    = "unknown"
	StateIneligible = "ineligible"
)

// Candidate is one (agent, model, effort, account) combination.
type Candidate struct {
	Agent   string `json:"agent"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Account string `json:"account,omitempty"`
}

// Considered is one candidate with how it was classified.
type Considered struct {
	Candidate Candidate `json:"candidate"`
	State     string    `json:"state"`
	UsedPct   *float64  `json:"used_pct"`
	Window    string    `json:"window,omitempty"`
	Windows   string    `json:"windows,omitempty"`
	Lanes     int       `json:"live_lanes"`
	WhyNot    string    `json:"why_not,omitempty"`
}

// Choice is the pick plus everything needed to explain it.
type Choice struct {
	Tier            string       `json:"tier"`
	Picked          bool         `json:"picked"`
	Agent           string       `json:"agent,omitempty"`
	Model           string       `json:"model,omitempty"`
	Effort          string       `json:"effort,omitempty"`
	Account         string       `json:"account,omitempty"`
	HeadroomUnknown bool         `json:"headroom_unknown,omitempty"`
	Refused         bool         `json:"refused,omitempty"`
	Reason          string       `json:"reason"`
	Considered      []Considered `json:"considered"`
}

// Inputs are the facts a pick depends on. Accounts maps an agent to its bound
// account names (used to expand "*"); an agent with none gets the default
// account. LiveLanes counts running lanes by LaneKey(agent, account).
type Inputs struct {
	Pools               Pools
	Accounts            map[string][]string
	Rows                []usagefleet.Row
	LiveLanes           map[string]int
	AntigravityCatalogs map[string][]string
	Now                 time.Time
}

// LaneKey is the LiveLanes map key.
func LaneKey(agent, account string) string { return agent + "/" + account }

type window struct {
	name    string
	used    *float64
	fresh   bool
	staleBy string
	atLimit bool
}

// Pick chooses for tier. Eligible candidates (known headroom, under cap) rank
// by headroom of the tightest window, then fewer live lanes, then declared
// order. With none eligible, when_unknown decides between the first declared
// non-ineligible candidate (disclosed) and a refusal. Unknown and stale usage
// never ranks above known headroom.
func Pick(tier string, in Inputs) Choice {
	pools := in.Pools.Merged()
	ch := Choice{Tier: tier, Considered: []Considered{}}
	var entries []Entry
	for _, p := range pools.Pool {
		if p.Tier == tier {
			entries = p.Entry
			if p.builtIn {
				entries = append(slices.Clone(entries), antigravityTierEntries(tier, in)...)
			}
		}
	}
	type cand struct {
		c       Considered
		order   int
		headrm  float64
		eligble bool
	}
	var cands []cand
	for _, e := range entries {
		for _, acct := range expand(e, in.Accounts) {
			c := Considered{Candidate: Candidate{Agent: e.Agent, Model: e.Model, Effort: e.Effort, Account: acct}}
			c.Lanes = in.LiveLanes[LaneKey(e.Agent, acct)]
			capPct := e.MaxUsedPct
			if capPct == 0 {
				capPct = usagefleet.LimitNearPct
			}
			ws := windowsFor(in.Rows, e.Agent, acct, in.Now)
			classify(&c, ws, capPct)
			x := cand{c: c, order: len(cands), eligble: c.State == StateKnown}
			if c.UsedPct != nil {
				x.headrm = 100 - *c.UsedPct
			}
			cands = append(cands, x)
		}
	}
	if len(cands) == 0 {
		ch.Refused = true
		ch.Reason = fmt.Sprintf("%s tier: no candidates declared", tier)
		return ch
	}
	ranked := make([]cand, 0, len(cands))
	for _, c := range cands {
		if c.eligble {
			ranked = append(ranked, c)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.headrm != b.headrm {
			return a.headrm > b.headrm
		}
		if a.c.Lanes != b.c.Lanes {
			return a.c.Lanes < b.c.Lanes
		}
		return a.order < b.order
	})
	var win *cand
	if len(ranked) > 0 {
		win = &ranked[0]
	} else if pools.WhenUnknown != Refuse {
		for i := range cands {
			if cands[i].c.State == StateUnknown {
				win = &cands[i]
				ch.HeadroomUnknown = true
				break
			}
		}
	}
	for i := range cands {
		c := &cands[i].c
		if win != nil && cands[i].order == win.order {
			c.WhyNot = ""
		} else if c.State == StateKnown {
			c.WhyNot = fmt.Sprintf("ranked lower (%.0f%% headroom, %d live lanes)", 100-*c.UsedPct, c.Lanes)
		} else if c.State == StateUnknown && c.WhyNot == "" {
			c.WhyNot = "usage unknown"
		}
		ch.Considered = append(ch.Considered, *c)
	}
	if win == nil {
		ch.Refused = true
		why := "every candidate is over its cap"
		if pools.WhenUnknown == Refuse && hasState(ch.Considered, StateUnknown) {
			why = "no candidate has known headroom and when_unknown is refuse"
		}
		ch.Reason = fmt.Sprintf("%s tier: refused, %s; %s", tier, why, skipped(ch.Considered, -1))
		return ch
	}
	w := win.c
	ch.Picked = true
	ch.Agent, ch.Model, ch.Effort, ch.Account = w.Candidate.Agent, w.Candidate.Model, w.Candidate.Effort, w.Candidate.Account
	skip := skipped(ch.Considered, win.order)
	if ch.HeadroomUnknown {
		ch.Reason = fmt.Sprintf("%s tier: %s (headroom unknown: no candidate has known headroom, used first declared)", tier, label(w.Candidate))
	} else {
		ch.Reason = fmt.Sprintf("%s tier: %s (%s)", tier, label(w.Candidate), w.Windows)
	}
	if skip != "" {
		ch.Reason += "; " + skip
	}
	return ch
}

func hasState(cs []Considered, state string) bool {
	for _, c := range cs {
		if c.State == state {
			return true
		}
	}
	return false
}

// skipped renders "skipped X (why); skipped Y (why)" for every considered
// candidate other than index keep (by position in Considered).
func skipped(cs []Considered, keep int) string {
	var parts []string
	for i, c := range cs {
		if i == keep {
			continue
		}
		why := c.WhyNot
		if why == "" {
			why = c.State
		}
		parts = append(parts, fmt.Sprintf("skipped %s (%s)", label(c.Candidate), why))
	}
	return strings.Join(parts, "; ")
}

func label(c Candidate) string {
	s := c.Agent
	if c.Model != "" {
		s += " " + c.Model
	}
	if c.Account != "" {
		s += " on " + c.Account
	}
	return s
}

func expand(e Entry, bound map[string][]string) []string {
	star := len(e.Accounts) == 0
	for _, a := range e.Accounts {
		if a == "*" {
			star = true
		}
	}
	if !star {
		return e.Accounts
	}
	if b := bound[e.Agent]; len(b) > 0 {
		return b
	}
	return []string{agentaccount.DefaultName}
}

// windowsFor collects the account's subscription window rows. Rows that say a
// window does not apply are not windows.
func windowsFor(rows []usagefleet.Row, agent, account string, now time.Time) []window {
	var out []window
	for _, r := range rows {
		if r.Provider != agent || r.Kind != "subscription" || r.Evidence == usagefleet.EvidenceNotApplicable {
			continue
		}
		if r.Account != account && !(r.Account == "" && account == agentaccount.DefaultName) {
			continue
		}
		w := window{name: r.Window, used: r.UsedPct, fresh: isFresh(r, now), atLimit: r.LimitState == usagefleet.LimitAt}
		out = append(out, w)
	}
	return out
}

func isFresh(r usagefleet.Row, now time.Time) bool {
	if r.CacheState == usagefleet.CacheStale || r.CacheState == usagefleet.CacheEmpty {
		return false
	}
	limit := usagefleet.CacheStaleAfter
	if r.AsOf != "" {
		if t, err := time.Parse(time.RFC3339, r.AsOf); err == nil {
			return !now.IsZero() && now.Sub(t) >= 0 && now.Sub(t) <= limit
		}
	}
	if r.Freshness != nil && *r.Freshness >= 0 {
		return *r.Freshness <= int64(limit/time.Second)
	}
	return false
}

func classify(c *Considered, ws []window, capPct float64) {
	if len(ws) == 0 {
		c.State, c.WhyNot = StateUnknown, "usage unknown (no usage rows)"
		return
	}
	var parts []string
	var tight *window
	var limited *window
	unknown := ""
	for i := range ws {
		w := &ws[i]
		switch {
		case w.used == nil:
			if w.atLimit {
				parts = append(parts, w.name+" at limit")
				if limited == nil {
					limited = w
				}
			} else if unknown == "" {
				unknown = w.name + " usage not reported"
			}
		case !w.fresh:
			parts = append(parts, fmt.Sprintf("%s %.0f%% stale", w.name, *w.used))
			if unknown == "" {
				unknown = w.name + " usage stale"
			}
		default:
			parts = append(parts, fmt.Sprintf("%s %.0f%%", w.name, *w.used))
			if tight == nil || *w.used > *tight.used {
				tight = w
			}
		}
	}
	c.Windows = strings.Join(parts, ", ")
	if tight != nil {
		u := *tight.used
		c.UsedPct, c.Window = &u, tight.name
		if u >= capPct || u >= usagefleet.LimitAtPct {
			c.State = StateIneligible
			c.WhyNot = fmt.Sprintf("%s %.0f%%, over cap %.0f", tight.name, u, capPct)
			return
		}
	}
	if limited != nil {
		c.State = StateIneligible
		c.Window = limited.name
		c.WhyNot = limited.name + " at limit"
		return
	}
	if unknown != "" {
		c.State, c.WhyNot = StateUnknown, "usage unknown ("+unknown+")"
		c.UsedPct, c.Window = nil, ""
		return
	}
	c.State = StateKnown
}
