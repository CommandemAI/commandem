// Package modelpool picks an agent, model and account for a strength tier by
// the measured headroom of each candidate's tightest usage window. The picker
// is pure: usage rows, bound accounts and live-lane counts are inputs, and
// nothing here launches a turn or reads usage itself. Unknown or stale usage
// never ranks above known headroom.
package modelpool

import (
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/store"
)

// SchemaVersion is the model_pools.toml schema this build reads and writes.
const SchemaVersion = 1

// File is the name under the support directory.
const File = "model_pools.toml"

// WhenUnknown values.
const (
	FirstDeclared = "first_declared"
	Refuse        = "refuse"
)

// Entry is one declared candidate: an agent/model/effort plus the accounts it
// may run on. Accounts ["*"] (or empty) means every bound account.
type Entry struct {
	Agent         string   `toml:"agent"`
	Model         string   `toml:"model"`
	Effort        string   `toml:"effort"`
	Accounts      []string `toml:"accounts"`
	MaxUsedPct    float64  `toml:"max_used_pct"`
	BriefMaxChars int      `toml:"brief_max_chars"`
}

// Pool is the ordered entry list for one tier.
type Pool struct {
	Tier    string  `toml:"tier"`
	Entry   []Entry `toml:"entry"`
	builtIn bool
}

// Pools is the parsed file.
type Pools struct {
	SchemaVersion int    `toml:"schema_version"`
	WhenUnknown   string `toml:"when_unknown"`
	Pool          []Pool `toml:"pool"`
}

// Defaults are used when the file is absent (and for tiers it omits).
func Defaults() Pools {
	e := func(agent, model, effort string) Entry { return Entry{Agent: agent, Model: model, Effort: effort} }
	return Pools{SchemaVersion: SchemaVersion, WhenUnknown: FirstDeclared, Pool: []Pool{
		{Tier: string(roles.Super), builtIn: true, Entry: []Entry{e("claude", "opus", "high"), e("codex", "", "high")}},
		{Tier: string(roles.Worker), builtIn: true, Entry: []Entry{e("claude", "sonnet", ""), e("codex", "", "")}},
		{Tier: string(roles.Research), builtIn: true, Entry: []Entry{e("claude", "opus", ""), e("gemini", "", "")}},
		{Tier: string(roles.Trivial), builtIn: true, Entry: []Entry{e("claude", "haiku", "")}},
	}}
}

// Parse decodes and validates a file body. A newer schema is refused so a
// writer never rewrites what it does not understand.
func Parse(data []byte) (Pools, error) {
	var p Pools
	if _, err := toml.Decode(string(data), &p); err != nil {
		return Pools{}, fmt.Errorf("model_pools.toml: %w", err)
	}
	if p.SchemaVersion > SchemaVersion {
		return Pools{}, fmt.Errorf("model_pools.toml: schema_version %d is newer than this build understands (%d)", p.SchemaVersion, SchemaVersion)
	}
	switch p.WhenUnknown {
	case "":
		p.WhenUnknown = FirstDeclared
	case FirstDeclared, Refuse:
	default:
		return Pools{}, fmt.Errorf("model_pools.toml: when_unknown %q must be %s or %s", p.WhenUnknown, FirstDeclared, Refuse)
	}
	seen := map[string]bool{}
	for _, pool := range p.Pool {
		if !roles.Role(pool.Tier).Valid() {
			return Pools{}, fmt.Errorf("model_pools.toml: unknown tier %q", pool.Tier)
		}
		if seen[pool.Tier] {
			return Pools{}, fmt.Errorf("model_pools.toml: tier %q declared twice", pool.Tier)
		}
		seen[pool.Tier] = true
		for i, e := range pool.Entry {
			if e.Agent == "" {
				return Pools{}, fmt.Errorf("model_pools.toml: tier %q entry %d has no agent", pool.Tier, i+1)
			}
			if e.MaxUsedPct < 0 || e.MaxUsedPct > 100 {
				return Pools{}, fmt.Errorf("model_pools.toml: tier %q entry %d max_used_pct %v out of range", pool.Tier, i+1, e.MaxUsedPct)
			}
		}
	}
	return p, nil
}

// Merged fills tiers the file omits from the defaults.
func (p Pools) Merged() Pools {
	out := p
	have := map[string]bool{}
	for _, pool := range p.Pool {
		have[pool.Tier] = true
	}
	for _, d := range Defaults().Pool {
		if !have[d.Tier] {
			out.Pool = append(out.Pool, d)
		}
	}
	if out.WhenUnknown == "" {
		out.WhenUnknown = FirstDeclared
	}
	return out
}

// Load reads path. Absent means defaults. A corrupt file is quarantined to
// <path>.corrupt and read as defaults (note says so); a newer schema is an
// error and the file is left untouched.
func Load(path string) (p Pools, note string, err error) {
	data, rerr := os.ReadFile(path)
	if errors.Is(rerr, os.ErrNotExist) {
		return Defaults(), "", nil
	}
	if rerr != nil {
		return Pools{}, "", rerr
	}
	parsed, perr := Parse(data)
	if perr != nil {
		var newer bool
		var raw Pools
		if _, derr := toml.Decode(string(data), &raw); derr == nil && raw.SchemaVersion > SchemaVersion {
			newer = true
		}
		if newer {
			return Pools{}, "", perr
		}
		dst, qerr := store.QuarantineCorrupt(path)
		if qerr != nil {
			return Pools{}, "", qerr
		}
		return Defaults(), fmt.Sprintf("%v; moved to %s, using defaults", perr, dst), nil
	}
	return parsed.Merged(), "", nil
}
