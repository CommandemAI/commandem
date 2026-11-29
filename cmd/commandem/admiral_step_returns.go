package main

// An owner step with no options and no note gives the owner nothing to choose
// or confirm (Project3 t-22966361 and its twin reached the Admiral that way,
// 2026-11-28; Mission m-92ecc379). The queue holds such a step back
// (internal/admiral Incomplete); this file sends it back to the lane that raised
// it, a bounded number of times, and remembers that it did in a sidecar so the
// queue can say so. The sidecar is additive and never read as owner state.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	admiralReturnsSchema = 1
	// admiralReturnEvery spaces the returns of one step apart.
	admiralReturnEvery = 30 * time.Minute
)

type admiralReturnEntry struct {
	Count     int    `json:"count"`
	LastAt    string `json:"last_at,omitempty"`
	SentTo    string `json:"sent_to,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

type admiralReturnsFile struct {
	SchemaVersion int                           `json:"schema_version"`
	Returns       map[string]admiralReturnEntry `json:"returns"`
}

func admiralReturnsPath() string { return support.Path("admiral_step_returns.json") }

func readAdmiralReturns() admiralReturnsFile {
	f := admiralReturnsFile{Returns: map[string]admiralReturnEntry{}}
	b, err := os.ReadFile(admiralReturnsPath())
	if err != nil {
		return f
	}
	if json.Unmarshal(b, &f) != nil || f.Returns == nil {
		return admiralReturnsFile{Returns: map[string]admiralReturnEntry{}}
	}
	return f
}

// annotateIncomplete adds the return count to each held-back step's reason.
func annotateIncomplete(q *admiral.StepQueue) {
	var f *admiralReturnsFile
	for i := range q.Steps {
		if q.Steps[i].Incomplete == "" {
			continue
		}
		if f == nil {
			rf := readAdmiralReturns()
			f = &rf
		}
		if e := f.Returns[q.Steps[i].ID]; e.Count > 0 {
			q.Steps[i].Incomplete += fmt.Sprintf(" (returned %d of %d times", e.Count, admiral.MaxReturns)
			if e.LastError != "" {
				q.Steps[i].Incomplete += "; last send failed: " + e.LastError
			}
			q.Steps[i].Incomplete += ")"
		}
	}
}

type admiralReturnDeps struct {
	Now   func() time.Time
	Lanes func() chatlanes.Snapshot
	Match func(int, string) bool
	Stage func(announce.Record) error
}

// returnEmptySteps sends each held-back step to its raising lane, at most
// MaxReturns times and admiralReturnEvery apart. It returns how many it sent.
func returnEmptySteps(q admiral.StepQueue, d admiralReturnDeps) int {
	now := d.Now().UTC()
	f := readAdmiralReturns()
	sent, changed := 0, false
	for _, r := range q.Steps {
		if r.Incomplete == "" || r.Origin == "" {
			continue
		}
		e := f.Returns[r.ID]
		if e.Count >= admiral.MaxReturns {
			continue
		}
		if at, err := time.Parse(time.RFC3339, e.LastAt); err == nil && now.Sub(at) < admiralReturnEvery {
			continue
		}
		_, sid := ownerask.LookupSession(r.Origin)
		addr, project, err := ownerask.ResolveLane(r.Origin, sid, d.Lanes(), d.Match)
		e.Count++
		e.LastAt = now.Format(time.RFC3339)
		if err == nil {
			if project == "" {
				project = r.Project
			}
			err = d.Stage(announce.Record{ID: newAnnounceID(), Project: project, Message: admiral.ReturnMessage(r), CreatedAt: now, To: addr})
		}
		if err != nil {
			e.LastError = err.Error()
		} else {
			e.LastError, e.SentTo = "", addr
			sent++
		}
		f.Returns[r.ID] = e
		changed = true
	}
	if changed {
		f.SchemaVersion = admiralReturnsSchema
		if b, err := json.MarshalIndent(f, "", "  "); err == nil {
			_ = store.WriteAtomic(admiralReturnsPath(), b, 0o600)
		}
	}
	return sent
}

func liveReturnDeps() admiralReturnDeps {
	return admiralReturnDeps{
		Now: time.Now,
		Lanes: func() chatlanes.Snapshot {
			snap, _ := chatlanes.Read(support.InspectionPath("chat_processes.json"))
			return snap
		},
		Match: admiralProcessMatches,
		Stage: announce.Write,
	}
}

// projectLastActivity returns each project's newest commit or chat time, read
// only for a project the queue asks about and cached for the call. Unknown (not
// a git repo, no transcripts) is the zero time, which never marks a step stale.
func projectLastActivity() func(string) time.Time {
	cache := map[string]time.Time{}
	return func(name string) time.Time {
		if t, ok := cache[name]; ok {
			return t
		}
		var newest time.Time
		if configs, err := registry.Load(); err == nil {
			for _, c := range configs {
				if c.Name != name || c.WorkingDir == "" {
					continue
				}
				if out, err := exec.Command("git", "-C", c.WorkingDir, "log", "-1", "--format=%ct").Output(); err == nil {
					if sec, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil && sec > 0 {
						newest = time.Unix(sec, 0)
					}
				}
				if t, ok := claude.LatestTranscriptMTime(support.ExpandHome(c.WorkingDir), claudeStorageHomes()); ok && t.After(newest) {
					newest = t
				}
			}
		}
		cache[name] = newest
		return newest
	}
}

// claudeStorageHomes lists every Claude account home on disk (the default and
// each named account), so activity in any account counts.
func claudeStorageHomes() []string {
	var homes []string
	if profiles, err := agentaccount.StorageProfiles("claude"); err == nil {
		for _, p := range profiles {
			if p.Home != "" {
				homes = append(homes, p.Home)
			}
		}
	}
	return homes
}

// admiralEmptySteps feeds T13: empty owner steps already sent back to their
// lane the bounded number of times. Read-only.
func admiralEmptySteps() ([]rules.AdmEmptyStep, error) {
	now := time.Now()
	open, _, _, code := collectOwnerStepsAll("", false, now)
	if code != 0 {
		return nil, fmt.Errorf("owner steps could not be read")
	}
	q := admiral.BuildStepQueue(open, now, admiral.Label)
	f := readAdmiralReturns()
	var out []rules.AdmEmptyStep
	for _, r := range q.Steps {
		if r.Incomplete == "" {
			continue
		}
		e := f.Returns[r.ID]
		if e.Count < rules.AdmiralEmptyStepReturns {
			continue
		}
		at, _ := time.Parse(time.RFC3339, e.LastAt)
		out = append(out, rules.AdmEmptyStep{Project: r.Project, StepID: r.ID, Title: r.Title, Returns: e.Count, LastReturnAt: at})
	}
	return out, nil
}
