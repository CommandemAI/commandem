package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// RenameProject renames a registered project. It rewrites the `name` field of
// the project's registry entry IN PLACE (a comment-preserving line edit, not a
// marshal-and-overwrite) so the roadmap missions, agent, [[check]] array, and any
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

// UpdateManifestName rewrites the `name` key of a project's IN-REPO manifest
// (commandem.toml, or a legacy polaris.toml) to newName, comment-preservingly.
// This is the rename-time exception to fields.go's "name is not an in-place
// field edit" rule: a rename IS the registry re-sync that comment defers to, so
// the manifest should track it instead of drifting to the old label.
//
// Best-effort by contract, so the caller can treat a failure as a warning
// without unwinding a registry rename that already committed: a project with no
// in-repo manifest returns (false, nil), a name already in sync is a no-op
// (false, nil), and only a real read/parse/write problem returns an error. The
// bool reports whether the file was changed (for the caller's stdout note).
func UpdateManifestName(repoPath, newName string) (bool, error) {
	newName = strings.TrimSpace(newName)
	if repoPath == "" || newName == "" {
		return false, nil
	}
	if !HasManifest(repoPath) {
		return false, nil // registry-only project; nothing in-repo to sync
	}
	cur, err := ReadManifestFields(repoPath)
	if err != nil {
		return false, err
	}
	if cur.Name == newName {
		return false, nil
	}
	mp := ManifestPath(repoPath)
	raw, err := os.ReadFile(mp)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", mp, err)
	}
	if err := checkManifestWritable(mp, raw); err != nil {
		return false, err
	}
	lines := strings.Split(string(raw), "\n")
	lines = setTopLevelKey(lines, "name", encTOMLString(newName))
	out := strings.Join(lines, "\n")

	// Same guardrail as RenameProject: the result must still decode and must
	// still name the project we intend, or we leave the file untouched.
	var check tomlProject
	if _, derr := toml.Decode(out, &check); derr != nil {
		return false, fmt.Errorf("refusing to write: result would be invalid TOML: %w", derr)
	}
	if !strings.EqualFold(check.Name, newName) {
		return false, fmt.Errorf("refusing to write: name field did not update (got %q)", check.Name)
	}
	if err := store.WriteAtomic(mp, []byte(out), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// NormalizeManifestWorkingDir rewrites a project's IN-REPO manifest working_dir
// to "." when it holds a STALE or REDUNDANT absolute path -- the repoint-time
// companion to UpdateManifestName. `commandem add <path>` updates the REGISTRY
// working_dir but never touched the manifest, so after a folder move the in-repo
// commandem.toml kept pointing at the OLD location ("repointed but the project
// files didn't update"). Canonical "." is move-proof.
//
// Only an absolute value that is REDUNDANT (resolves to repoPath) or STALE (its
// dir no longer exists) is normalized; a relative subpath or a LIVE cross-pointer
// to an existing different dir is left untouched. Best-effort: no manifest, or an
// already-"."/relative value, is a clean no-op. Returns whether the file changed.
func NormalizeManifestWorkingDir(repoPath string) (bool, error) {
	if repoPath == "" || !HasManifest(repoPath) {
		return false, nil
	}
	cur, err := ReadManifestFields(repoPath)
	if err != nil {
		return false, err
	}
	wd := support.ExpandHome(strings.TrimSpace(cur.WorkingDir))
	if wd == "" || wd == "." || !filepath.IsAbs(wd) {
		return false, nil // already canonical, or a relative subpath -> leave it
	}
	abs := filepath.Clean(wd)
	redundant := abs == filepath.Clean(repoPath)
	_, statErr := os.Stat(abs)
	stale := statErr != nil
	if !redundant && !stale {
		return false, nil // a live cross-pointer -> intentional, leave it
	}
	mp := ManifestPath(repoPath)
	raw, err := os.ReadFile(mp)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", mp, err)
	}
	if err := checkManifestWritable(mp, raw); err != nil {
		return false, err
	}
	lines := setTopLevelKey(strings.Split(string(raw), "\n"), "working_dir", encTOMLString("."))
	out := strings.Join(lines, "\n")
	var check tomlProject
	if _, derr := toml.Decode(out, &check); derr != nil {
		return false, fmt.Errorf("refusing to write: result would be invalid TOML: %w", derr)
	}
	if err := store.WriteAtomic(mp, []byte(out), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// SetProjectIcon sets (or clears, when emoji is empty) a registered project's
// icon_emoji -- the avatar the sidebar/snapshot shows (custom image > emoji >
// monogram). Like RenameProject it's a comment-preserving line edit of the
// registry entry, NOT a Register() rewrite, so the roadmap missions + comments
// survive. The in-repo manifest is left alone.
func SetProjectIcon(name, emoji string) error {
	emoji = strings.TrimSpace(emoji)
	configs, err := Load()
	if err != nil {
		return err
	}
	var cur *ProjectConfig
	for i := range configs {
		if strings.EqualFold(configs[i].Name, name) {
			c := configs[i]
			cur = &c
			break
		}
	}
	if cur == nil {
		return fmt.Errorf("no project %q", name)
	}
	if cur.ConfigPath == "" {
		return fmt.Errorf("project %q has no registry entry on disk", name)
	}
	raw, err := os.ReadFile(cur.ConfigPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", cur.ConfigPath, err)
	}
	lines := strings.Split(string(raw), "\n")
	if emoji == "" {
		lines = removeTopLevelKey(lines, "icon_emoji")
	} else {
		lines = setTopLevelKey(lines, "icon_emoji", encTOMLString(emoji))
	}
	out := strings.Join(lines, "\n")
	var check tomlProject
	if _, derr := toml.Decode(out, &check); derr != nil {
		return fmt.Errorf("refusing to write: result would be invalid TOML: %w", derr)
	}
	return store.WriteAtomic(cur.ConfigPath, []byte(out), 0o644)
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
