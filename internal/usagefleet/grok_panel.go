package usagefleet

// Grok plan usage from the CLI's own /usage panel.
//
// Evidence (2026-12-09, grok 1.0.106): `grok usage --json` needs a "background
// service" (the leader). No leader runs, even while the interactive TUI is up
// (`grok leader list`: none), so the JSON verb exits 1 and says to run /usage
// inside grok. The panel is the only source, so the reader drives
// `grok --no-alt-screen` in a pty, opens /usage, parses the painted screen
// and exits. No model call is made and no secret is read or stored.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	GrokPanelSource = "grok /usage panel"
	// GrokPanelMinInterval is the least time between two spawns of the CLI for
	// one profile, whether the last read worked or not.
	GrokPanelMinInterval = 10 * time.Minute
)

// GrokReasonNotRead is the unknown reason before any panel read is cached.
const GrokReasonNotRead = "the Grok /usage panel has not been read yet: usage is unknown (run commandem usage --fleet without --cached)"

// GrokPanelReading is one parse of the Weekly limit section.
type GrokPanelReading struct {
	Plan     string
	UsedPct  float64
	ResetsAt time.Time
	AsOf     time.Time
}

var (
	grokWeeklyLine  = regexp.MustCompile(`^Weekly limit \(([^()]+)\)$`)
	grokPercentLine = regexp.MustCompile(`^[█▓▒░▏▎▍▌▋▊▉ ]+\s(\d{1,3}(?:\.\d+)?)%$`)
	grokResetLine   = regexp.MustCompile(`^Resets: ([A-Za-z]+) (\d{1,2}), (\d{1,2}):(\d{2})$`)
)

// panelCells keeps the text inside the modal's side borders, so background
// text painted to the left or right of it never reaches the parser.
func panelCell(line string) string {
	if first, last := strings.Index(line, "│"), strings.LastIndex(line, "│"); first >= 0 && last > first {
		line = line[first+len("│") : last]
	}
	return strings.TrimSpace(line)
}

// parseGrokPanel reads "Weekly limit (<plan>)", the bar's percent and the
// "Resets:" line from the rendered screen. Anything else is an error: the
// caller reports unknown, never a guess. now only picks the reset's year, and
// the panel's clock is taken as the machine's local time.
func parseGrokPanel(text string, now time.Time) (GrokPanelReading, error) {
	lines := strings.Split(text, "\n")
	weekly := -1
	for i, l := range lines {
		if strings.Contains(l, "Weekly limit") {
			if weekly >= 0 {
				return GrokPanelReading{}, errors.New("the panel shows more than one Weekly limit")
			}
			weekly = i
		}
	}
	if weekly < 0 {
		return GrokPanelReading{}, errors.New("the panel has no Weekly limit section")
	}
	m := grokWeeklyLine.FindStringSubmatch(panelCell(lines[weekly]))
	if m == nil {
		return GrokPanelReading{}, errors.New("the Weekly limit line has no plan name")
	}
	out := GrokPanelReading{Plan: strings.TrimSpace(m[1]), AsOf: now}
	var havePct, haveReset bool
	for _, l := range lines[weekly+1 : min(len(lines), weekly+9)] {
		cell := panelCell(l)
		if pm := grokPercentLine.FindStringSubmatch(cell); pm != nil {
			v, err := strconv.ParseFloat(pm[1], 64)
			if havePct || err != nil || v < 0 || v > 100 {
				return GrokPanelReading{}, errors.New("the Weekly limit percent is ambiguous or out of range")
			}
			out.UsedPct, havePct = v, true
		} else if rm := grokResetLine.FindStringSubmatch(cell); rm != nil {
			if haveReset {
				return GrokPanelReading{}, errors.New("the Weekly limit reset is ambiguous")
			}
			t, err := grokResetTime(rm[1], rm[2], rm[3], rm[4], now)
			if err != nil {
				return GrokPanelReading{}, err
			}
			out.ResetsAt, haveReset = t, true
		}
	}
	switch {
	case !havePct:
		return GrokPanelReading{}, errors.New("the Weekly limit section has no readable percent")
	case !haveReset:
		return GrokPanelReading{}, errors.New("the Weekly limit section has no readable reset time")
	}
	return out, nil
}

