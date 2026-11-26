package buildslot

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/store"
)

// Load adaptation (2026-11-25 owner decision). Trigger: load hit ~300 with
// about nine lanes building; a fixed N is either too tight when the machine is
// idle or too loose when it is not. Mechanism: at acquire time, N floats
// between 2 and 4 on the 1-minute load average per core, with hysteresis so it
// does not flap around a threshold. It decides new acquisitions only; a held
// slot is never revoked. No daemon: the sample is a sysctl read, cached in
// scale.json for a few seconds so concurrent callers share one decision.
const (
	ScaleMin       = 2
	ScaleMax       = 4
	scaleHigh      = 2.0  // above this per core: ScaleMin
	scaleLow       = 0.75 // below this per core: ScaleMax
	scaleHighExit  = 1.75 // leave ScaleMin only below this
	scaleLowExit   = 0.95 // leave ScaleMax only above this
	scaleCacheSecs = 5
)

// NextSlots is the pure decision: prev is the last effective N, perCore the
// current load per core. Hysteresis: the band between an entry and exit line
// keeps the previous value.
func NextSlots(prev int, perCore float64) int {
	switch prev {
	case ScaleMin:
		if perCore >= scaleHighExit {
			return ScaleMin
		}
	case ScaleMax:
		if perCore <= scaleLowExit {
			return ScaleMax
		}
	}
	switch {
	case perCore > scaleHigh:
		return ScaleMin
	case perCore < scaleLow:
		return ScaleMax
	}
	return 3
}

// ScaleState is scale.json (schema 1, additive): the last decision.
type ScaleState struct {
	Schema      int       `json:"schema"`
	Effective   int       `json:"effective"`
	Base        int       `json:"base"`
	LoadPerCore float64   `json:"load_per_core"`
	SampledAt   time.Time `json:"sampled_at"`
	ChangedAt   time.Time `json:"changed_at,omitempty"`
}

// ScaleChange is one line of scale-changes.jsonl.
type ScaleChange struct {
	At          time.Time `json:"at"`
	From        int       `json:"from"`
	To          int       `json:"to"`
	LoadPerCore float64   `json:"load_per_core"`
}

// Scaler decides the effective slot count. Load, Now and CPUs are injectable.
type Scaler struct {
	Load func() float64
	Now  func() time.Time
	CPUs int
}

func (s Scaler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func scalePath() string        { return filepath.Join(Dir(), "scale.json") }
func scaleChangesPath() string { return filepath.Join(Dir(), "scale-changes.jsonl") }

// LoadAvg is the default load source: the 1-minute load average.
func LoadAvg() float64 { return llm.LoadAvg1() }

// ReadScale returns the last recorded decision, if any.
func ReadScale() (ScaleState, bool) {
	b, err := os.ReadFile(scalePath())
	if err != nil {
		return ScaleState{}, false
	}
	var st ScaleState
	if json.Unmarshal(b, &st) != nil || st.Effective < 1 {
		return ScaleState{}, false
	}
	return st, true
}

// Effective returns N for a new acquisition. base is the derived default; the
// result is base unchanged when it is below ScaleMax-1 (a small machine does
// not adapt). A recent shared decision is reused instead of resampling.
// A newer schema file is read as absent and left untouched, never rewritten.
func (s Scaler) Effective(base int) ScaleState {
	now := s.now()
	prev, had := ReadScale()
	if had && prev.Schema > 1 {
		return ScaleState{Schema: prev.Schema, Effective: base, Base: base, SampledAt: now}
	}
	if had && prev.Base == base && now.Sub(prev.SampledAt) >= 0 && now.Sub(prev.SampledAt) < scaleCacheSecs*time.Second {
		return prev
	}
	cpus := s.CPUs
	if cpus < 1 {
		cpus = runtime.NumCPU()
	}
	load := s.Load
	if load == nil {
		load = LoadAvg
	}
	perCore := load() / float64(cpus)
	cur := base
	if had && prev.Base == base {
		cur = prev.Effective
	}
	next := NextSlots(cur, perCore)
	st := ScaleState{Schema: 1, Effective: next, Base: base, LoadPerCore: perCore, SampledAt: now}
	if had && prev.Base == base {
		st.ChangedAt = prev.ChangedAt
	}
	if next != cur {
		st.ChangedAt = now
		_ = os.MkdirAll(Dir(), 0o755)
		if b, err := json.Marshal(ScaleChange{At: now, From: cur, To: next, LoadPerCore: perCore}); err == nil {
			_ = store.AppendLineCapped(scaleChangesPath(), b, 0o644, 500)
		}
	}
	if b, err := json.Marshal(st); err == nil {
		_ = os.MkdirAll(Dir(), 0o755)
		_ = store.WriteAtomic(scalePath(), b, 0o644)
	}
	return st
}

// ResolveEffective is Resolve plus load adaptation for the derived default on
// the 3-slot class. An env or pref value is fixed and never scaled.
func ResolveEffective(pref int, m Machine, sc Scaler) (n int, source string, st *ScaleState) {
	n, source, derived := resolve(pref, m)
	if !derived || n < 3 {
		return n, source, nil
	}
	r := sc.Effective(n)
	return r.Effective, fmt.Sprintf("%s; load-adaptive %d-%d", source, ScaleMin, ScaleMax), &r
}
