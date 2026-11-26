package agentprofile

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// Ring is the status ring an avatar draws.
const (
	RingBusy    = "busy"
	RingWaiting = "waiting"
	RingFailed  = "failed"
	RingIdle    = "idle"
)

// Tags are the facts that keep a name unambiguous. Empty fields are omitted.
type Tags struct {
	Agent     string `json:"agent,omitempty"`
	Role      string `json:"role,omitempty"`
	Model     string `json:"model,omitempty"`
	Squadron  string `json:"squadron,omitempty"`
	Loadout   string `json:"loadout,omitempty"`
	Account   string `json:"account,omitempty"`
	Workbench string `json:"workbench,omitempty"`
}

// Line is the compact tag line: agent, role, model, squadron, Loadout.
func (t Tags) Line() string {
	return strings.Join(nonEmpty(t.Agent, t.Role, t.Model, t.Squadron, t.Loadout), " · ")
}

// Full is the whole set, labeled, for hover and the profile page.
func (t Tags) Full() string {
	var parts []string
	for _, kv := range [][2]string{{"Agent", t.Agent}, {"Role", t.Role}, {"Model", t.Model},
		{"Squadron", t.Squadron}, {"Loadout", t.Loadout}, {"Account", t.Account}, {"Workbench", t.Workbench}} {
		if kv[1] != "" {
			parts = append(parts, kv[0]+": "+kv[1])
		}
	}
	return strings.Join(parts, "\n")
}

