// Package appprefs migrates the macOS menubar's NAME-KEYED user defaults when
// the CLI renames a project.
//
// Pins, hides, home order and the last-selection keys belong to the menubar,
// not the registry, and every one of them is keyed by the project's NAME. So a
// rename that touches only the registry silently drops them -- a renamed
// project came back unpinned (owner report 2026-08-11).
//
// The app migrates its own defaults for renames started in the app. This
// package covers the other path: `commandem rename` typed at a terminal, where
// no app code runs at all.
//
// Writes go through `defaults`, deliberately, NOT by editing the plist. macOS
// preferences are owned by cfprefsd, which caches them; a direct plist write
// while the app is running is ignored or overwritten. Going through the tool
// is the supported path and is safe whether the app is running or not.
package appprefs

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Domain is the menubar's bundle identifier, which is also its defaults domain.
// Kept in lockstep with contract/vocab.json by TestProjectNamePrefsMatchContract.
const Domain = "com.scarcrux.commandem.menubar"

// domain returns the defaults domain to read and write, and whether touching
// it is allowed. CFPreferences ignores $HOME, so a private HOME does NOT
// isolate a test from the owner's real menubar preferences. Therefore:
//   - COMMANDEM_APPPREFS_DOMAIN redirects every read and write (the e2e harness
//     sets a throwaway domain);
//   - the REAL domain is refused whenever the code runs under `go test`
//     (testing.Testing) or the e2e marker COMMANDEM_E2E=1 is set, unless the
//     opt-in live test sets COMMANDEM_APPPREFS_ALLOW_REAL=1.
func domain() (string, bool) {
	d := os.Getenv("COMMANDEM_APPPREFS_DOMAIN")
	if d == "" {
		d = Domain
	}
	if d == Domain && os.Getenv("COMMANDEM_APPPREFS_ALLOW_REAL") != "1" &&
		(testing.Testing() || os.Getenv("COMMANDEM_E2E") == "1") {
		return d, false
	}
	return d, true
}

// ListKeys hold newline-delimited lists of project names.
var ListKeys = []string{
	"commandem.pinnedProjects",
	"commandem.hiddenProjects",
	"commandem.homeHidden",
	"commandem.homeOrder",
}

// ScalarKeys hold exactly one project name.
var ScalarKeys = []string{
	"commandem.lastProject",
	"commandem.lastSecondary",
	"commandem.lastSelection",
}

// RenameProject rewrites every occurrence of old to new across the menubar's
// name-keyed defaults. It is best-effort by design: this is a convenience on
// top of a registry rename that has already succeeded, so a missing key, an
// absent domain, or a machine with no `defaults` at all must never fail the
// rename. Returns the keys it actually changed, for disclosure.
func RenameProject(old, new string) []string {
	if runtime.GOOS != "darwin" || old == new || old == "" || new == "" {
		return nil
	}
	var changed []string
	for _, key := range ListKeys {
		raw, ok := readDefault(key)
		if !ok || raw == "" {
			continue
		}
		items := strings.Split(raw, "\n")
		seen := make(map[string]bool, len(items))
		out := make([]string, 0, len(items))
		hit := false
		for _, it := range items {
			if it == old {
				it, hit = new, true
			}
			// Renaming onto a name already present must not list it twice.
			if seen[it] {
				continue
			}
			seen[it] = true
			out = append(out, it)
		}
		if !hit {
			continue
		}
		if writeDefault(key, strings.Join(out, "\n")) {
			changed = append(changed, key)
		}
	}
	for _, key := range ScalarKeys {
		if raw, ok := readDefault(key); ok && raw == old {
			if writeDefault(key, new) {
				changed = append(changed, key)
			}
		}
	}
	return changed
}

// ReadString returns one value from the menubar app's defaults domain.
//
// The mobile web API uses this narrow read surface to report the model and
// effort a NEW project will inherit from the desktop settings. Keeping the
// read here preserves the cfprefsd discipline used by RenameProject instead
// of teaching the web server to parse the app's plist directly.
func ReadString(key string) (string, bool) {
	return readDefault(key)
}

func readDefault(key string) (string, bool) {
	d, ok := domain()
	if !ok {
		return "", false
	}
	out, err := exec.Command("defaults", "read", d, key).Output()
	if err != nil {
		return "", false // absent key or domain: nothing to migrate
	}
	return strings.TrimSuffix(string(out), "\n"), true
}

func writeDefault(key, val string) bool {
	d, ok := domain()
	if !ok {
		return false
	}
	return exec.Command("defaults", "write", d, key, "-string", val).Run() == nil
}
