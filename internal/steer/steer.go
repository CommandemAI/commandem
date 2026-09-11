// Package steer stages operator notes for RUNNING autopilot runs -- the
// phase-381 mid-run steering rung, and the delivery seam the phase-388 A2A
// bus rides later (a Tier-1 peer message is a steer record whose text the bus
// wraps in the battery-validated envelope; an operator note is trusted and
// delivered bare with the [operator] marker).
//
// It deliberately mirrors internal/announce (file-per-record under the
// support dir) rather than extending it: announce's records are drained by
// the menubar APP into live chats, steer's by the AUTOPILOT process between
// turns. One shared dir would mean each consumer filters the other's kind --
// and an OLDER app build, which cannot know the new kind, would deliver run
// notes into chats. Separate dirs make the cross-version contract additive.
//
// Delivery semantics (v1, project-keyed): notes address a PROJECT, not a run
// id, because only orchestrate/conduct workers register AgentRuns today (a
// standalone autopilot has no id -- gap recorded on phase 381). The
// per-project agent lock means at most one autopilot normally drains a
// project; under single-project orchestrate fan-out, the first worker to
// drain wins (documented caveat). Notes expire at drain time after TTL so a
// note staged with no run live cannot surprise-deliver days later.
package steer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// TTL is how long a staged note stays deliverable. Past it, Drain removes the
// note instead of delivering: steering is a message to the run you are
// watching NOW, not durable mail (that is the board's job).
const TTL = 2 * time.Hour

// Record is one staged operator note for one project's running autopilot.
type Record struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	// Message is the RAW note, without the "[operator]" marker: the marker is
	// applied at delivery so every consumer marks provenance identically and
	// the CLI stays a dumb stager (the announce contract, kept).
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
	AuthorPID int       `json:"author_pid,omitempty"`
	// RunID scopes the note to ONE run (phase 381.5, `steer --run <id>`):
	// under a same-project fan-out, a project-keyed note is first-consumer-
	// wins, while a run-scoped note is delivered only to the run whose id
	// matches. Empty = project-wide (the v1 contract, unchanged). Additive.
	RunID string `json:"run_id,omitempty"`
}

// Dir is the store directory: <support>/steer/.
func Dir() string { return support.Path("steer") }

func recordPath(id string) string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, sanitize(id)+".json")
}

// Write stages one note. CreatedAt/AuthorPID default when unset.
func Write(r Record) error {
	p := recordPath(r.ID)
	if p == "" {
		return errors.New("steer: could not resolve support dir")
	}
	if strings.TrimSpace(r.Project) == "" {
		return errors.New("steer: record needs a project")
	}
	if strings.TrimSpace(r.Message) == "" {
		return errors.New("steer: record needs a message")
	}
	if r.AuthorPID == 0 {
		r.AuthorPID = os.Getpid()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o600)
}

// List returns every staged note, oldest first. Corrupt files are quarantined
// aside (never returned empty-then-overwritten), the announce discipline.
func List() ([]Record, error) {
	d := Dir()
	if d == "" {
		return nil, errors.New("steer: could not resolve support dir")
	}
	des, err := os.ReadDir(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Record
	for _, de := range des {
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			continue
		}
		p := filepath.Join(d, de.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(b, &r) != nil || r.ID == "" {
			_, _ = store.QuarantineCorrupt(p)
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// Drain returns the project's deliverable notes oldest-first and REMOVES them
// (first consumer wins; see the package doc's fan-out caveat). Notes past TTL
// are removed without delivery. now is injected for tests.
// Drain returns (and removes) the deliverable notes for a run: the project's
// project-wide notes PLUS notes scoped to exactly this runID (phase 381.5).
// A note scoped to a DIFFERENT run is left in the store for that run's own
// drain -- run scoping is what makes steering precise under a same-project
// fan-out, where project-wide notes stay first-consumer-wins by design.
func Drain(project, runID string, now time.Time) []Record {
	all, err := List()
	if err != nil {
		return nil
	}
	var out []Record
	for _, r := range all {
		if r.Project != project {
			continue
		}
		if r.RunID != "" && r.RunID != runID {
			continue // scoped to another run; leave it for that run's drain
		}
		remove(r.ID)
		if now.Sub(r.CreatedAt) > TTL {
			continue // expired: dropped, not delivered
		}
		out = append(out, r)
	}
	return out
}

func remove(id string) {
	if p := recordPath(id); p != "" {
		_ = os.Remove(p)
	}
}

func sanitize(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "note"
	}
	return b.String()
}
