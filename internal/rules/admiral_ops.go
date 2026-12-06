package rules

import (
	"fmt"
	"strings"
	"time"
)

// Fleet-metrics triggers T14 to T18 (Mission m-c69b1011, design
// orchestration/briefs/design-fleet-metrics-rules.md). They read an
// OpsSnapshot built from internal/opsmetrics; a nil snapshot skips them all.
// Every escalation is an Alerts row (never an owner step) whose ID is stable
// per subject, so the watch dedups an open episode and the row clears itself
// once the condition stops holding.
const (
	AdmiralLandingStall     = 60 * time.Minute // T14
	AdmiralIdleWithWork     = 30 * time.Minute // T15
	AdmiralPaceFloor        = 2 * time.Hour    // T16: closer than this to reset, pace is moot
	AdmiralDiskGrowthPerDay = int64(5) << 30   // T17: 5 GB a day
	AdmiralDiskCeiling      = int64(50) << 30  // T17: 50 GB
)

// OpsSnapshot is the slice of the ops rollup the rules read.
type OpsSnapshot struct {
	ReadyHeads   int       // READY heads not yet on main
	OldestReady  string    // the oldest READY head, for the evidence
	LastLanding  time.Time // last landing on main; zero when unknown
	LiveLanes    int
	Lanes        []OpsLane
	Accounts     []OpsAccount
	SupportBytes int64
	GrowthPerDay int64
	SupportTop   []string
	// Unavailable names sources that could not be read; each yields one
	// diagnostic row instead of a silent drop.
	Unavailable []string
}

// OpsLane is one live lane joined to its squadron or Mission queue.
type OpsLane struct {
	Name        string
	Project     string
	LastTurnEnd time.Time
	ReadyTask   string // first open, unclaimed task in its squadron or Mission; "" when none
	Waiting     bool   // waiting on a slot, a VM, a Swift batch, or paused or stood down by the owner
}

// OpsAccount is one provider account's usage window.
type OpsAccount struct {
	Provider    string
	Account     string
	UsedPct     float64
	ResetsAt    time.Time
	RatePerHour float64 // percent per hour over the account's own recent samples
	Source      string
	Stale       bool
	Reserved    bool // the owner said not to spend it
}

func evaluateOps(s AdmiralSnapshot, add func(trig string, level int, project, subject, evidence string, since time.Time, ref string)) {
	o := s.Ops
	if o == nil {
		return
	}
	// T14: ready work is waiting and nothing has landed for an hour.
	if o.ReadyHeads > 0 && o.LiveLanes > 0 && !o.LastLanding.IsZero() && s.Now.Sub(o.LastLanding) > AdmiralLandingStall {
		add("T14", 0, "", "landings stalled",
			fmt.Sprintf("%d ready heads waiting; last landing on main %s ago; oldest ready head %s", o.ReadyHeads, dur(s.Now.Sub(o.LastLanding)), orNone(o.OldestReady)),
			o.LastLanding.Add(AdmiralLandingStall), "ops:landings")
	}
	// T15: a live lane sits idle while its queue has open work.
	for _, l := range o.Lanes {
		if l.Waiting || l.ReadyTask == "" || l.LastTurnEnd.IsZero() || s.Now.Sub(l.LastTurnEnd) <= AdmiralIdleWithWork {
			continue
		}
		add("T15", 0, l.Project, l.Name,
			fmt.Sprintf("idle %s with ready work: %s", dur(s.Now.Sub(l.LastTurnEnd)), l.ReadyTask),
			l.LastTurnEnd.Add(AdmiralIdleWithWork), "ops:idle:"+l.Name)
	}
	// T16: an account is on pace to reach its limit before it resets.
	suspect := suspectAccounts(o.Accounts)
	for _, a := range o.Accounts {
		key := a.Provider + "/" + a.Account
		if a.Stale || a.Reserved || suspect[key] || a.ResetsAt.IsZero() || a.RatePerHour <= 0 {
			continue
		}
		left := a.ResetsAt.Sub(s.Now)
		if left < AdmiralPaceFloor {
			continue
		}
		projected := a.UsedPct + a.RatePerHour*left.Hours()
		if projected < 100 {
			continue
		}
		add("T16", 0, "", key,
			fmt.Sprintf("on pace for %.0f%% before reset at %s (now %.0f%%, %.1f%%/h, source %s)", projected, a.ResetsAt.UTC().Format("2006-01-02 15:04Z"), a.UsedPct, a.RatePerHour, orNone(a.Source)),
			time.Time{}, "ops:pace:"+key)
	}
	// T17: the support directory grows fast or is very large.
	if o.GrowthPerDay > AdmiralDiskGrowthPerDay || o.SupportBytes > AdmiralDiskCeiling {
		add("T17", 0, "", "support directory size",
			fmt.Sprintf("%s total, growing %s a day; largest: %s", gib(o.SupportBytes), gib(o.GrowthPerDay), orNone(strings.Join(o.SupportTop, ", "))),
			time.Time{}, "ops:disk")
	}
	// T18: a source the rules need could not be read; say so instead of
	// silently dropping the rules that depend on it.
	for _, src := range o.Unavailable {
		add("T18", 0, "", "ops source unavailable: "+src,
			"opsmetrics could not read "+src+"; the rules that need it are skipped until it reads again",
			time.Time{}, "ops:unavailable:"+src)
	}
}

// suspectAccounts marks accounts of one provider that report identical usage
// and reset from the same source: the known capture bug that writes one
// account's window to another (2026-12-06). Their pace is not trusted.
func suspectAccounts(as []OpsAccount) map[string]bool {
	out := map[string]bool{}
	for i := range as {
		for j := i + 1; j < len(as); j++ {
			a, b := as[i], as[j]
			if a.Provider == b.Provider && a.Account != b.Account && a.UsedPct == b.UsedPct && a.ResetsAt.Equal(b.ResetsAt) && a.Source == b.Source {
				out[a.Provider+"/"+a.Account] = true
				out[b.Provider+"/"+b.Account] = true
			}
		}
	}
	return out
}

func gib(b int64) string {
	return fmt.Sprintf("%.1f GB", float64(b)/float64(int64(1)<<30))
}
