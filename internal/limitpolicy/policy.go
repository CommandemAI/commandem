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
}

type Resolved struct {
	OnExhausted Action            `json:"on_exhausted"`
	WaitMax     string            `json:"wait_max"`
	Failover    []string          `json:"failover"`
	Then        Action            `json:"then"`
	Notify      bool              `json:"notify"`
	Windows     map[string]Action `json:"windows"`
	Sources     map[string]string `json:"sources"`
	Revision    string            `json:"revision"`
}

func Resolve(global, project support.LimitsConfig, session Session) (Resolved, error) {
	r := Resolved{
		OnExhausted: Stop, WaitMax: "6h", Then: Stop, Notify: true,
		Failover: []string{}, Windows: map[string]Action{}, Sources: map[string]string{
			"on_exhausted": "built-in", "wait_max": "built-in", "failover": "built-in",
			"then": "built-in", "notify": "built-in",
		},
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
	if err := r.Validate(); err != nil {
		return Resolved{}, err
	}
	b, _ := json.Marshal(struct {
		On      Action
		Wait    string
		Fail    []string
		Then    Action
		Notify  bool
		Windows map[string]Action
		Sources map[string]string
	}{r.OnExhausted, r.WaitMax, r.Failover, r.Then, r.Notify, r.Windows, r.Sources})
	sum := sha256.Sum256(b)
	r.Revision = "sha256:" + hex.EncodeToString(sum[:])
	return r, nil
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
func validWindow(w string) bool {
	return w == string(FiveHour) || w == string(SevenDay) || w == string(Daily) || w == string(Unknown)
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
