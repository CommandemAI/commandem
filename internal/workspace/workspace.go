// Package workspace scopes the fleet to a named PURPOSE: a workspace is a set of
// projects, and while one is ACTIVE every surface (status, the sidebar, the
// stream, the fleet-broadcast verbs) shows only its members -- so "a new
// instance for a specific purpose, only its projects visible" without a separate
// registry or losing cross-project memory.
//
// The filter is enforced at the ONE central seam every view reads
// (snapshot.Fetch), so no surface can forget it and leak an out-of-workspace
// project. The active workspace resolves from COMMANDEM_WORKSPACE (per-invocation
// override, e.g. a shell alias per purpose) else the persisted `active` marker;
// COMMANDEM_ALL_WORKSPACES=1 (set by the --all-workspaces escape hatch) bypasses
// scoping entirely, so you are never walled in.
//
// Membership is an EXPLICIT project-name set plus an OPTIONAL smartgroup
// expression (evaluated where attention facts exist). The struct also carries
// opt-in per-workspace ISOLATION fields (ScopeMemory now; PolicyOverlay/EnvFile
// reserved) so a workspace can tighten beyond a view filter toward true
// separation without the heavier COMMANDEM_HOME instance split.
package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Workspace is a named, purpose-scoped project set.
type Workspace struct {
	Name       string   `json:"name"`
	Desc       string   `json:"desc,omitempty"`
	Projects   []string `json:"projects,omitempty"`   // explicit member project names
	Smartgroup string   `json:"smartgroup,omitempty"` // optional expression membership
	// ScopeMemory (opt-in) scopes recall/memory reads to this workspace's
	// members -- the first rung of per-workspace isolation beyond a view filter.
	ScopeMemory bool `json:"scope_memory,omitempty"`
	// Reserved for the deeper isolation slice (a workspace-scoped policy posture
	// and env/keys overlay); declared now so the on-disk schema is stable.
	PolicyOverlay string `json:"policy_overlay,omitempty"`
	EnvFile       string `json:"env_file,omitempty"`
}

type file struct {
	SchemaVersion int         `json:"schema_version"`
	Workspaces    []Workspace `json:"workspaces"`
	Active        string      `json:"active,omitempty"`
}

const schemaVersion = 1

func path() string { return support.Path("workspaces.json") }

// load reads the store (missing file = empty, not an error).
func load() (file, error) {
	return loadWithQuarantine(true)
}

func loadWithQuarantine(quarantine bool) (file, error) {
	var f file
	raw, err := os.ReadFile(path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return file{SchemaVersion: schemaVersion}, nil
		}
		return f, err
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		if !quarantine {
			return f, errors.New("workspace: invalid state")
		}
		// Corrupt: quarantine + self-heal empty (state-file doctrine).
		_, _ = store.QuarantineCorrupt(path())
		return file{SchemaVersion: schemaVersion}, nil
	}
	if !quarantine && strings.TrimSpace(string(raw)) == "null" {
		return f, errors.New("workspace: invalid state shape")
	}
	return f, nil
}

func save(f file) error {
	f.SchemaVersion = schemaVersion
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path(), b, 0o644)
}

// List returns all workspaces and the persisted active name.
func List() ([]Workspace, string, error) {
	f, err := load()
	return f.Workspaces, f.Active, err
}

// Get returns the named workspace.
func Get(name string) (*Workspace, bool) {
	f, _ := load()
	for i := range f.Workspaces {
		if strings.EqualFold(f.Workspaces[i].Name, name) {
			w := f.Workspaces[i]
			return &w, true
		}
	}
	return nil, false
}

// ActiveName resolves the active workspace name: COMMANDEM_ALL_WORKSPACES=1
// bypasses (returns ""); else COMMANDEM_WORKSPACE overrides; else the persisted
// marker. Returns "" for none/bypassed.
func ActiveName() string {
	if os.Getenv("COMMANDEM_ALL_WORKSPACES") == "1" {
		return ""
	}
	if env := strings.TrimSpace(os.Getenv("COMMANDEM_WORKSPACE")); env != "" {
		return env
	}
	f, _ := load()
	return f.Active
}

// Active returns the resolved active workspace object (nil if none/bypassed or
// the name doesn't resolve to a defined workspace).
func Active() *Workspace {
	name := ActiveName()
	if name == "" {
		return nil
	}
	w, ok := Get(name)
	if !ok {
		return nil
	}
	return w
}