func nonEmpty(in ...string) []string {
	var out []string
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Record is what the agent has done, counted from squadron boards. Counts are
// reports, not proof: ChecksReported are checks the agent named on a finished
// task, and nothing here says a check was verified. Evidence points at the
// squadrons and Missions to open for the real record.
type Record struct {
	Squadrons      int      `json:"squadrons"`
	TasksDone      int      `json:"tasks_done"`
	TasksFailed    int      `json:"tasks_failed"`
	ChecksReported int      `json:"checks_reported"`
	Missions       []string `json:"missions,omitempty"`
	Evidence       []string `json:"evidence,omitempty"`
}

// View is one agent as the apps render it.
type View struct {
	Profile
	Tags       Tags   `json:"tags"`
	TagLine    string `json:"tag_line"`
	Ring       string `json:"ring"`
	SquadronID string `json:"squadron_id,omitempty"`
	Project    string `json:"project,omitempty"`
	Record     Record `json:"record"`
	// Kind says what the id names: squadron_member or chat_lane. Additive.
	Kind string `json:"kind,omitempty"`
	// PreferenceKey is a chat lane's durable tab key (empty for other kinds).
	// The apps match a tab by (project, preference_key) so no shell ever
	// recomputes the id.
	PreferenceKey string `json:"preference_key,omitempty"`
	// Address is a chat lane's current lane address, for matching a Bridge lane.
	Address string `json:"address,omitempty"`
}

// ringFor maps a member's reported state to the ring.
func ringFor(m squadron.Member) string {
	if m.LeftAt != nil {
		if strings.HasPrefix(strings.ToLower(m.LeaveReason), "fail") {
			return RingFailed
		}
		return RingIdle
	}
	switch m.Status {
	case squadron.StatusRunning, squadron.StatusWaitingBuildSlot:
		return RingBusy
	case squadron.StatusWaitingOwner, squadron.StatusBlocked:
		return RingWaiting
	}
	return RingIdle
}

var knownAgents = []string{"claude", "codex", "gemini", "antigravity", "grok", "copilot", "goose", "aider", "muse"}

func agentFromID(id string) string {
	for _, a := range knownAgents {
		if id == a || strings.HasPrefix(id, a+"-") || strings.HasPrefix(id, a+":") {
			return a
		}
	}
	return ""
}

// Collect builds the view for every profile plus every member of every
// squadron (read-only: nothing here writes a squadron). sq is newest first; the
// newest squadron holding an id supplies its tags.
func Collect(sq []*squadron.Squadron, profiles map[string]Profile) []View {
	return CollectWith(sq, nil, profiles)
}

// CollectWith is Collect plus chat lanes. A chat lane never overrides a
// squadron member that shares its id (ids are disjoint by construction).
func CollectWith(sq []*squadron.Squadron, chats []ChatLane, profiles map[string]Profile) []View {
	byID := map[string]*View{}
	get := func(id string) *View {
		v, ok := byID[id]
		if !ok {
			v = &View{Profile: profiles[id], Ring: RingIdle}
			v.Profile.ID = id
			v.Tags.Agent = agentFromID(id)
			byID[id] = v
		}
		return v
	}
	for id := range profiles {
		get(id)
	}
	seen := map[string]bool{}
	for _, s := range sq {
		for _, m := range s.Members {
			if !IsAgentID(m.ID) {
				continue
			}
			v := get(m.ID)
			if !seen[m.ID] {
				seen[m.ID] = true
				t := Tags{Agent: m.Agent, Role: m.Role, Model: m.Model, Loadout: m.Loadout, Account: m.Account}
				if t.Agent == "" {
					t.Agent = agentFromID(m.ID)
				}
				if m.Leader && t.Role == "" {
					t.Role = "super"
				}
				t.Squadron = s.Handle
				if t.Squadron == "" {
					t.Squadron = s.ID
				}
				if m.WorkbenchDir != "" {
					t.Workbench = filepath.Base(m.WorkbenchDir)
				}
				v.Tags, v.Ring, v.SquadronID, v.Project = t, ringFor(m), s.ID, s.Project
				v.Kind = "squadron_member"
			}
			v.Record.Squadrons++
			v.Record.Evidence = appendUnique(v.Record.Evidence, s.ID)
			if s.MissionRef != "" {
				v.Record.Missions = appendUnique(v.Record.Missions, s.MissionRef)
			}
			for _, t := range s.PlannedTasks {
				if t.ClaimedBy != m.ID {
					continue
				}
				switch t.State {
				case squadron.TaskDone:
					v.Record.TasksDone++
					if t.Check != "" {
						v.Record.ChecksReported++
					}
				case squadron.TaskFailed:
					v.Record.TasksFailed++
				}
			}
		}
	}
	for _, l := range chats {
		id := l.ID()
		if !IsAgentID(id) {
			continue
		}
		v := get(id)
		if v.Kind == "" {
			v.Kind = "chat_lane"
			v.PreferenceKey = l.PreferenceKey
			v.Project = l.Project
			v.Tags = Tags{Agent: l.Agent, Account: l.Account}
			if v.Tags.Agent == "" {
				v.Tags.Agent = "chat"
			}
		}
		v.Ring = l.ring()
		if l.Address != "" {
			v.Address = l.Address
		}
	}
	out := make([]View, 0, len(byID))
	for _, v := range byID {
		v.TagLine = v.Tags.Line()
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, aj := out[i].Ring != RingIdle, out[j].Ring != RingIdle
		if ai != aj {
			return ai
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func appendUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// Matches reports whether the view matches query: every whitespace-separated
// word must appear (case-insensitive) in the id, name or any tag. A word of the
// form key:value (agent:claude, role:builder) must match that tag only.
func (v View) Matches(query string) bool {
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if k, val, ok := strings.Cut(w, ":"); ok && val != "" {
			if f, known := tagField(v, k); known {
				if !strings.Contains(strings.ToLower(f), val) {
					return false
				}
				continue
			}
		}
		hay := strings.ToLower(v.ID + " " + v.Name + " " + v.Tags.Full())
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func tagField(v View, k string) (string, bool) {
	switch k {
	case "agent":
		return v.Tags.Agent, true
	case "role":
		return v.Tags.Role, true
	case "model":
		return v.Tags.Model, true
	case "squadron", "squad":
		return v.Tags.Squadron, true
	case "loadout":
		return v.Tags.Loadout, true
	case "account":
		return v.Tags.Account, true
	case "workbench":
		return v.Tags.Workbench, true
	case "status", "ring":
		return v.Ring, true
	}
	return "", false
}

// MemberIDs lists every agent id that sits in a squadron.
func MemberIDs(sq []*squadron.Squadron) []string {
	return MemberIDsWith(sq, nil)
}

// MemberIDsWith lists squadron member ids and chat lane ids.
func MemberIDsWith(sq []*squadron.Squadron, chats []ChatLane) []string {
	var ids []string
	seen := map[string]bool{}
	for _, l := range chats {
		if id := l.ID(); IsAgentID(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, s := range sq {
		for _, m := range s.Members {
			if IsAgentID(m.ID) && !seen[m.ID] {
				seen[m.ID] = true
				ids = append(ids, m.ID)
			}
		}
	}
	return ids
}

// Resolve finds one view by pattern the way projects resolve: exact id or
// name, then a unique prefix, then a unique substring. An ambiguous pattern is
// refused with the candidates.
func Resolve(views []View, pat string) (View, error) {
	p := strings.ToLower(strings.TrimSpace(pat))
	if p == "" {
		return View{}, ErrNotFound
	}
	tiers := []func(View) bool{
		func(v View) bool { return strings.ToLower(v.ID) == p || strings.ToLower(v.Name) == p },
		func(v View) bool {
			return strings.HasPrefix(strings.ToLower(v.ID), p) || strings.HasPrefix(strings.ToLower(v.Name), p)
		},
		func(v View) bool {
			return strings.Contains(strings.ToLower(v.ID), p) || strings.Contains(strings.ToLower(v.Name), p)
		},
	}
	for _, match := range tiers {
		var hit []View
		for _, v := range views {
			if match(v) {
				hit = append(hit, v)
			}
		}
		switch len(hit) {
		case 0:
			continue
		case 1:
			return hit[0], nil
		}
		var names []string
		for _, v := range hit {
			names = append(names, v.Name+" ("+v.ID+")")
		}
		return View{}, fmt.Errorf("%q matches more than one agent: %s", pat, strings.Join(names, ", "))
	}
	return View{}, fmt.Errorf("%w: %q", ErrNotFound, pat)
}
