package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/appprefs"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// cmdRename renames a registered project: `commandem rename <pattern> <new-name>`.
// The registry entry is rewritten in place (roadmap missions + comments preserved),
// its group memberships are updated, and ack/snooze state keyed by the old name
// is migrated. The in-repo manifest's `name` field is synced to match (so a
// later repoint/re-add can't resurrect the old name as a duplicate entry).
//
// The menubar's own name-keyed prefs (pin, hide, home order, last selection)
// live in ITS UserDefaults, not the registry, so this verb cannot migrate them.
// The app migrates them itself via ProjectPrefs.rename immediately after this
// verb returns, which covers every rename started from the app. A rename typed
// at the CLI while the app is not running still leaves those behind -- narrow
// and reversible (rename back), but real, and stated rather than implied.
// Reversible -- rename back anytime.
func cmdRename(args []string) int {
	flagSet := flag.NewFlagSet("rename", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem rename <project> <new-name>")
		fmt.Fprintln(flagSet.Output(),
			"  Renames a registered project. The entry's name is edited in place so")
		fmt.Fprintln(flagSet.Output(),
			"  the roadmap Missions + comments survive; group memberships and ack/snooze")
		fmt.Fprintln(flagSet.Output(),
			"  state migrate to the new name, and the in-repo manifest name is synced. Reversible.")
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: rename needs <project> <new-name>")
		return 2
	}
	newName := rest[len(rest)-1]
	// Everything before the final arg is the pattern (so a multi-word pattern
	// works: `commandem rename job hunt "Job Search"` -> pattern "job hunt").
	pattern := rest[0]
	for i := 1; i < len(rest)-1; i++ {
		pattern += " " + rest[i]
	}

	p, code := resolveProject(pattern)
	if code != 0 {
		return code
	}
	oldName := p.Name
	if oldName == newName {
		fmt.Printf("Already named %q.\n", newName)
		return 0
	}

	if err := registry.RenameProject(oldName, newName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: rename: %v\n", err)
		return 1
	}

	// Quick-actions cache and pins are keyed by project name and hold prompt
	// text; drop the old name's cache (rebuilt on next call) and move its pins to the new name (best-effort).
	_, _ = quick.PurgeCache(quickCacheDir(), oldName)
	_ = quick.RenamePins(quickPinsPath(), oldName, newName) // pins follow the project

	// Migrate ack/snooze state keyed by the old name so a muted project stays
	// muted under its new name (best-effort; a failure here doesn't undo the
	// rename that already succeeded).
	_ = mutateState(func(s *State) error {
		if e, ok := s.Acked[oldName]; ok {
			s.Acked[newName] = e
			delete(s.Acked, oldName)
		}
		if e, ok := s.Snoozed[oldName]; ok {
			s.Snoozed[newName] = e
			delete(s.Snoozed, oldName)
		}
		if e, ok := s.AttentionTimestamps[oldName]; ok {
			s.AttentionTimestamps[newName] = e
			delete(s.AttentionTimestamps, oldName)
		}
		return nil
	})

	// Carry the recorded last-chat session id (agents store, keyed by name) to
	// the new name so `@latest` resolves the SAME conversation under it -- else
	// step 1 misses and only the on-disk-by-cwd guess catches it. Best-effort;
	// the stale old entry is harmless (its name no longer resolves).
	if as, aerr := agents.LoadStore(); aerr == nil {
		// The recorded privacy of every chat session moves with it: a renamed
		// project must not forget that one of its sessions was incognito.
		_ = as.CopyChatPrivacy(oldName, newName)
	}

	fmt.Printf("Renamed %q to %q.\n", oldName, newName)

	// Workspace membership is keyed by project name: without this the renamed
	// project drops out of the active workspace and every surface (2026-11-19).
	if ws, werr := workspace.RenameProject(oldName, newName); werr != nil {
		fmt.Fprintf(os.Stderr, "commandem: renamed, but workspace membership was not migrated: %v\n"+
			"  fix: commandem workspace add <workspace> %q\n", werr, newName)
	} else if len(ws) > 0 {
		fmt.Printf("Migrated workspace membership: %s\n", strings.Join(ws, ", "))
	}

	// Sync the IN-REPO manifest's name to match. Without this the manifest keeps
	// the OLD name, so a later `commandem add <folder>` (the app's Repoint, or a
	// re-scan) reads the stale name and re-registers the project under it -- the
	// "two projects, Project7 and scarcrux-project7" duplicate. Best-effort: a
	// failure here doesn't undo the rename that already succeeded.
	if changed, merr := registry.UpdateManifestName(p.WorkingDir, newName); merr != nil {
		fmt.Fprintf(os.Stderr, "commandem: renamed, but the in-repo manifest name was not updated (%s): %v\n",
			registry.ManifestPath(p.WorkingDir), merr)
	} else if changed {
		fmt.Printf("Synced the in-repo manifest name (%s).\n", registry.ManifestPath(p.WorkingDir))
	}
	// Carry the menubar's name-keyed defaults across too (pin, hide, home
	// order, last selection). Named on stdout rather than done silently --
	// this reaches outside the registry into another process's preferences.
	if keys := appprefs.RenameProject(oldName, newName); len(keys) > 0 {
		fmt.Printf("Migrated %d menubar preference(s): %s\n",
			len(keys), strings.Join(keys, ", "))
	}
	if changed, err := collabsync.DefaultDestinationDefaultsStore().RenameProject(oldName, newName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: renamed, but the project comment destination default was not migrated: %v\n", err)
	} else if changed {
		fmt.Println("Migrated the project comment destination default.")
	}
	return 0
}
