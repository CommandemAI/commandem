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
// Membership is an EXPLICIT project-name set, an OPTIONAL smartgroup
// expression (evaluated where attention facts exist), or an OPTIONAL named
// registry THEATER (registry.Campaign.Theater; see Theater below) -- all
// three OR together when more than one is set. The struct also carries
// opt-in per-workspace ISOLATION fields (ScopeMemory now; PolicyOverlay/EnvFile
// reserved) so a workspace can tighten beyond a view filter toward true
// separation without the heavier COMMANDEM_HOME instance split.
package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Workspace is a named, purpose-scoped project set.
type Workspace struct {
	Name       string   `json:"name"`
	Desc       string   `json:"desc,omitempty"`
	Projects   []string `json:"projects,omitempty"`   // explicit member project names
	Smartgroup string   `json:"smartgroup,omitempty"` // optional expression membership
	// Theater names a registry theater (registry.Campaign.Theater) whose live
	// member projects (registry.ProjectsInTheater) ARE this workspace's
	// theater-sourced membership -- resolved FRESH on every read via the
	// registry, never snapshotted at Create time, so a project added to (or
	// dropped from) a Campaign in this theater is reflected immediately with
	// no re-save (synergy #1 of the 2026-10-29 theater-synergies survey:
	// "theater as a workspace"). Mutually exclusive with Smartgroup
	// (validated at Create) -- the design's two DYNAMIC membership sources
	// would otherwise silently shadow each other; an explicit Projects list
	// may still combine with a theater (union, same OR precedent Smartgroup+
	// Projects already established). A Theater value must name a theater at
	// least one project's commandem.toml currently declares (checked against
	// registry.KnownTheaters at Create time); it is never validated again
	// after that (a theater that later loses every member is disclosed as
	// empty by the caller, not refused retroactively -- see
	// cmd/commandem/workspace.go).
	Theater string `json:"theater,omitempty"`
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

// validate checks the membership-source invariants that must hold BEFORE a
// Workspace is persisted: Theater and Smartgroup are mutually exclusive
// (both are dynamic membership sources with no obvious precedence between
// them, so allowing both would mean one silently wins), and a non-empty
// Theater must name a theater at least one registered project's
// commandem.toml currently declares via [[campaign]] -- a typo'd theater
// name is refused immediately (naming the real theaters), the same
// discipline `op plan --theater` already applies.
func validate(w Workspace) error {
	theater := strings.TrimSpace(w.Theater)
	if theater != "" && w.Smartgroup != "" {
		return errors.New("workspace: theater and smartgroup are mutually exclusive membership sources (pick one)")
	}
	if theater == "" {
		return nil
	}
	known, err := registry.KnownTheaters()
	if err != nil {
		return fmt.Errorf("workspace: resolve known theaters: %w", err)
	}
	for _, k := range known {
		if strings.EqualFold(k, theater) {
			return nil
		}
	}
	if len(known) == 0 {
		return fmt.Errorf("workspace: unknown theater %q (no project's commandem.toml declares a theater yet)", theater)
	}
	return fmt.Errorf("workspace: unknown theater %q (known theaters: %s)", theater, strings.Join(known, ", "))
}

// Create adds a workspace (error if the name is taken, or validate rejects
// an invalid Theater/Smartgroup combination).
func Create(w Workspace) error {
	if err := validate(w); err != nil {
		return err
	}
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

// Rename changes a workspace's name in place (membership and isolation fields
// are untouched) and reports whether it was the active workspace, in which
// case the persisted active pointer follows the new name. A new name that
// another workspace already uses (case-insensitive) is refused; a case-only
// change of the workspace's own name is allowed.
func Rename(oldName, newName string) (wasActive bool, err error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return false, errors.New("workspace: new name is empty")
	}
	f, err := load()
	if err != nil {
		return false, err
	}
	idx := -1
	for i, w := range f.Workspaces {
		if strings.EqualFold(w.Name, oldName) {
			idx = i
		} else if strings.EqualFold(w.Name, newName) {
			return false, errors.New("workspace " + w.Name + " already exists")
		}
	}
	if idx < 0 {
		return false, errors.New("no workspace named " + oldName)
	}
	wasActive = strings.EqualFold(f.Active, f.Workspaces[idx].Name)
	f.Workspaces[idx].Name = newName
	if wasActive {
		f.Active = newName
	}
	return wasActive, save(f)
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

// RenameProject carries a project rename into every workspace's explicit
// member list, in one atomic write of workspaces.json. Membership is keyed by
// project NAME, so without this a renamed member silently drops out of the
// active workspace and the project vanishes from every surface (owner report
// 2026-11-19). Matching is case-insensitive (the registry's own rule); a
// workspace that already lists the new name does not get it twice. Returns the
// names of the workspaces it changed. A missing store is a no-op.
func RenameProject(oldName, newName string) ([]string, error) {
	if oldName == "" || newName == "" || oldName == newName {
		return nil, nil
	}
	f, err := load()
	if err != nil {
		return nil, err
	}
	var changed []string
	for i := range f.Workspaces {
		w := &f.Workspaces[i]
		hit := false
		seen := map[string]bool{}
		out := make([]string, 0, len(w.Projects))
		for _, p := range w.Projects {
			if strings.EqualFold(p, oldName) {
				p, hit = newName, true
			}
			if seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
		if hit {
			sort.Strings(out)
			w.Projects = out
			changed = append(changed, w.Name)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return changed, save(f)
}

// StaleMember is an explicit workspace member whose name no registered project
// carries, with the registered project(s) that sit at the member's remembered
// path when one is known. Report-only: doctor shows it, never rewrites.
type StaleMember struct {
	Workspace string `json:"workspace"`
	Member    string `json:"member"`
	Candidate string `json:"candidate,omitempty"` // registered project likely renamed from Member
}

// StaleMembers lists explicit members that match no registered project name.
// A candidate is a registered project that is NOT itself a member and whose
// working directory base name or recorded former name equals the member name
// (the rename left the folder as it was; see cmd doctor for the report).
func StaleMembers(projects []project.Project) []StaleMember {
	f, err := loadWithQuarantine(false)
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, p := range projects {
		names[strings.ToLower(p.Name)] = true
	}
	var out []StaleMember
	for _, w := range f.Workspaces {
		member := map[string]bool{}
		for _, m := range w.Projects {
			member[strings.ToLower(m)] = true
		}
		for _, m := range w.Projects {
			if names[strings.ToLower(m)] {
				continue
			}
			s := StaleMember{Workspace: w.Name, Member: m}
			for _, p := range projects {
				if member[strings.ToLower(p.Name)] {
					continue
				}
				if strings.EqualFold(filepath.Base(p.WorkingDir), m) {
					s.Candidate = p.Name
					break
				}
			}
			out = append(out, s)
		}
	}
	return out
}

// theaterMemberSet resolves theater (empty = no theater, returns nil) to its
// live member-project set via registry.ProjectsInTheater, recomputed on every
// call -- never cached/snapshotted, so membership tracks the registry in real
// time (a project's Campaign gaining or losing this theater takes effect on
// the very next read, with no workspace re-save). A registry read error
// degrades to "no theater members" rather than failing the whole filter --
// consistent with the existing swallow-on-error precedent FilterProjects
// already applies to the smartgroup branch.
func theaterMemberSet(theater string) map[string]bool {
	theater = strings.TrimSpace(theater)
	if theater == "" {
		return nil
	}
	names, err := registry.ProjectsInTheater(theater)
	if err != nil {
		return nil
	}
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// TheaterMembers returns theater's current live member project names (sorted,
// via registry.ProjectsInTheater) -- the disclosure primitive callers use to
// show a theater-scoped workspace's resolved membership (e.g. `workspace
// ls --json`, `workspace new`/`use`'s confirmation), so an empty result is
// visible rather than indistinguishable from "nothing happened." Returns nil,
// nil for an empty theater name.
func TheaterMembers(theater string) ([]string, error) {
	theater = strings.TrimSpace(theater)
	if theater == "" {
		return nil, nil
	}
	return registry.ProjectsInTheater(theater)
}

// FilterProjects returns the projects visible under the ACTIVE workspace. With
// no active workspace (or the bypass env) it returns all projects unchanged.
// exprMatch evaluates the workspace's optional smartgroup expression against a
// project; pass nil to skip expression membership (explicit names only). A
// Theater-sourced workspace resolves its live member set once per call (see
// theaterMemberSet) and ORs it in alongside the explicit Projects set, same as
// the Smartgroup branch.
func FilterProjects(projects []project.Project, exprMatch func(expr string, p project.Project) bool) []project.Project {
	w := Active()
	if w == nil {
		return projects
	}
	members := make(map[string]bool, len(w.Projects))
	for _, n := range w.Projects {
		members[n] = true
	}
	theaterMembers := theaterMemberSet(w.Theater)
	out := make([]project.Project, 0, len(projects))
	for _, p := range projects {
		if members[p.Name] || theaterMembers[p.Name] || (w.Smartgroup != "" && exprMatch != nil && exprMatch(w.Smartgroup, p)) {
			out = append(out, p)
		}
	}
	return out
}

// MemberNames returns the member names of the active workspace (nil if none
// active) -- the cheap, facts-free scope for name-based fleet verbs. Includes
// a Theater's live resolved members (a registry read, not an attention fact,
// so it is as cheap as the explicit-names case) alongside any explicit
// Projects; Smartgroup membership is NOT included here (it needs attention
// facts this function doesn't have -- unchanged from before Theater existed).
func MemberNames() map[string]bool {
	w := Active()
	if w == nil {
		return nil
	}
	m := make(map[string]bool, len(w.Projects))
	for _, n := range w.Projects {
		m[n] = true
	}
	for n := range theaterMemberSet(w.Theater) {
		m[n] = true
	}
	return m
}

// MemberNamesReadOnly resolves explicit + theater workspace membership
// without repair. Nil members mean no active scope (or an explicit bypass);
// an empty non-nil map means an active workspace with no (currently
// resolvable) members. Errors must never be interpreted as unscoped success
// -- unlike MemberNames, a theater resolution failure here is a real error
// (this function's whole contract is "never silently wrong"), not a
// swallowed empty set. Smartgroup expressions require facts and are not
// evaluated here, just as in MemberNames.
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
	if theater := strings.TrimSpace(selected.Theater); theater != "" {
		names, err := registry.ProjectsInTheater(theater)
		if err != nil {
			return nil, fmt.Errorf("workspace: resolve theater %q: %w", theater, err)
		}
		for _, n := range names {
			members[n] = true
		}
	}
	return members, nil
}