// SetActive persists the active workspace (empty clears it). A non-empty name
// must exist.
func SetActive(name string) error {
	f, err := load()
	if err != nil {
		return err
	}
	if name != "" {
		found := false
		for _, w := range f.Workspaces {
			if strings.EqualFold(w.Name, name) {
				name = w.Name // canonicalize case
				found = true
				break
			}
		}
		if !found {
			return errors.New("no workspace named " + name)
		}
	}
	f.Active = name
	return save(f)
}

// Create adds a workspace (error if the name is taken).
func Create(w Workspace) error {
	f, err := load()
	if err != nil {
		return err
	}
	for _, x := range f.Workspaces {
		if strings.EqualFold(x.Name, w.Name) {
			return errors.New("workspace " + w.Name + " already exists")
		}
	}
	f.Workspaces = append(f.Workspaces, w)
	return save(f)
}

// Delete removes a workspace and clears active if it pointed there.
func Delete(name string) error {
	f, err := load()
	if err != nil {
		return err
	}
	out := f.Workspaces[:0]
	removed := false
	for _, w := range f.Workspaces {
		if strings.EqualFold(w.Name, name) {
			removed = true
			continue
		}
		out = append(out, w)
	}
	if !removed {
		return errors.New("no workspace named " + name)
	}
	f.Workspaces = out
	if strings.EqualFold(f.Active, name) {
		f.Active = ""
	}
	return save(f)
}

// mutate applies fn to the named workspace and saves.
func mutate(name string, fn func(*Workspace)) error {
	f, err := load()
	if err != nil {
		return err
	}
	for i := range f.Workspaces {
		if strings.EqualFold(f.Workspaces[i].Name, name) {
			fn(&f.Workspaces[i])
			return save(f)
		}
	}
	return errors.New("no workspace named " + name)
}

// AddProject / RemoveProject edit a workspace's explicit member set.
func AddProject(name, proj string) error {
	return mutate(name, func(w *Workspace) {
		for _, p := range w.Projects {
			if p == proj {
				return
			}
		}
		w.Projects = append(w.Projects, proj)
		sort.Strings(w.Projects)
	})
}

func RemoveProject(name, proj string) error {
	return mutate(name, func(w *Workspace) {
		out := w.Projects[:0]
		for _, p := range w.Projects {
			if p != proj {
				out = append(out, p)
			}
		}
		w.Projects = out
	})
}

// FilterProjects returns the projects visible under the ACTIVE workspace. With
// no active workspace (or the bypass env) it returns all projects unchanged.
// exprMatch evaluates the workspace's optional smartgroup expression against a
// project; pass nil to skip expression membership (explicit names only).
func FilterProjects(projects []project.Project, exprMatch func(expr string, p project.Project) bool) []project.Project {
	w := Active()
	if w == nil {
		return projects
	}
	members := make(map[string]bool, len(w.Projects))
	for _, n := range w.Projects {
		members[n] = true
	}
	out := make([]project.Project, 0, len(projects))
	for _, p := range projects {
		if members[p.Name] || (w.Smartgroup != "" && exprMatch != nil && exprMatch(w.Smartgroup, p)) {
			out = append(out, p)
		}
	}
	return out
}

// MemberNames returns the explicit member names of the active workspace (nil if
// none active) -- the cheap, facts-free scope for name-based fleet verbs.
func MemberNames() map[string]bool {
	w := Active()
	if w == nil {
		return nil
	}
	m := make(map[string]bool, len(w.Projects))
	for _, n := range w.Projects {
		m[n] = true
	}
	return m
}

// MemberNamesReadOnly resolves explicit workspace membership without repair.
// Nil members mean no active scope (or an explicit bypass); an empty non-nil
// map means an active workspace with no explicit members. Errors must never be
// interpreted as unscoped success. Smartgroup expressions require facts and
// are not evaluated here, just as in MemberNames.
func MemberNamesReadOnly() (map[string]bool, error) {
	if os.Getenv("COMMANDEM_ALL_WORKSPACES") == "1" {
		return nil, nil
	}
	f, err := loadWithQuarantine(false)
	if err != nil {
		return nil, errors.New("workspace: state cannot be read or decoded")
	}
	name := strings.TrimSpace(os.Getenv("COMMANDEM_WORKSPACE"))
	if name == "" {
		name = f.Active
	}
	if name == "" {
		return nil, nil
	}
	var selected *Workspace
	for i := range f.Workspaces {
		if strings.EqualFold(f.Workspaces[i].Name, name) {
			if selected != nil {
				return nil, errors.New("workspace: active scope is ambiguous")
			}
			selected = &f.Workspaces[i]
		}
	}
	if selected == nil {
		return nil, errors.New("workspace: active scope is unresolved")
	}
	members := make(map[string]bool, len(selected.Projects))
	for _, member := range selected.Projects {
		members[member] = true
	}
	return members, nil
}
