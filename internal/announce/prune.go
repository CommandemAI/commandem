package announce

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// ErrNameLimit is the refusal when the registry holds MaxNames bindings. The
// verb maps it to ExitNameLimit so the app can show "Name limit reached"
// without matching text.
var ErrNameLimit = errors.New("announce: lane name limit reached (run `commandem announce name prune` to free names of closed tabs)")

// ExitNameLimit is the exit status of `announce name ensure` when it is
// refused only because the registry is full.
const ExitNameLimit = 3

// Prune reasons, stable in --json.
//
// Only unregistered projects are reclaimable. A registered project's closed
// tab is NOT: the app's presence file lists only not-yet-started tabs and the
// lane ledger only live processes, so a visible tab whose chat has started
// and whose process ended is in neither source. "Closed" cannot be proven.
const ReasonUnregisteredProject = "unregistered_project"

// ReclaimInput is what a caller observed about the world. OpenKnown false
// means the open-tab sources could not vouch for anything (no fresh
// publisher), so no closed-tab claim is made.
type ReclaimInput struct {
	Registered map[string]bool // registered project names
	OpenTabs   map[string]bool // OpenTabKey(project, preferenceKey)
	OpenKnown  bool
}

// NameReclaimProbe, when set by the CLI, lets EnsureName free reclaimable
// groups at the cap. A var so internal/announce stays free of registry and
// ledger imports.
var NameReclaimProbe func() (ReclaimInput, bool)

func OpenTabKey(project, preferenceKey string) string {
	return project + "\x00" + CanonicalLaneKey(preferenceKey)
}

// PruneGroup is every binding of one tab (current name plus renamed aliases).
type PruneGroup struct {
	Project       string    `json:"project"`
	PreferenceKey string    `json:"preference_key"`
	Names         []string  `json:"names"`
	Reason        string    `json:"reason"`
	CreatedAt     time.Time `json:"created_at"`
}

// autoProvable is true for a name the allocator made: stamped "auto", or an
// older unstamped name that is exactly <project>-<provider>[-N].
func autoProvable(b NameBinding) bool {
	if b.Origin == "auto" {
		return true
	}
	if b.Origin != "" {
		return false
	}
	name := b.Name
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		if _, err := strconv.Atoi(name[i+1:]); err == nil {
			name = name[:i]
		}
	}
	for _, w := range ProviderWords {
		if name == autoBase(b.Project, w) {
			return true
		}
	}
	return false
}

func autoBase(project, agent string) string {
	agentSlug := nameSlug(laneProviderWord(agent))
	if len(agentSlug) > 12 {
		agentSlug = strings.TrimRight(agentSlug[:12], "-")
	}
	projectSlug := nameSlug(project)
	if limit := 40 - len(agentSlug) - 1; len(projectSlug) > limit {
		projectSlug = strings.TrimRight(projectSlug[:limit], "-")
	}
	return projectSlug + "-" + agentSlug
}

// PlanPrune lists reclaimable groups, oldest first. A group is reclaimable
// only when every binding in it is provably automatic (a hand-set name or
// alias protects the whole tab) and its tab is not open and either its
// project is no longer registered.
func PlanPrune(bs []NameBinding, in ReclaimInput) []PruneGroup {
	if !in.OpenKnown {
		return nil
	}
	groups := map[string]*PruneGroup{}
	protected := map[string]bool{}
	for _, b := range bs {
		k := OpenTabKey(b.Project, b.PreferenceKey)
		g := groups[k]
		if g == nil {
			g = &PruneGroup{Project: b.Project, PreferenceKey: b.PreferenceKey}
			groups[k] = g
		}
		g.Names = append(g.Names, b.Name)
		if b.CreatedAt.After(g.CreatedAt) {
			g.CreatedAt = b.CreatedAt
		}
		if !autoProvable(b) {
			protected[k] = true
		}
	}
	var out []PruneGroup
	for k, g := range groups {
		if protected[k] || in.OpenTabs[k] {
			continue
		}
		if in.Registered[g.Project] {
			continue
		}
		g.Reason = ReasonUnregisteredProject
		sort.Strings(g.Names)
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].PreferenceKey < out[j].PreferenceKey
	})
	return out
}

// ReclaimForAllocation drops planned groups, in order, until at most
// keepAtMost bindings remain (or nothing more is reclaimable).
func ReclaimForAllocation(bs []NameBinding, in ReclaimInput, keepAtMost int) []NameBinding {
	drop := map[string]bool{}
	left := len(bs)
	for _, g := range PlanPrune(bs, in) {
		if left <= keepAtMost {
			break
		}
		drop[OpenTabKey(g.Project, g.PreferenceKey)] = true
		left -= len(g.Names)
	}
	if len(drop) == 0 {
		return bs
	}
	kept := make([]NameBinding, 0, left)
	for _, b := range bs {
		if !drop[OpenTabKey(b.Project, b.PreferenceKey)] {
			kept = append(kept, b)
		}
	}
	return kept
}

// PruneNames plans (and, when apply, writes) a prune under the names lock.
func PruneNames(in ReclaimInput, apply bool) ([]PruneGroup, int, error) {
	var plan []PruneGroup
	total := 0
	path := support.Path("announce_names.json")
	if path == "" {
		return nil, 0, errors.New("announce: support directory unavailable")
	}
	release, err := namedLock(path + ".lck")
	if err != nil {
		return nil, 0, err
	}
	defer release()
	bindings, err := readNames(path)
	if err != nil {
		return nil, 0, err
	}
	plan = PlanPrune(bindings, in)
	drop := map[string]bool{}
	for _, g := range plan {
		drop[OpenTabKey(g.Project, g.PreferenceKey)] = true
		total += len(g.Names)
	}
	if !apply || total == 0 {
		return plan, total, nil
	}
	kept := make([]NameBinding, 0, len(bindings)-total)
	for _, b := range bindings {
		if !drop[OpenTabKey(b.Project, b.PreferenceKey)] {
			kept = append(kept, b)
		}
	}
	data, err := json.MarshalIndent(nameRegistry{nameRegistrySchemaVersion, kept}, "", "  ")
	if err != nil {
		return nil, 0, err
	}
	return plan, total, namedWriteAtomic(path, data)
}
