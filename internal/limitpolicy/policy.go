// Package limitpolicy resolves the quota-exhaustion rule that is frozen when
// a run is authorized. It owns precedence and validation; execution adapters
// consume the resulting value but do not reinterpret settings.
package limitpolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

type Action string

const (
	Wait     Action = "wait"
	Failover Action = "failover"
	Queue    Action = "queue"
	Stop     Action = "stop"
)

type NearAction string

const (
	NearIgnore   NearAction = "ignore"
	NearNotify   NearAction = "notify"
	NearPrepare  NearAction = "prepare"
	NearFailover NearAction = "failover"
)

type HandbackMode string

const (
	HandbackOff   HandbackMode = "off"
	HandbackOffer HandbackMode = "offer"
	HandbackAuto  HandbackMode = "auto"
)

type Window string

const (
	FiveHour Window = "five_hour"
	SevenDay Window = "seven_day"
	Daily    Window = "daily"
	Unknown  Window = "unknown"
)

type Session struct {
	OnExhausted string
	WaitMax     string
	// Failover, when non-nil, is this dispatch's chain. It may only NARROW
	// what the project (or global) config already declared: every link must
	// already appear in that chain, in order. A session can therefore drop
	// an identity it does not want this run to reach -- a non-nil, empty
	// slice disables failover entirely -- but it can never REACH a Profile
	// the committed config never authorized. Widening at the call site would
	// make the frozen rule a suggestion: the durable config is where an
	// identity is authorized, and one flag on one invocation is not that.
	Failover []string
}

type Resolved struct {
	OnExhausted Action            `json:"on_exhausted"`
	WaitMax     string            `json:"wait_max"`
	Failover    []string          `json:"failover"`
	Then        Action            `json:"then"`
	Notify      bool              `json:"notify"`
	Windows     map[string]Action `json:"windows"`
	Sources     map[string]string `json:"sources"`
	Near        NearResolved      `json:"near"`
	Handback    HandbackResolved  `json:"handback"`
	Revision    string            `json:"revision"`
}

type NearResolved struct {
	Action                NearAction     `json:"action"`
	MaxSignalAge          string         `json:"max_signal_age"`
	DestinationMaxUsedPct int            `json:"destination_max_used_pct"`
	Thresholds            map[string]int `json:"thresholds"`
}

type HandbackResolved struct {
	Mode         HandbackMode `json:"mode"`
	MaxSignalAge string       `json:"max_signal_age"`
}

