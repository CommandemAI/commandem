package registry

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Group is a first-class, named collection of registered projects (like
// a Claude.ai Project). It is a separate registry from projects/: a
// group owns an ordered member list, and each project belongs to at most
// one group (single-parent). Group metadata (emoji/description) and the
// optional group directives file give it a home of its own, so a group
// can exist with zero members and carry shared context.
type Group struct {
	Name        string
	Emoji       string
	Description string
	Members     []string // canonical project names, insertion-ordered
	// Filter makes this a SMART group: membership is COMPUTED per snapshot
	// by rules.SmartMatch (a conjunction of predicates like "dirty
	// stalled tag:client") instead of stored. Members is ignored when set.
	Filter string
	// RoadmapSource names a MEMBER project whose in-repo roadmap the whole
	// group shares (group-shared roadmap): every member's `commandem roadmap`
	// then reads + writes the source project's manifest, so related repos
	// (e.g. a fork and its origin) keep ONE roadmap. Empty = each member owns
	// its own roadmap, as before.
	RoadmapSource string
	ConfigPath    string // path to the file on disk
}

// tomlGroup is the on-disk wire shape for a group, mirroring tomlProject.
type tomlGroup struct {
	Name          string   `toml:"name"`
	Emoji         string   `toml:"emoji"`
	Description   string   `toml:"description"`
	Members       []string `toml:"members"`
	Filter        string   `toml:"filter,omitempty"`
	RoadmapSource string   `toml:"roadmap_source,omitempty"`
}

// GroupsDir returns commandem's group registry directory:
// $HOME/Library/Application Support/commandem/groups/. "" if the home dir
// can't be resolved.
func GroupsDir() string { return support.Path("groups") }

// LoadGroups reads all *.toml files from GroupsDir(), sorted by Name. A
// missing directory returns nil, nil ("no groups defined yet").
func LoadGroups() ([]Group, error) {
	dir := GroupsDir()
	if dir == "" {
		return nil, errors.New("could not resolve home directory")
	}
	return LoadGroupsFrom(dir)
}

// LoadGroupsFrom reads groups from an explicit directory. Path injection
// exists for testing against fixture dirs.
func LoadGroupsFrom(dir string) ([]Group, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read groups dir %s: %w", dir, err)
	}
	var groups []Group
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var tg tomlGroup
		if _, err := toml.DecodeFile(path, &tg); err != nil {
			return nil, fmt.Errorf("decode %s: %w", path, err)
		}
		if tg.Name == "" {
			return nil, fmt.Errorf("%s: name is required", path)
		}
		groups = append(groups, Group{
			Name:          tg.Name,
			Emoji:         tg.Emoji,
			Description:   tg.Description,
			Members:       tg.Members,
			Filter:        tg.Filter,
			RoadmapSource: tg.RoadmapSource,
			ConfigPath:    path,
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups, nil
}

// SaveGroup materializes a group into GroupsDir() as <slug>.toml,
// returning the written path. Idempotent: re-running overwrites the same
// slug. Members are de-duplicated (first occurrence wins) so a group file
// can never list a project twice.
func SaveGroup(g Group) (string, error) {
	if strings.TrimSpace(g.Name) == "" {
		return "", errors.New("group name is required")
	}
	dir := GroupsDir()
	if dir == "" {
		return "", errors.New("could not resolve groups directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create groups dir: %w", err)
	}
	out := filepath.Join(dir, Slug(g.Name)+".toml")
	tg := tomlGroup{
		Name:          g.Name,
		Emoji:         g.Emoji,
		Description:   g.Description,
		Members:       dedupMembers(g.Members),
		Filter:        g.Filter,
		RoadmapSource: g.RoadmapSource,
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(tg); err != nil {
		return "", fmt.Errorf("encode group entry: %w", err)
	}
	if err := store.WriteAtomic(out, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	return out, nil
}

// DeleteGroup removes a group's registry entry (<slug>.toml). Members are
// not touched (projects are unaffected; they simply become ungrouped).
// Errors if there is no such group.
func DeleteGroup(name string) (string, error) {
	dir := GroupsDir()
	if dir == "" {
		return "", errors.New("could not resolve groups directory")
	}
	out := filepath.Join(dir, Slug(name)+".toml")
	if _, err := os.Stat(out); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("no group %q (slug %q)", name, Slug(name))
		}
		return "", err
	}
	if err := os.Remove(out); err != nil {
		return "", fmt.Errorf("remove group entry: %w", err)
	}
	return out, nil
}

// FindGroup returns the group with the given name (exact, case-insensitive),
// and whether it was found.
func FindGroup(name string) (Group, bool, error) {
	groups, err := LoadGroups()
	if err != nil {
		return Group{}, false, err
	}
	for _, g := range groups {
		if strings.EqualFold(g.Name, name) {
			return g, true, nil
		}
	}
	return Group{}, false, nil
}

// GroupOf returns the name of the group a project belongs to (and whether
// it belongs to one). Membership is single-parent, so the first match is
// authoritative.
func GroupOf(project string) (string, bool, error) {
	groups, err := LoadGroups()
	if err != nil {
		return "", false, err
	}
	for _, g := range groups {
		for _, m := range g.Members {
			if strings.EqualFold(m, project) {
				return g.Name, true, nil
			}
		}
	}
	return "", false, nil
}

// RoadmapSourceFor returns the project whose in-repo roadmap the given
// project shares (via its group's roadmap_source), and whether sharing
// applies. Sharing applies when the project belongs to a group that names a
// roadmap_source OTHER than the project itself -- the source's manifest
// roadmap then backs every member. The source itself edits its own roadmap
// directly (false), so there is exactly one writer, no cycle.
func RoadmapSourceFor(project string) (string, bool, error) {
	groups, err := LoadGroups()
	if err != nil {
		return "", false, err
	}
	for _, g := range groups {
		if strings.TrimSpace(g.RoadmapSource) == "" {
			continue
		}
		for _, m := range g.Members {
			if strings.EqualFold(m, project) {
				if strings.EqualFold(g.RoadmapSource, project) {
					return "", false, nil
				}
				return g.RoadmapSource, true, nil
			}
		}
	}
	return "", false, nil
}

// SetGroupRoadmapSource sets (source != "") or clears (source == "") a
// group's shared-roadmap source. A non-empty source must already be a
// member -- the roadmap the group shares has to belong to the group.
func SetGroupRoadmapSource(groupName, source string) error {
	g, ok, err := FindGroup(groupName)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no group %q (create it with `commandem group create %s`)", groupName, groupName)
	}
	if source != "" {
		member := false
		for _, m := range g.Members {
			if strings.EqualFold(m, source) {
				member = true
				break
			}
		}
		if !member {
			return fmt.Errorf("%q is not a member of group %q -- add it first (`commandem group add %s %s`)",
				source, groupName, groupName, source)
		}
	}
	g.RoadmapSource = source
	_, err = SaveGroup(g)
	return err
}

// GroupMap returns a project-name -> group-name index for all groups, for
// cheap per-project lookup when stamping the materialized Project.Group.
func GroupMap() (map[string]string, error) {
	groups, err := LoadGroups()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string)
	for _, g := range groups {
		for _, member := range g.Members {
			m[member] = g.Name
		}
	}
	return m, nil
}

