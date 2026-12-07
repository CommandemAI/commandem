// Package opsmetrics rolls existing fleet state into the numbers the Admiral's
// fleet-metrics triggers (rules T14 to T18) read (Mission m-c69b1011). It reads
// only sources Commandem already writes; it never probes a provider. Every
// field names its source and as_of, and an unreadable source is listed, never
// silently dropped.
package opsmetrics

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// SchemaVersion of ops_samples.jsonl and metrics_daily.jsonl lines.
const SchemaVersion = 1

// Field is one reported number with its provenance.
type Field struct {
	Value  any    `json:"value"`
	Source string `json:"source"`
	AsOf   string `json:"as_of,omitempty"`
}

// Rollup is the `metrics --ops --json` body (top-level key "ops").
type Rollup struct {
	SchemaVersion int              `json:"schema_version"`
	AsOf          string           `json:"as_of"`
	Fields        map[string]Field `json:"fields"`
	Accounts      []Account        `json:"accounts"`
	Lanes         []Lane           `json:"lanes"`
	Unavailable   []string         `json:"unavailable"`
	// Snapshot is what the rules read; not serialized.
	Snapshot        rules.OpsSnapshot `json:"-"`
	supportComplete bool
}

// Account is one provider account window with its derived pace.
type Account struct {
	Provider    string   `json:"provider"`
	Account     string   `json:"account"`
	Window      string   `json:"window"`
	UsedPct     *float64 `json:"used_pct"`
	ResetsAt    string   `json:"resets_at,omitempty"`
	RatePerHour *float64 `json:"rate_per_hour"`
	Source      string   `json:"source"`
	Stale       bool     `json:"stale"`
	Reserved    bool     `json:"reserved"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// Lane is one live chat lane.
type Lane struct {
	Name        string `json:"name"`
	Project     string `json:"project"`
	Agent       string `json:"agent"`
	LastTurnEnd string `json:"last_turn_end,omitempty"`
	State       string `json:"state"`
}

// Inputs are the already-read sources. The caller reads them so this package
// stays deterministic and testable.
type Inputs struct {
	Now         time.Time
	Usage       []usagefleet.Row
	UsageErr    error
	Lanes       []chatlanes.Entry
	LanesErr    error
	LastLanding time.Time // commit time of main; zero when none
	ReadyHeads  int       // open handoffs not yet on main
	OldestReady string
	// SupersededHeads counts open handoffs whose commits are all
	// patch-equivalent to main (cherry-picked or rebased): not waiting.
	SupersededHeads int
	ReadyKnown      bool // false leaves ready_heads null
	LandingErr      error
	Samples         []Sample // recent ops_samples.jsonl lines, oldest first
	Support         DiskUsage
	PrevDaily       *Daily // yesterday's daily line, for growth; nil when none
	Reserved        map[string]bool
	StaleAfter      time.Duration // a usage reading older than this is stale
	// SameAccount is the usage fleet's sign-in grouping (usagefleet.SameAccount).
	// Collect copies each profile's fingerprint onto the account. It does not
	// read auth files itself.
	SameAccount []agentaccount.SameAccountGroup
}

// Sample is one account's used_pct at one time (ops_samples.jsonl).
type Sample struct {
	SchemaVersion int     `json:"schema_version"`
	At            string  `json:"at"`
	Provider      string  `json:"provider"`
	Account       string  `json:"account"`
	Window        string  `json:"window"`
	UsedPct       float64 `json:"used_pct"`
}

// Daily is one metrics_daily.jsonl line.
type Daily struct {
	SchemaVersion   int    `json:"schema_version"`
	Date            string `json:"date"`
	SupportBytes    int64  `json:"support_bytes"`
	SupportComplete bool   `json:"support_complete"`
	LiveLanes       int    `json:"live_lanes"`
	LastLanding     string `json:"last_landing,omitempty"`
}

// DiskUsage is a bounded walk of the support directory.
type DiskUsage struct {
	Bytes   int64
	Partial bool
	Top     []string
	Err     error
}

// PaceWindow is how far back samples feed an account's rate.
const PaceWindow = 6 * time.Hour

// SignInFingerprints indexes a usagefleet.SameAccount result by
// provider/account. An empty fingerprint never groups a profile.
func SignInFingerprints(groups []agentaccount.SameAccountGroup) map[string]string {
	out := map[string]string{}
	for _, g := range groups {
		fp := strings.TrimSpace(g.Fingerprint)
		if fp == "" {
			continue
		}
		provider := strings.ToLower(strings.TrimSpace(g.Provider))
		for _, acct := range g.Accounts {
			acct = strings.TrimSpace(acct)
			if provider == "" || acct == "" {
				continue
			}
			out[provider+"/"+acct] = fp
		}
	}
	return out
}

// Collect builds the rollup and the rules snapshot from the inputs.
func Collect(in Inputs) Rollup {
	asOf := in.Now.UTC().Format(time.RFC3339)
	r := Rollup{SchemaVersion: SchemaVersion, AsOf: asOf, Fields: map[string]Field{}, Accounts: []Account{}, Lanes: []Lane{}, Unavailable: []string{}}
	snap := rules.OpsSnapshot{}

	if in.LandingErr != nil {
		r.Unavailable = append(r.Unavailable, "main branch history")
	} else if !in.LastLanding.IsZero() {
		snap.LastLanding = in.LastLanding
		r.Fields["last_landing"] = Field{Value: in.LastLanding.UTC().Format(time.RFC3339), Source: "git log -1 main", AsOf: asOf}
	}
	if in.ReadyKnown {
		snap.ReadyHeads, snap.OldestReady = in.ReadyHeads, in.OldestReady
		r.Fields["ready_heads"] = Field{Value: in.ReadyHeads, Source: "done-receipts.jsonl open handoffs not on main (24 h)", AsOf: asOf}
		r.Fields["superseded_heads"] = Field{Value: in.SupersededHeads, Source: "done-receipts.jsonl open handoffs patch-equivalent to main (git cherry), not counted as ready", AsOf: asOf}
	} else {
		r.Fields["ready_heads"] = Field{Value: nil, Source: "not collected", AsOf: asOf}
	}

	if in.LanesErr != nil {
		r.Unavailable = append(r.Unavailable, "chat_processes.json")
	} else {
		for _, e := range in.Lanes {
			if e.State == "" || e.State == "dead" || e.State == "stopped" {
				continue
			}
			l := Lane{Name: str(e.Address), Project: str(e.Project), Agent: str(e.Agent), LastTurnEnd: str(e.LastTurnEnd), State: e.State}
			r.Lanes = append(r.Lanes, l)
			snap.LiveLanes++
			ol := rules.OpsLane{Name: l.Name, Project: l.Project}
			if t, err := time.Parse(time.RFC3339, l.LastTurnEnd); err == nil {
				ol.LastTurnEnd = t
			}
			// ReadyTask stays "" until squadron/Mission queues are joined in, so
			// T15 cannot fire on a guess.
			snap.Lanes = append(snap.Lanes, ol)
		}
		r.Fields["live_lanes"] = Field{Value: snap.LiveLanes, Source: "chat_processes.json", AsOf: asOf}
	}

	signIn := SignInFingerprints(in.SameAccount)
	if in.UsageErr != nil {
		r.Unavailable = append(r.Unavailable, "usage fleet")
	} else {
		for _, row := range in.Usage {
			if row.UsedPct == nil {
				continue
			}
			a := Account{Provider: row.Provider, Account: row.Account, Window: row.Window, UsedPct: row.UsedPct, ResetsAt: row.ResetsAt, Source: row.Source}
			key := row.Provider + "/" + row.Account
			a.Reserved = in.Reserved[key]
			a.Fingerprint = signIn[strings.ToLower(strings.TrimSpace(row.Provider))+"/"+strings.TrimSpace(row.Account)]
			if in.StaleAfter > 0 && row.Freshness != nil && time.Duration(*row.Freshness)*time.Second > in.StaleAfter {
				a.Stale = true
			}
			if rate, ok := paceRate(in.Samples, row.Provider, row.Account, row.Window, *row.UsedPct, in.Now); ok {
				a.RatePerHour = &rate
			}
			r.Accounts = append(r.Accounts, a)
			oa := rules.OpsAccount{Provider: a.Provider, Account: a.Account, UsedPct: *a.UsedPct, Source: a.Source, Stale: a.Stale, Reserved: a.Reserved, Fingerprint: a.Fingerprint}
			if t, err := time.Parse(time.RFC3339, a.ResetsAt); err == nil {
				oa.ResetsAt = t
			}
			if a.RatePerHour != nil {
				oa.RatePerHour = *a.RatePerHour
			}
			snap.Accounts = append(snap.Accounts, oa)
		}
	}

	if in.Support.Err != nil {
		r.Unavailable = append(r.Unavailable, "support directory size")
	} else {
		r.supportComplete = !in.Support.Partial
		snap.SupportBytes = in.Support.Bytes
		snap.SupportTop = in.Support.Top
		src := "bounded walk of the support directory"
		if in.Support.Partial {
			src += " (partial: cap reached, lower bound)"
		}
		r.Fields["support_bytes"] = Field{Value: in.Support.Bytes, Source: src, AsOf: asOf}
		if r.supportComplete && in.PrevDaily != nil && in.PrevDaily.SupportComplete && in.PrevDaily.SupportBytes > 0 && in.Support.Bytes > in.PrevDaily.SupportBytes {
			snap.GrowthPerDay = in.Support.Bytes - in.PrevDaily.SupportBytes
			r.Fields["support_growth_per_day"] = Field{Value: snap.GrowthPerDay, Source: "metrics_daily.jsonl (" + in.PrevDaily.Date + ")", AsOf: asOf}
		}
	}
	snap.Unavailable = append([]string(nil), r.Unavailable...)
	r.Snapshot = snap
	return r
}

// paceRate is the account's own percent-per-hour over PaceWindow: the
// oldest in-window sample against the current reading. A drop (a reset
// inside the window) or fewer than an hour of history gives no rate.
func paceRate(samples []Sample, provider, account, window string, now float64, at time.Time) (float64, bool) {
	cutoff := at.Add(-PaceWindow)
	for _, s := range samples {
		if s.Provider != provider || s.Account != account || s.Window != window {
			continue
		}
		t, err := time.Parse(time.RFC3339, s.At)
		if err != nil || t.Before(cutoff) {
			continue
		}
		hours := at.Sub(t).Hours()
		if hours < 1 || now < s.UsedPct {
			return 0, false
		}
		return (now - s.UsedPct) / hours, true
	}
	return 0, false
}

// SamplesFor returns the sample lines to append for this rollup.
func SamplesFor(r Rollup) []Sample {
	var out []Sample
	for _, a := range r.Accounts {
		if a.UsedPct == nil {
			continue
		}
		out = append(out, Sample{SchemaVersion: SchemaVersion, At: r.AsOf, Provider: a.Provider, Account: a.Account, Window: a.Window, UsedPct: *a.UsedPct})
	}
	return out
}

// ReadSamples reads ops_samples.jsonl lines newer than since (oldest first);
// a missing file is empty, a bad line is skipped.
func ReadSamples(path string, since time.Time) ([]Sample, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Sample
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var s Sample
		if json.Unmarshal(sc.Bytes(), &s) != nil {
			continue
		}
		if t, err := time.Parse(time.RFC3339, s.At); err == nil && !t.Before(since) {
			out = append(out, s)
		}
	}
	return out, sc.Err()
}

// AppendSamples appends one line per sample.
func AppendSamples(path string, samples []Sample) error {
	for _, s := range samples {
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if err := store.AppendLine(path, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// ReadDaily returns the newest metrics_daily.jsonl line dated before day.
func ReadDaily(path, day string) (*Daily, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var best *Daily
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var d Daily
		if json.Unmarshal(sc.Bytes(), &d) != nil || d.Date >= day {
			continue
		}
		if best == nil || d.Date > best.Date {
			c := d
			best = &c
		}
	}
	return best, sc.Err()
}

// AppendDaily writes today's line once (idempotent per date).
func AppendDaily(path string, r Rollup, now time.Time) (bool, error) {
	day := now.UTC().Format("2006-01-02")
	if raw, err := os.ReadFile(path); err == nil && strings.Contains(string(raw), `"date":"`+day+`"`) {
		return false, nil
	}
	d := Daily{SchemaVersion: SchemaVersion, Date: day, SupportBytes: r.Snapshot.SupportBytes, SupportComplete: r.supportComplete, LiveLanes: r.Snapshot.LiveLanes}
	if !r.Snapshot.LastLanding.IsZero() {
		d.LastLanding = r.Snapshot.LastLanding.UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	return true, store.AppendLine(path, b, 0o600)
}

// SupportSize walks dir within a time and entry budget; on hitting either it
// returns a lower bound marked Partial. Top lists the three largest children.
func SupportSize(dir string, budget time.Duration, maxEntries int) DiskUsage {
	start := time.Now()
	var u DiskUsage
	per := map[string]int64{}
	n := 0
	stop := fs.SkipAll
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			u.Partial = true
			return nil
		}
		n++
		if n > maxEntries || time.Since(start) > budget {
			u.Partial = true
			return stop
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				u.Bytes += info.Size()
				if rel, err := filepath.Rel(dir, p); err == nil {
					per[strings.SplitN(rel, string(filepath.Separator), 2)[0]] += info.Size()
				}
			} else {
				u.Partial = true
			}
		}
		return nil
	})
	if err != nil {
		u.Err = err
	}
	if _, serr := os.Stat(dir); serr != nil {
		u.Err = serr
	}
	type kv struct {
		k string
		v int64
	}
	var list []kv
	for k, v := range per {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v })
	for i := 0; i < len(list) && i < 3; i++ {
		u.Top = append(u.Top, list[i].k)
	}
	return u
}

// LastReceipt returns the newest "at" in done-receipts.jsonl.
func LastReceipt(path string) (time.Time, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	var last time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var r struct {
			At string `json:"at"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		if t, err := time.Parse(time.RFC3339, r.At); err == nil && t.After(last) {
			last = t
		}
	}
	return last, sc.Err()
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