func Resolve(global, project support.LimitsConfig, session Session) (Resolved, error) {
	// Built-in default (owner decision 2026-09-27, "turn the queuing across
	// multiple 5-hour limits on by default"): an unattended run that hits a
	// provider limit WAITS for the window to reset and resumes its own
	// session, rather than stopping. WaitMax 6h covers any single 5-hour
	// reset; a longer wait (a 7-day limit) falls through to Then.
	r := Resolved{
		OnExhausted: Wait, WaitMax: "6h", Then: Stop, Notify: true,
		Failover: []string{}, Windows: map[string]Action{}, Sources: map[string]string{
			"on_exhausted": "built-in", "wait_max": "built-in", "failover": "built-in",
			"then": "built-in", "notify": "built-in", "near.action": "built-in",
			"near.max_signal_age": "built-in", "near.destination_max_used_pct": "built-in",
			"near.thresholds.five_hour": "built-in", "near.thresholds.seven_day": "built-in",
			"handback.mode": "built-in", "handback.max_signal_age": "built-in",
		},
		Near: NearResolved{Action: NearPrepare, MaxSignalAge: "2m", DestinationMaxUsedPct: 80,
			Thresholds: map[string]int{string(FiveHour): 90, string(SevenDay): 95}},
		Handback: HandbackResolved{Mode: HandbackOffer, MaxSignalAge: "2m"},
	}
	apply := func(c support.LimitsConfig, source string) {
		if c.OnExhausted != "" {
			r.OnExhausted = Action(c.OnExhausted)
			r.Sources["on_exhausted"] = source
		}
		if c.WaitMax != "" {
			r.WaitMax = c.WaitMax
			r.Sources["wait_max"] = source
		}
		if c.Failover != nil {
			r.Failover = append([]string(nil), c.Failover...)
			r.Sources["failover"] = source
		}
		if c.Then != "" {
			r.Then = Action(c.Then)
			r.Sources["then"] = source
		}
		if c.Notify != nil {
			r.Notify = *c.Notify
			r.Sources["notify"] = source
		}
		for window, action := range c.Windows {
			r.Windows[normalizeWindow(window)] = Action(action)
			r.Sources["windows."+normalizeWindow(window)] = source
		}
		if c.Near.Action != "" {
			r.Near.Action = NearAction(c.Near.Action)
			r.Sources["near.action"] = source
		}
		if c.Near.MaxSignalAge != "" {
			r.Near.MaxSignalAge = c.Near.MaxSignalAge
			r.Sources["near.max_signal_age"] = source
		}
		if c.Near.DestinationMaxUsedPct != 0 {
			r.Near.DestinationMaxUsedPct = c.Near.DestinationMaxUsedPct
			r.Sources["near.destination_max_used_pct"] = source
		}
		for window, threshold := range c.Near.Thresholds {
			key := normalizeWindow(window)
			r.Near.Thresholds[key] = threshold
			r.Sources["near.thresholds."+key] = source
		}
		if c.Handback.Mode != "" {
			r.Handback.Mode = HandbackMode(c.Handback.Mode)
			r.Sources["handback.mode"] = source
		}
		if c.Handback.MaxSignalAge != "" {
			r.Handback.MaxSignalAge = c.Handback.MaxSignalAge
			r.Sources["handback.max_signal_age"] = source
		}
	}
	apply(global, "all")
	apply(project, "project")
	if session.OnExhausted != "" {
		r.OnExhausted = Action(session.OnExhausted)
		r.Sources["on_exhausted"] = "session"
	}
	if session.WaitMax != "" {
		r.WaitMax = session.WaitMax
		r.Sources["wait_max"] = "session"
	}
	if session.Failover != nil {
		narrowed, err := narrowFailover(r.Failover, session.Failover)
		if err != nil {
			return Resolved{}, err
		}
		r.Failover = narrowed
		r.Sources["failover"] = "session"
	}
	if err := r.Validate(); err != nil {
		return Resolved{}, err
	}
	b, _ := json.Marshal(struct {
		On       Action
		Wait     string
		Fail     []string
		Then     Action
		Notify   bool
		Windows  map[string]Action
		Near     NearResolved
		Handback HandbackResolved
		Sources  map[string]string
	}{r.OnExhausted, r.WaitMax, r.Failover, r.Then, r.Notify, r.Windows, r.Near, r.Handback, r.Sources})
	sum := sha256.Sum256(b)
	r.Revision = "sha256:" + hex.EncodeToString(sum[:])
	return r, nil
}

// narrowFailover accepts only an ordered subsequence of the declared chain.
// Order is part of the authorization: the chain states which identity is tried
// after which, and a reordering would reach a Profile under conditions the
// config never described.
func narrowFailover(declared, requested []string) ([]string, error) {
	out := make([]string, 0, len(requested))
	next := 0
	for _, raw := range requested {
		link := strings.TrimSpace(raw)
		if link == "" {
			continue
		}
		found := -1
		for i := next; i < len(declared); i++ {
			if strings.TrimSpace(declared[i]) == link {
				found = i
				break
			}
		}
		if found < 0 {
			if slicesContain(declared, link) {
				return nil, fmt.Errorf("limits.failover %q reorders the declared chain; a session may only drop links, not resequence them", link)
			}
			return nil, fmt.Errorf("limits.failover %q is not declared by this project; a session may only narrow the declared chain %v", link, declared)
		}
		out = append(out, link)
		next = found + 1
	}
	return out, nil
}

func slicesContain(haystack []string, needle string) bool {
	for _, v := range haystack {
		if strings.TrimSpace(v) == needle {
			return true
		}
	}
	return false
}

