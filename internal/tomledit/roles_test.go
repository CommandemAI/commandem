package tomledit

import (
	"testing"

	"github.com/BurntSushi/toml"
)

// rolePrefs mirrors the real consumer's shape (internal/support.Preferences
// and internal/registry's manifest Fields both follow this pattern): a
// roles_* prefix for scalar role settings, a flat "roles" binding map, and
// "roles.tasks" pulled out separately rather than decoded into the target.
type rolePrefs struct {
	Name                          string            `toml:"name"`
	RolesSuperFloor               string            `toml:"roles_super_floor"`
	RolesEnforceEdits             string            `toml:"roles_enforce_edits"`
	RolesReadCapLines             int               `toml:"roles_read_cap_lines"`
	RolesDemotionMode             string            `toml:"roles_demotion_mode"`
	RolesDemotionCountdownSeconds int               `toml:"roles_demotion_countdown_seconds"`
	Roles                         map[string]string `toml:"roles"`
}

func decodeRaw(t *testing.T, src string) map[string]interface{} {
	t.Helper()
	var raw map[string]interface{}
	if _, err := toml.Decode(src, &raw); err != nil {
		t.Fatalf("toml.Decode fixture: %v", err)
	}
	return raw
}

// The real round trip: a [roles] table with special scalar keys promoted to
// roles_*, a plain binding left in the flat "roles" map, and [roles.tasks]
// pulled out and returned separately rather than decoded into the target.
func TestDecodeRoleTablesRoundTrip(t *testing.T) {
	raw := decodeRaw(t, `name = "proj"

[roles]
build = "sonnet"
super_floor = "hard"
enforce_edits = "ask"
read_cap_lines = 500
demotion_mode = "ask"
demotion_countdown_seconds = 15

[roles.tasks]
docs = "writer"
review = "fable"
`)
	var target rolePrefs
	tasks, theaters, err := DecodeRoleTables(raw, &target)
	if err != nil {
		t.Fatalf("DecodeRoleTables: %v", err)
	}
	if target.Name != "proj" {
		t.Fatalf("Name = %q, want proj", target.Name)
	}
	if target.RolesSuperFloor != "hard" || target.RolesEnforceEdits != "ask" || target.RolesReadCapLines != 500 {
		t.Fatalf("scalar role settings not promoted: %+v", target)
	}
	if target.RolesDemotionMode != "ask" || target.RolesDemotionCountdownSeconds != 15 {
		t.Fatalf("demotion-mode settings not promoted: %+v", target)
	}
	if len(target.Roles) != 1 || target.Roles["build"] != "sonnet" {
		t.Fatalf("Roles should contain only the plain binding: %+v", target.Roles)
	}
	if target.Roles["super_floor"] != "" || target.Roles["enforce_edits"] != "" || target.Roles["read_cap_lines"] != "" ||
		target.Roles["demotion_mode"] != "" || target.Roles["demotion_countdown_seconds"] != "" {
		t.Fatalf("special keys leaked into the flat Roles map: %+v", target.Roles)
	}
	want := map[string]string{"docs": "writer", "review": "fable"}
	if len(tasks) != len(want) {
		t.Fatalf("tasks = %v, want %v", tasks, want)
	}
	for k, v := range want {
		if tasks[k] != v {
			t.Fatalf("tasks[%q] = %q, want %q", k, tasks[k], v)
		}
	}
	if theaters != nil {
		t.Fatalf("theaters = %v, want nil when no [roles.theater.*] exists", theaters)
	}
}

// The theater synergy's own round trip: a [roles.theater.<name>] table per
// theater, each a flat role->binding map, pulled out separately -- same
// treatment as [roles.tasks] -- and never leaking into the flat Roles map
// nor requiring a theater key to also appear in Roles/RolesTasks.
func TestDecodeRoleTablesRoundTripTheater(t *testing.T) {
	raw := decodeRaw(t, `name = "proj"

[roles]
build = "sonnet"

[roles.tasks]
docs = "writer"

[roles.theater.web-presence]
worker = "codex/gpt-5"
super = "claude/opus"

[roles.theater.data-platform]
worker = "local/vendor-model"
`)
	var target rolePrefs
	tasks, theaters, err := DecodeRoleTables(raw, &target)
	if err != nil {
		t.Fatalf("DecodeRoleTables: %v", err)
	}
	if len(target.Roles) != 1 || target.Roles["build"] != "sonnet" {
		t.Fatalf("Roles should contain only the plain binding: %+v", target.Roles)
	}
	if target.Roles["theater"] != "" {
		t.Fatalf("the theater table leaked into the flat Roles map: %+v", target.Roles)
	}
	if len(tasks) != 1 || tasks["docs"] != "writer" {
		t.Fatalf("tasks = %v", tasks)
	}
	want := map[string]map[string]string{
		"web-presence":  {"worker": "codex/gpt-5", "super": "claude/opus"},
		"data-platform": {"worker": "local/vendor-model"},
	}
	if len(theaters) != len(want) {
		t.Fatalf("theaters = %v, want %v", theaters, want)
	}
	for name, wantBindings := range want {
		got := theaters[name]
		if len(got) != len(wantBindings) {
			t.Fatalf("theaters[%q] = %v, want %v", name, got, wantBindings)
		}
		for role, binding := range wantBindings {
			if got[role] != binding {
				t.Fatalf("theaters[%q][%q] = %q, want %q", name, role, got[role], binding)
			}
		}
	}
}

