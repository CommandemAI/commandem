package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestKnownPrefsCoversEveryScalarField guards against knownPrefs drifting behind
// the Preferences struct: a new scalar pref added without a knownPrefs entry is
// invisible to `prefs --show`, `prefs set`, and the app's Settings editor, and
// silently non-resettable. This makes "knownPrefs completeness" (customizability
// phase 131) a durable guarantee, not a one-time audit.
//
// Excluded by design: schema_version (internal), and the per-hook overrides
// (the [hooks] table + its roadmap_push_binding/memory_capture_hook/
// ticket_stamp_hook *bool fields) -- those are managed through the hooks table
// and `commandem health`, not the flat knownPrefs surface.
func TestKnownPrefsCoversEveryScalarField(t *testing.T) {
	known := map[string]bool{}
	for _, kp := range knownPrefs {
		known[kp.Key] = true
	}

	excluded := map[string]bool{
		"schema_version":       true, // internal versioning, not user-facing
		"hooks":                true, // the [hooks] table (own surface)
		"limits":               true, // the [limits] table (commandem limits surface)
		"roadmap_push_binding": true, // per-hook override (hooks table / health)
		"memory_capture_hook":  true,
		"ticket_stamp_hook":    true,
		// The [roles.theater.<name>] tables (theater synergy #5, own
		// surface): `roles set <role> <binding> --theater <name>` writes
		// it, `roles [<pattern>] --theater <name>` reads it. A nested
		// map-of-maps keyed by theater name has no single `prefs set`
		// scalar shape, mirroring why the flat "roles" field itself is
		// handled by the per-role loop just below rather than a single
		// knownPrefs entry.
		"roles_by_theater": true,
		// per-project map, set with `prefs privacy_owner_messages <value> <project>`
		"privacy_owner_messages_projects": true,
		"privacy_other_messages_projects": true,
	}

	rt := reflect.TypeOf(support.Preferences{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		tag := f.Tag.Get("toml")
		name := strings.SplitN(tag, ",", 2)[0]
		if name == "" || name == "-" {
			continue
		}
		if name == "roles" {
			for _, role := range roles.All() {
				if !known["roles."+string(role)] {
					t.Errorf("missing preference roles.%s", role)
				}
			}
			continue
		}
		if excluded[name] {
			continue
		}
		if !known[name] {
			t.Errorf("Preferences field %q (toml %q) is missing from knownPrefs -- "+
				"add an entry so it's settable via `prefs set`, shown by `prefs --show`, "+
				"and resettable in the app (or add it to the test's excluded set with a reason).",
				f.Name, name)
		}
	}
}