func grokResetTime(month, day, hour, minute string, now time.Time) (time.Time, error) {
	parse := func(year int) (time.Time, error) {
		d, _ := strconv.Atoi(day)
		h, _ := strconv.Atoi(hour)
		mi, _ := strconv.Atoi(minute)
		if h > 23 || mi > 59 {
			return time.Time{}, errors.New("the Weekly limit reset time is not a clock time")
		}
		t, err := time.ParseInLocation("January 2 2006 15:04", fmt.Sprintf("%s %d %d %02d:%02d", month, d, year, h, mi), now.Location())
		if err != nil || t.Day() != d {
			return time.Time{}, errors.New("the Weekly limit reset date is not a date")
		}
		return t, nil
	}
	t, err := parse(now.Year())
	if err != nil {
		return time.Time{}, err
	}
	// A weekly reset is always ahead; a date well behind now is next year's.
	if t.Before(now.Add(-36 * time.Hour)) {
		return parse(now.Year() + 1)
	}
	return t, nil
}

// grokPanelCache is the on-disk record: the last attempt and what it read.
// It holds no credentials, only the percent, plan, reset and a failure reason.
type grokPanelCache struct {
	Schema     int       `json:"schema"`
	NextLookup time.Time `json:"next_lookup"`
	AsOf       time.Time `json:"as_of"`
	Plan       string    `json:"plan,omitempty"`
	UsedPct    *float64  `json:"used_pct"`
	ResetsAt   time.Time `json:"resets_at,omitempty"`
	Failure    string    `json:"failure,omitempty"`
}

func grokPanelCachePath(home string) string {
	sum := sha256.Sum256([]byte(home))
	return support.InspectionPath(fmt.Sprintf("usage_fleet_grok_panel_%x.json", sum[:12]))
}

func (c grokPanelCache) usage(now time.Time) GrokUsage {
	signed := true
	out := GrokUsage{SignedIn: &signed}
	switch {
	case c.UsedPct == nil && c.Failure != "":
		out.Reason = "the Grok /usage panel could not be read (" + c.Failure + "): usage is unknown"
	case c.UsedPct == nil:
		out.Reason = GrokReasonNotRead
	case !c.ResetsAt.IsZero() && !now.Before(c.ResetsAt):
		out.Reason = "the cached Grok reading is from before its weekly reset: usage is unknown until the next read"
	default:
		reading := GrokPanelReading{Plan: c.Plan, UsedPct: *c.UsedPct, ResetsAt: c.ResetsAt, AsOf: c.AsOf}
		out.UsedPct, out.Panel = &reading.UsedPct, &reading
	}
	return out
}

// readGrokPanelCached returns the profile's plan usage. A cached-only read
// (noProbe) never starts the CLI. A probing read starts it at most once per
// GrokPanelMinInterval, debiting before the spawn so a crash or a concurrent
// command cannot run it again inside the interval. A failed read is recorded
// as a failure and reads unknown: the previous value is never reused.
func readGrokPanelCached(ctx context.Context, home string, now time.Time, noProbe bool,
	read func(context.Context, string) (GrokPanelReading, error)) GrokUsage {
	path := grokPanelCachePath(home)
	load := func() grokPanelCache {
		var c grokPanelCache
		if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &c) != nil {
			c = grokPanelCache{}
		}
		return c
	}
	if path == "" {
		return grokPanelCache{}.usage(now)
	}
	cached := load()
	if noProbe || now.Before(cached.NextLookup) || ctx.Err() != nil || read == nil {
		return cached.usage(now)
	}
	unlock, ok, err := store.TryLock(path)
	if err != nil || !ok {
		return cached.usage(now)
	}
	defer unlock()
	if cached = load(); now.Before(cached.NextLookup) {
		return cached.usage(now)
	}
	save := func(c grokPanelCache) {
		c.Schema = 1
		if raw, err := json.Marshal(c); err == nil {
			_ = store.WriteAtomic(path, raw, 0600)
		}
	}
	save(grokPanelCache{NextLookup: now.Add(GrokPanelMinInterval), Failure: "a read was started and did not finish"})
	reading, err := read(ctx, home)
	if err != nil {
		c := grokPanelCache{NextLookup: now.Add(GrokPanelMinInterval), AsOf: now, Failure: err.Error()}
		save(c)
		return c.usage(now)
	}
	used := reading.UsedPct
	c := grokPanelCache{NextLookup: now.Add(GrokPanelMinInterval), AsOf: reading.AsOf, Plan: reading.Plan, UsedPct: &used, ResetsAt: reading.ResetsAt}
	save(c)
	return c.usage(now)
}