func TestDecodeRoleTablesRejectsTheaterNotATable(t *testing.T) {
	raw := map[string]interface{}{
		"roles": map[string]interface{}{
			"theater": "oops",
		},
	}
	_, _, err := DecodeRoleTables(raw, &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error when roles.theater is not a table, got nil")
	}
}

func TestDecodeRoleTablesRejectsTheaterEntryNotATable(t *testing.T) {
	raw := map[string]interface{}{
		"roles": map[string]interface{}{
			"theater": map[string]interface{}{
				"web-presence": "oops",
			},
		},
	}
	_, _, err := DecodeRoleTables(raw, &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error when roles.theater.<name> is not a table, got nil")
	}
}

func TestDecodeRoleTablesRejectsNonStringTheaterBindingValue(t *testing.T) {
	raw := map[string]interface{}{
		"roles": map[string]interface{}{
			"theater": map[string]interface{}{
				"web-presence": map[string]interface{}{
					"worker": 5,
				},
			},
		},
	}
	_, _, err := DecodeRoleTables(raw, &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error when a theater role binding is not a string, got nil")
	}
}

// With no [roles] table at all, decoding must succeed with zero values and
// a nil tasks map -- not an error.
func TestDecodeRoleTablesNoRolesTable(t *testing.T) {
	raw := decodeRaw(t, `name = "proj"
`)
	var target rolePrefs
	tasks, theaters, err := DecodeRoleTables(raw, &target)
	if err != nil {
		t.Fatalf("DecodeRoleTables: %v", err)
	}
	if tasks != nil {
		t.Fatalf("tasks = %v, want nil when no [roles.tasks] exists", tasks)
	}
	if theaters != nil {
		t.Fatalf("theaters = %v, want nil when no [roles.theater] exists", theaters)
	}
	if target.Name != "proj" {
		t.Fatalf("Name = %q, want proj", target.Name)
	}
}

// --- malformed input: sane errors, never a panic -------------------------

func TestDecodeRoleTablesRejectsNonMapValue(t *testing.T) {
	_, _, err := DecodeRoleTables("not a map", &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error for a non-map value, got nil")
	}
}

func TestDecodeRoleTablesRejectsTasksNotATable(t *testing.T) {
	raw := map[string]interface{}{
		"roles": map[string]interface{}{
			"tasks": "oops",
		},
	}
	_, _, err := DecodeRoleTables(raw, &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error when roles.tasks is not a table, got nil")
	}
}

func TestDecodeRoleTablesRejectsNonStringTaskValue(t *testing.T) {
	raw := map[string]interface{}{
		"roles": map[string]interface{}{
			"tasks": map[string]interface{}{
				"docs": 5,
			},
		},
	}
	_, _, err := DecodeRoleTables(raw, &rolePrefs{})
	if err == nil {
		t.Fatal("expected an error when a task value is not a string, got nil")
	}
}

// Duplicate top-level keys are invalid TOML; the real toml.Decode a caller
// would use before reaching DecodeRoleTables already rejects them with a
// sane error rather than silently picking one -- pinned here so a future
// change to how the raw map is produced doesn't quietly start tolerating
// (and so corrupting) duplicate-key input.
func TestDuplicateTopLevelKeysRejectedBeforeDecodeRoleTables(t *testing.T) {
	var raw map[string]interface{}
	_, err := toml.Decode("name = \"a\"\nname = \"b\"\n", &raw)
	if err == nil {
		t.Fatal("expected toml.Decode to reject duplicate keys, got nil error")
	}
}
