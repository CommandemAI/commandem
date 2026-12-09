// Package lanecapacity joins observed resources without allocating a lane.
package lanecapacity

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/usagefleet"
	"github.com/CommandemAI/commandem/internal/vmowner"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

const UsageStop = 95
const LoadLimit = 2.0
const MinimumDiskBytes = 20 * 1024 * 1024 * 1024

const BuildLaneCap = 3
const VMDiskBytes = 60 * 1024 * 1024 * 1024

type Build struct {
	Slot  int       `json:"slot"`
	Lane  string    `json:"lane"`
	PID   int       `json:"pid"`
	Label string    `json:"label"`
	Since time.Time `json:"since"`
}
type Pool struct {
	Project     string `json:"project"`
	Provider    string `json:"provider"`
	Existing    int    `json:"existing"`
	Reusable    int    `json:"reusable"`
	Free        int    `json:"free"`
	Cap         int    `json:"cap"`
	ProviderCap int    `json:"provider_cap,omitempty"`
}
type Account struct {
	Provider         string   `json:"provider"`
	Account          string   `json:"account"`
	UsedPct          *float64 `json:"weekly_used_pct"`
	AsOf             string   `json:"as_of,omitempty"`
	ResetsAt         string   `json:"resets_at,omitempty"`
	Verdict          string   `json:"verdict"`
	Reason           string   `json:"reason"`
	WeeklyEvidence   string   `json:"weekly_evidence,omitempty"`
	FiveHourUsedPct  *float64 `json:"five_hour_used_pct"`
	FiveHourAsOf     string   `json:"five_hour_as_of,omitempty"`
	FiveHourResetsAt string   `json:"five_hour_resets_at,omitempty"`
	FiveHourEvidence string   `json:"five_hour_evidence,omitempty"`
	FiveHourSource   string   `json:"five_hour_source,omitempty"`
	FiveHourStatus   string   `json:"five_hour_status"`
	FiveHourReason   string   `json:"five_hour_reason"`
	LiveLanes        *int     `json:"live_lanes"`
	LiveLaneCoverage string   `json:"live_lane_coverage"`
	HelpersCoverage  string   `json:"helpers_coverage"`
}
type Squadron struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Title   string `json:"title"`
}
type Report struct {
	SchemaVersion     int        `json:"schema_version"`
	GeneratedAt       time.Time  `json:"generated_at"`
	Verdict           string     `json:"verdict"`
	Reason            string     `json:"reason"`
	BuildSlots        int        `json:"build_slots"`
	FreeBuildSlots    int        `json:"free_build_slots"`
	RunningBuilds     []Build    `json:"running_builds"`
	LoadPerCore       *float64   `json:"load_per_core"`
	FreeDiskBytes     *uint64    `json:"free_disk_bytes"`
	Workbenches       []Pool     `json:"workbenches"`
	OpenSquadrons     []Squadron `json:"open_squadrons"`
	Accounts          []Account  `json:"accounts"`
	Unavailable       []string   `json:"unavailable"`
	BuildLaneCap      int        `json:"build_lane_cap"`
	BuildLanesVerdict string     `json:"build_lanes_verdict"`
	VMHeadroomVerdict string     `json:"vm_headroom_verdict"`
	VMHeadroomReason  string     `json:"vm_headroom_reason"`
	// VMs lists running Tart VMs with whether the runner that booted or reused
	// each is still alive (internal/vmowner). Additive; read-only.
	VMs []vmowner.VM `json:"vms,omitempty"`
}