// AddMember adds project to group (which must already exist). Enforces
// single-parent: if project is currently in a different group, it is
// removed from that one first; the name of the group it was moved from
// (or "") is returned so the caller can surface the move.
func AddMember(groupName, project string) (movedFrom string, err error) {
	target, ok, err := FindGroup(groupName)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("no group %q (create it with `commandem group create %s`)", groupName, groupName)
	}
	// Remove from any other group first (single-parent).
	if cur, in, err := GroupOf(project); err != nil {
		return "", err
	} else if in && !strings.EqualFold(cur, target.Name) {
		if err := RemoveMember(cur, project); err != nil {
			return "", err
		}
		movedFrom = cur
	}
	// Already a member of the target -> no-op (still idempotent).
	for _, m := range target.Members {
		if strings.EqualFold(m, project) {
			return movedFrom, nil
		}
	}
	target.Members = append(target.Members, project)
	if _, err := SaveGroup(target); err != nil {
		return "", err
	}
	return movedFrom, nil
}

// RemoveMember drops project from group. A no-op if the project is not a
// member. Errors only if the group does not exist.
func RemoveMember(groupName, project string) error {
	g, ok, err := FindGroup(groupName)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no group %q", groupName)
	}
	kept := g.Members[:0:0]
	for _, m := range g.Members {
		if !strings.EqualFold(m, project) {
			kept = append(kept, m)
		}
	}
	g.Members = kept
	_, err = SaveGroup(g)
	return err
}

// RenameGroup renames a group, preserving its members and metadata.
// Errors if the source doesn't exist or the target name is already taken
// by a different group.
func RenameGroup(oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return errors.New("new group name is required")
	}
	g, ok, err := FindGroup(oldName)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no group %q", oldName)
	}
	if other, exists, _ := FindGroup(newName); exists && !strings.EqualFold(other.Name, g.Name) {
		return fmt.Errorf("group %q already exists", newName)
	}
	oldSlug := Slug(g.Name)
	g.Name = newName
	if _, err := SaveGroup(g); err != nil {
		return err
	}
	// The slug usually changes; remove the stale file. (If the slug is
	// unchanged - e.g. a case-only rename - SaveGroup already overwrote
	// the same path, so skip the delete.)
	if oldSlug != Slug(newName) {
		_, _ = DeleteGroup(oldName)
	}
	return nil
}

// UpdateGroupMeta sets a group's emoji and description (members unchanged).
func UpdateGroupMeta(name, emoji, description string) error {
	g, ok, err := FindGroup(name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no group %q", name)
	}
	g.Emoji = emoji
	g.Description = description
	_, err = SaveGroup(g)
	return err
}

// dedupMembers removes case-insensitive duplicate names, preserving the
// first occurrence and its order.
func dedupMembers(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, m := range in {
		k := strings.ToLower(m)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, m)
	}
	return out
}