func (r Resolved) Validate() error {
	if !validAction(r.OnExhausted) {
		return fmt.Errorf("limits.on_exhausted must be wait|failover|queue|stop, got %q", r.OnExhausted)
	}
	if r.Then != Queue && r.Then != Stop {
		return fmt.Errorf("limits.then must be queue|stop, got %q", r.Then)
	}
	if d, err := time.ParseDuration(r.WaitMax); err != nil || d < 0 {
		return fmt.Errorf("limits.wait_max must be a non-negative Go duration, got %q", r.WaitMax)
	}
	for window, action := range r.Windows {
		if !validWindow(window) {
			return fmt.Errorf("unknown limits window %q", window)
		}
		if !validAction(action) {
			return fmt.Errorf("limits.windows.%s must be wait|failover|queue|stop, got %q", window, action)
		}
	}
	for _, link := range r.Failover {
		if err := ValidateLink(link); err != nil {
			return err
		}
	}
	if !validNearAction(r.Near.Action) {
		return fmt.Errorf("limits.near.action must be ignore|notify|prepare|failover, got %q", r.Near.Action)
	}
	if d, err := time.ParseDuration(r.Near.MaxSignalAge); err != nil || d <= 0 {
		return fmt.Errorf("limits.near.max_signal_age must be a positive Go duration, got %q", r.Near.MaxSignalAge)
	}
	if r.Near.DestinationMaxUsedPct < 1 || r.Near.DestinationMaxUsedPct > 100 {
		return fmt.Errorf("limits.near.destination_max_used_pct must be 1-100, got %d", r.Near.DestinationMaxUsedPct)
	}
	for window, threshold := range r.Near.Thresholds {
		if !validWindow(window) {
			return fmt.Errorf("unknown limits.near threshold window %q", window)
		}
		if threshold < 1 || threshold > 100 {
			return fmt.Errorf("limits.near.thresholds.%s must be 1-100, got %d", window, threshold)
		}
	}
	if r.Handback.Mode != HandbackOff && r.Handback.Mode != HandbackOffer && r.Handback.Mode != HandbackAuto {
		return fmt.Errorf("limits.handback.mode must be off|offer|auto, got %q", r.Handback.Mode)
	}
	if d, err := time.ParseDuration(r.Handback.MaxSignalAge); err != nil || d <= 0 {
		return fmt.Errorf("limits.handback.max_signal_age must be a positive Go duration, got %q", r.Handback.MaxSignalAge)
	}
	return nil
}

func (r Resolved) ActionFor(window Window) (Action, string) {
	key := normalizeWindow(string(window))
	if action, ok := r.Windows[key]; ok {
		return action, r.Sources["windows."+key]
	}
	return r.OnExhausted, r.Sources["on_exhausted"]
}

func (r Resolved) WaitDuration() time.Duration { d, _ := time.ParseDuration(r.WaitMax); return d }
func (r Resolved) NearSignalAge() time.Duration {
	d, _ := time.ParseDuration(r.Near.MaxSignalAge)
	return d
}
func (r Resolved) HandbackSignalAge() time.Duration {
	d, _ := time.ParseDuration(r.Handback.MaxSignalAge)
	return d
}

func ValidateLink(link string) error {
	parts := strings.SplitN(strings.TrimSpace(link), ":", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
		return fmt.Errorf("invalid limits.failover link %q (want account:name, model:name, or agent:name[@account])", link)
	}
	switch parts[0] {
	case "account", "model", "agent":
		return nil
	}
	return fmt.Errorf("invalid limits.failover link %q", link)
}

func validAction(a Action) bool { return a == Wait || a == Failover || a == Queue || a == Stop }
func validNearAction(a NearAction) bool {
	return a == NearIgnore || a == NearNotify || a == NearPrepare || a == NearFailover
}

// KnownWindows lists the window names Validate accepts, in display order. The
// Settings editor reads it through `limits --json` instead of keeping a copy.
func KnownWindows() []string {
	return []string{string(FiveHour), string(SevenDay), string(Daily), string(Unknown)}
}

func validWindow(w string) bool {
	for _, known := range KnownWindows() {
		if w == known {
			return true
		}
	}
	return false
}
func normalizeWindow(w string) string {
	w = strings.ToLower(strings.TrimSpace(w))
	switch w {
	case "5h", "five-hour", "fivehour":
		return string(FiveHour)
	case "7d", "seven-day", "sevenday", "weekly":
		return string(SevenDay)
	}
	return w
}
