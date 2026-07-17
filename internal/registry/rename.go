package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
)

// RenameProject renames a registered project. It rewrites the `name` field of
// the project's registry entry IN PLACE (a comment-preserving line edit, not a
// marshal-and-overwrite) so the roadmap phases, agent, [[check]] array, and any
// hand-written comments survive -- Register() is deliberately NOT used here
// because its tomlProject omits the roadmap/agent fields and would drop them.
// The entry file is then moved to the new slug, and every group membership that
// named the old project is updated.
//
// It does NOT migrate ack/snooze state (that lives outside this package -- the
// caller handles it) or the in-repo manifest (kept, like `remove` keeps it).
func RenameProject(oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return errors.New("new project name is required")
	}
	configs, err := Load()
	if err != nil {
		return err
	}
	var cur *ProjectConfig
	for i := range configs {
		if strings.EqualFold(configs[i].Name, newName) && !strings.EqualFold(configs[i].Name, oldName) {
			return fmt.Errorf("a project named %q already exists", newName)
		}
		if strings.EqualFold(configs[i].Name, oldName) {
			c := configs[i]
			cur = &c
		}
	}
	if cur == nil {
		return fmt.Errorf("no project %q", oldName)
	}
	if cur.ConfigPath == "" {
		return fmt.Errorf("project %q has no registry entry on disk", oldName)
	}

	raw, err := os.ReadFile(cur.ConfigPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", cur.ConfigPath, err)
	}
	lines := strings.Split(string(raw), "\n")
	lines = setTopLevelKey(lines, "name", encTOMLString(newName))
	out := strings.Join(lines, "\n")

	// The result must still decode and must still name the project we intend.
	var check tomlProject
	if _, derr := toml.Decode(out, &check); derr != nil {
		return fmt.Errorf("refusing to write: result would be invalid TOML: %w", derr)
	}
	if !strings.EqualFold(check.Name, newName) {
		return fmt.Errorf("refusing to write: name field did not update (got %q)", check.Name)
	}

	dir := Dir()
	if dir == "" {
		return errors.New("could not resolve registry directory")
	}
	newPath := filepath.Join(dir, Slug(newName)+".toml")
	if err := store.WriteAtomic(newPath, []byte(out), 0o644); err != nil {
		return err
	}
	// Drop the stale file when the slug changed (a case-only rename keeps the
	// same slug -- WriteAtomic already overwrote it, so skip the delete).
	if filepath.Clean(cur.ConfigPath) != filepath.Clean(newPath) {
		if _, err := RemoveByPath(cur.ConfigPath); err != nil {
			return fmt.Errorf("wrote new entry but could not remove old (%s): %w", cur.ConfigPath, err)
		}
	}

	return renameProjectInGroups(oldName, newName)
}

// renameProjectInGroups updates every group whose member list named the old
// project so it names the new one instead (single edit + save per affected
// group). A group that didn't reference the project is left untouched.
func renameProjectInGroups(oldName, newName string) error {
	groups, err := LoadGroups()
	if err != nil {
		// Groups are optional; a load failure shouldn't block a completed rename.
		return nil
	}
	for _, g := range groups {
		changed := false
		for i, m := range g.Members {
			if strings.EqualFold(m, oldName) {
				g.Members[i] = newName
				changed = true
			}
		}
		if changed {
			if _, err := SaveGroup(g); err != nil {
				return fmt.Errorf("update group %q membership: %w", g.Name, err)
			}
		}
	}
	return nil
}
