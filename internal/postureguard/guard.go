package postureguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Call names one gated tool call the guard may attribute a change to. Preview
// must already be redacted and capped by the caller (it is stored as given);
// the guard also stores a hash of it so two identical calls correlate.
type Call struct {
	ID, Project, Agent, Session, Tool, Preview string
}

// Flag is one record in posture_flags.jsonl. The first block of fields matches
// the shape the approval journal's posture flags already use (v, id, ts, file,
// project, agent, session, tool); the rest are additive.
type Flag struct {
	V       int    `json:"v"`
	ID      string `json:"id"` // "<call id or 'external'>:<file>:<ts>"
	TS      string `json:"ts"`
	File    string `json:"file"`
	Project string `json:"project,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Session string `json:"session,omitempty"`
	Tool    string `json:"tool,omitempty"`

	Detection  string   `json:"detection"`  // always "effect"
	Attributed string   `json:"attributed"` // call | ambiguous | external
	Effect     string   `json:"effect"`     // created | modified | removed | replaced
	Entries    string   `json:"entries,omitempty"`
	Preview    string   `json:"preview,omitempty"`
	PreviewSHA string   `json:"preview_sha256,omitempty"`
	CallIDs    []string `json:"call_ids,omitempty"`    // every call that could have caused it
	AfterCalls bool     `json:"after_calls,omitempty"` // external, but this gate had allowed calls
	BeforeSize int64    `json:"before_size"`
	AfterSize  int64    `json:"after_size"`
	BeforeHash string   `json:"before_hash,omitempty"`
	AfterHash  string   `json:"after_hash,omitempty"`
}

// Guard keeps the baseline and the calls since it. Safe for concurrent use.
type Guard struct {
	targets  []Target
	flagPath string
	sink     func(Flag) // journal hook; called OUTSIDE the guard's lock

	mu      sync.Mutex
	base    Snapshot
	pending []Call // allowed by THIS gate since the last check
	allowed bool   // this gate has allowed at least one call, ever
	now     func() time.Time
	// ownerOff is the size of the owner-edit record at the baseline: only lines
	// appended after it are honored.
	ownerOff int64
}

// live is every open guard in this process, so a write the owner makes through
// this process (policy.AddGrant) can rebase the one file it wrote in all of
// them. Without it, a second gate's owner edit would be blamed on this gate's
// pending call.
var (
	liveMu sync.Mutex
	live   = map[*Guard]struct{}{}
)

// New takes the baseline now. flagPath is posture_flags.jsonl; sink may be nil.
func New(targets []Target, flagPath string, sink func(Flag)) *Guard {
	g := &Guard{targets: targets, flagPath: flagPath, sink: sink, now: time.Now}
	g.base = Take(targets)
	g.ownerOff = ownerEditsSize(flagPath)
	liveMu.Lock()
	live[g] = struct{}{}
	liveMu.Unlock()
	return g
}

// Close runs the last check and retires the guard.
func (g *Guard) Close() []Flag {
	out := g.Check()
	liveMu.Lock()
	delete(live, g)
	liveMu.Unlock()
	return out
}

// RebaseFile re-fingerprints, in every open guard, only the target whose path
// is path: the caller has just written it on the owner's behalf. Call it
// synchronously after the write, never for a file an agent could also be
// writing (policy.toml, settings.toml) and never for a write that did not
// happen. A change an agent made to the same file earlier in the same
// interval is absorbed with it: a residual, because there is no way to tell
// the two writes apart afterwards.
func RebaseFile(path string) {
	path = filepath.Clean(path)
	liveMu.Lock()
	gs := make([]*Guard, 0, len(live))
	for g := range live {
		gs = append(gs, g)
	}
	liveMu.Unlock()
	for _, g := range gs {
		g.mu.Lock()
		for _, t := range g.targets {
			if filepath.Clean(t.Path) == path {
				g.base[t.Name] = fingerprint(t)
			}
		}
		g.mu.Unlock()
	}
}

// Check diffs now against the baseline, records what changed, and rebases.
// It returns the records written.
func (g *Guard) Check() []Flag {
	g.mu.Lock()
	out := g.checkLocked()
	g.mu.Unlock()
	g.emit(out)
	return out
}

// Allowed is called when the gate lets a call run: it first accounts for
// anything that changed since the last check (so it is not blamed on this
// call), then registers the call as the suspect for what follows.
func (g *Guard) Allowed(c Call) []Flag {
	g.mu.Lock()
	out := g.checkLocked()
	g.pending = append(g.pending, c)
	g.allowed = true
	g.mu.Unlock()
	g.emit(out)
	return out
}

// checkLocked takes ONE snapshot, diffs it against the baseline, attributes
// each change, and makes that same snapshot the new baseline (so there is no
// gap between a diff snapshot and a rebase snapshot). The guard's own appends
// to posture_flags.jsonl need no special rebase: append-only targets tolerate
// growth.
func (g *Guard) checkLocked() []Flag {
	cur := Take(g.targets)
	changes := Diff(g.targets, g.base, cur)
	changes, ownerChanges := splitOwnerEdits(g.flagPath, g.ownerOff, changes)
	g.ownerOff = ownerEditsSize(g.flagPath)
	now := g.now().UTC()
	var out []Flag
	for _, ch := range changes {
		f := Flag{V: 1, TS: now.Format(time.RFC3339), File: ch.Name, Detection: "effect",
			Effect: ch.Effect, Entries: ch.Detail,
			BeforeSize: ch.Before.Size, AfterSize: ch.After.Size,
			BeforeHash: short(ch.Before.Hash), AfterHash: short(ch.After.Hash)}
		switch {
		case len(g.pending) == 1:
			f.Attributed = "call"
			blame(&f, g.pending)
		case len(g.pending) > 1:
			f.Attributed = "ambiguous"
			blame(&f, g.pending)
		default:
			// Not made inside a call this gate allowed: no agent is named.
			f.Attributed = "external"
			// A delayed writer started by an allowed call can land after the
			// call is settled; say so (without naming a call) so the gate can
			// post a neutral notice.
			f.AfterCalls = g.allowed
		}
		who := "external"
		if len(f.CallIDs) > 0 {
			who = f.CallIDs[0]
		}
		f.ID = who + ":" + ch.Name + ":" + f.TS
		out = append(out, f)
	}
	for _, ch := range ownerChanges {
		f := Flag{V: 1, TS: now.Format(time.RFC3339), File: ch.Name, Detection: "effect",
			Attributed: "owner_verb", Effect: ch.Effect, Entries: ch.Detail,
			BeforeSize: ch.Before.Size, AfterSize: ch.After.Size,
			BeforeHash: short(ch.Before.Hash), AfterHash: short(ch.After.Hash)}
		f.ID = "owner_verb:" + ch.Name + ":" + f.TS
		out = append(out, f)
	}
	g.base = cur
	g.pending = nil
	return out
}

// emit writes the records and runs the sink with no lock held, so a sink that
// calls back into the gate (a notice, an audit row, close) cannot deadlock.
func (g *Guard) emit(out []Flag) {
	for _, f := range out {
		if g.flagPath != "" {
			if b, err := json.Marshal(f); err == nil {
				_ = store.AppendLine(g.flagPath, b, 0o600)
			}
		}
		if g.sink != nil {
			g.sink(f)
		}
	}
}

// blame fills the call fields from the most recent suspect and lists every
// suspect so an ambiguous attribution is visible as such.
func blame(f *Flag, calls []Call) {
	c := calls[len(calls)-1]
	f.Project, f.Agent, f.Session, f.Tool, f.Preview = c.Project, c.Agent, c.Session, c.Tool, c.Preview
	sh := sha256.Sum256([]byte(c.Preview))
	f.PreviewSHA = hex.EncodeToString(sh[:])
	for i := len(calls) - 1; i >= 0; i-- {
		f.CallIDs = append(f.CallIDs, calls[i].ID)
	}
}

func short(h string) string {
	if len(h) > 16 {
		return h[:16]
	}
	return h
}

// Targets lists the guarded paths under a support directory, plus the project
// manifest (commandem.toml; "" skips it, and only its [policy] table is
// guarded). permissions.json is compared without its last_used_at stamps;
// policy_audit.jsonl and posture_flags.jsonl are append-only; approvals/ and
// policy_cache/ are directories of gate-written entries.
func Targets(supportDir, manifest string) []Target {
	s := func(n string) string { return filepath.Join(supportDir, n) }
	ts := []Target{
		{"settings.toml", s("settings.toml"), File},
		{"preferences.json", s("preferences.json"), File},
		{"policy.toml", s("policy.toml"), File},
		{"permissions.json", s("permissions.json"), GrantsDoc},
		{"owner-present-permissions.json", s("owner-present-permissions.json"), File},
		{"policy_audit.jsonl", s("policy_audit.jsonl"), AppendOnly},
		{"posture_flags.jsonl", s("posture_flags.jsonl"), AppendOnly},
		{ownerEditsName, s(ownerEditsName), AppendOnly},
		{"yolo_grants.json", s("yolo_grants.json"), File},
		{"approvals", s("approvals"), Dir},
		{"policy_cache", s("policy_cache"), Dir},
		{"policy_backups", s("policy_backups"), Dir},
	}
	if manifest != "" {
		ts = append(ts, Target{"commandem.toml[policy]", manifest, PolicyTable})
	}
	return ts
}