func Derive(r Report, now time.Time) Report {
	r.SchemaVersion, r.GeneratedAt = 1, now.UTC()
	r.BuildLaneCap = BuildLaneCap
	r.BuildLanesVerdict = "available"
	if len(r.RunningBuilds) >= BuildLaneCap {
		r.BuildLanesVerdict = "busy"
	}
	r.VMHeadroomVerdict, r.VMHeadroomReason = "unknown", "Disk space is not reported."
	if r.FreeDiskBytes != nil {
		r.VMHeadroomVerdict, r.VMHeadroomReason = "available", "At least 60 GiB is available for a VM build."
		if *r.FreeDiskBytes < VMDiskBytes {
			r.VMHeadroomVerdict, r.VMHeadroomReason = "busy", "A VM build requires at least 60 GiB of free disk space."
		}
	}
	if r.RunningBuilds == nil {
		r.RunningBuilds = []Build{}
	}
	if r.Workbenches == nil {
		r.Workbenches = []Pool{}
	}
	if r.OpenSquadrons == nil {
		r.OpenSquadrons = []Squadron{}
	}
	if r.Accounts == nil {
		r.Accounts = []Account{}
	}
	if r.Unavailable == nil {
		r.Unavailable = []string{}
	}
	busy := 0
	for _, b := range r.RunningBuilds {
		if b.Lane != "fast" {
			busy++
		}
	}
	r.FreeBuildSlots = max(0, r.BuildSlots-busy)
	for i := range r.Workbenches {
		p := &r.Workbenches[i]
		p.ProviderCap = workbenchlane.ProviderCap(p.Provider)
		p.Cap = workbenchlane.PoolSize(p.Provider, p.Cap)
		p.Free = max(0, p.Cap-p.Existing) + p.Reusable
	}
	r.Verdict, r.Reason = "available", "Measured resources have room for another lane."
	switch {
	case r.BuildLanesVerdict == "busy":
		r.Verdict, r.Reason = "busy", "The cap of three simultaneous build lanes has been reached."
	case r.BuildSlots > 0 && r.FreeBuildSlots == 0:
		r.Verdict, r.Reason = "busy", "All general build slots are occupied."
	case r.LoadPerCore != nil && *r.LoadPerCore > LoadLimit:
		r.Verdict, r.Reason = "busy", fmt.Sprintf("Load per core exceeds %.1f.", LoadLimit)
	case r.FreeDiskBytes != nil && *r.FreeDiskBytes < MinimumDiskBytes:
		r.Verdict, r.Reason = "busy", "Less than 20 GiB of disk space is available."
	case r.BuildSlots <= 0 || r.LoadPerCore == nil || r.FreeDiskBytes == nil || len(r.Unavailable) > 0:
		r.Verdict, r.Reason = "unknown", "Some capacity sources are unavailable."
	}
	eligible := false
	unknown := false
	for i := range r.Accounts {
		a := &r.Accounts[i]
		a.Verdict, a.Reason = "unknown", "Weekly usage is not reported."
		stamp, err := time.Parse(time.RFC3339, a.AsOf)
		switch {
		case a.UsedPct == nil && a.WeeklyEvidence == usagefleet.EvidenceNotApplicable:
			a.Verdict, a.Reason = "available", "This account is reported to have no weekly quota window."
		case a.UsedPct == nil:
		case math.IsNaN(*a.UsedPct) || math.IsInf(*a.UsedPct, 0) || *a.UsedPct < 0:
		case err != nil || stamp.After(now) || now.Sub(stamp) > time.Hour:
			a.Reason = "Weekly usage evidence is stale or has no valid timestamp."
		case *a.UsedPct >= accountCutoff(a.Provider):
			a.Verdict, a.Reason = "busy", fmt.Sprintf("Weekly usage has reached the %.0f percent stop threshold.", accountCutoff(a.Provider))
		default:
			a.Verdict, a.Reason = "available", "Weekly headroom is reported."
		}
		if a.Verdict == "available" {
			room := false
			for _, p := range r.Workbenches {
				if p.Provider == a.Provider && p.Free > 0 {
					room = true
				}
			}
			if !room {
				a.Verdict, a.Reason = "busy", "No free workbench is reported for this provider."
			}
		}
		a.FiveHourStatus, a.FiveHourReason = fiveHourVerdict(*a, now)
		if a.FiveHourStatus == "busy" {
			a.Verdict, a.Reason = "busy", a.FiveHourReason
		} else if a.Verdict == "available" && (a.FiveHourStatus == "unknown" || a.FiveHourStatus == "stale") {
			a.Verdict, a.Reason = "unknown", a.FiveHourReason
		}
		if a.LiveLaneCoverage == "" {
			a.LiveLaneCoverage = "unknown"
		}
		if a.HelpersCoverage == "" {
			a.HelpersCoverage = "unknown"
		}
		eligible = eligible || a.Verdict == "available"
		unknown = unknown || a.Verdict == "unknown"
	}
	if r.Verdict == "available" && !eligible {
		r.Verdict, r.Reason = "busy", "No account has both quota headroom and a free workbench."
		if unknown || len(r.Accounts) == 0 {
			r.Verdict, r.Reason = "unknown", "No account has confirmed quota headroom and a free workbench."
		}
	}
	sort.Slice(r.Workbenches, func(i, j int) bool {
		a, b := r.Workbenches[i], r.Workbenches[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Provider < b.Provider
	})
	sort.Slice(r.Accounts, func(i, j int) bool {
		a, b := r.Accounts[i], r.Accounts[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Account < b.Account
	})
	sort.Slice(r.OpenSquadrons, func(i, j int) bool { return r.OpenSquadrons[i].ID < r.OpenSquadrons[j].ID })
	sort.Strings(r.Unavailable)
	return r
}

func accountCutoff(provider string) float64 {
	if provider == "claude" {
		return 75
	}
	return UsageStop
}
