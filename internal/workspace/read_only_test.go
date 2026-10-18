package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type readOnlyTreeEntry struct {
	Mode     os.FileMode
	Modified int64
	Bytes    string
}

func readOnlyHome(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "commandem")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
	return root
}

func readOnlyTree(t *testing.T, root string) map[string]readOnlyTreeEntry {
	t.Helper()
	result := map[string]readOnlyTreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := readOnlyTreeEntry{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value.Bytes = string(data)
		}
		result[rel] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMemberNamesReadOnlyPreservesStore(t *testing.T) {
	for _, test := range []struct {
		name, raw, override string
		want                map[string]bool
		bad                 bool
	}{
		{"malformed", `{"active":"scope-canary",`, "", nil, true},
		{"empty", "", "", nil, true},
		{"null_shape", "null", "", nil, true},
		{"unresolved_persisted", `{"schema_version":1,"active":"missing"}`, "", nil, true},
		{"unresolved_override", `{"schema_version":1}`, "missing", nil, true},
		{"ambiguous", `{"schema_version":1,"active":"work","workspaces":[{"name":"WORK","projects":["A"]},{"name":"work","projects":["B"]}]}`, "", nil, true},
		{"persisted", `{"schema_version":1,"active":"work","workspaces":[{"name":"WORK","projects":["A","B"]}]}`, "", map[string]bool{"A": true, "B": true}, false},
		{"override", `{"schema_version":1,"active":"other","workspaces":[{"name":"work","projects":["A"]},{"name":"other","projects":["B"]}]}`, "WORK", map[string]bool{"A": true}, false},
		{"empty_members", `{"schema_version":1,"active":"work","workspaces":[{"name":"work","smartgroup":"dirty"}]}`, "", map[string]bool{}, false},
		{"old_shape", `{"active":"work","workspaces":[{"name":"work","projects":["A"]}]}`, "", map[string]bool{"A": true}, false},
		{"future_additive", `{"schema_version":99,"active":"work","workspaces":[{"name":"work","projects":["A"],"future":"preserved"}],"future":[1,2]}`, "", map[string]bool{"A": true}, false},
		{"no_active", `{"schema_version":1,"workspaces":[{"name":"work","projects":["A"]}]}`, "", nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := readOnlyHome(t)
			if err := os.WriteFile(filepath.Join(root, "workspaces.json"), []byte(test.raw), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_WORKSPACE", test.override)
			before := readOnlyTree(t, root)
			got, err := MemberNamesReadOnly()
			if (err != nil) != test.bad {
				t.Errorf("scope error=%t, want %t", err != nil, test.bad)
			}
			if err != nil && (!strings.Contains(err.Error(), "workspace") || strings.Contains(err.Error(), "scope-canary")) {
				t.Error("scope error was not content-free and named")
			}
			if !test.bad && !reflect.DeepEqual(got, test.want) {
				t.Errorf("members=%v, want %v", got, test.want)
			}
			if after := readOnlyTree(t, root); !reflect.DeepEqual(before, after) {
				t.Error("read-only scope lookup changed actual store tree")
			}
		})
	}
}

func TestMemberNamesReadOnlyMissingAndBypass(t *testing.T) {
	root := readOnlyHome(t)
	before := readOnlyTree(t, root)
	if got, err := MemberNamesReadOnly(); err != nil || got != nil {
		t.Fatal("missing default store did not remain unscoped")
	}
	if !reflect.DeepEqual(before, readOnlyTree(t, root)) {
		t.Fatal("missing store was created")
	}
	t.Setenv("COMMANDEM_WORKSPACE", "missing")
	if _, err := MemberNamesReadOnly(); err == nil {
		t.Error("explicit unresolved scope with missing store became unscoped")
	}
	t.Setenv("COMMANDEM_WORKSPACE", "")
	if err := os.Mkdir(filepath.Join(root, "workspaces.json"), 0700); err != nil {
		t.Fatal(err)
	}
	before = readOnlyTree(t, root)
	if _, err := MemberNamesReadOnly(); err == nil {
		t.Error("unreadable state became unscoped")
	}
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
	t.Setenv("COMMANDEM_WORKSPACE", "unresolved")
	if got, err := MemberNamesReadOnly(); err != nil || got != nil {
		t.Error("explicit bypass read or interpreted poisoned state")
	}
	if !reflect.DeepEqual(before, readOnlyTree(t, root)) {
		t.Error("bypass changed poisoned state")
	}
}

func TestMemberNamesLegacyQuarantineRemains(t *testing.T) {
	root := readOnlyHome(t)
	if err := os.WriteFile(filepath.Join(root, "workspaces.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := MemberNames(); got != nil {
		t.Fatal("legacy corrupt state did not self-heal unscoped")
	}
	if _, err := os.Stat(filepath.Join(root, "workspaces.json")); !os.IsNotExist(err) {
		t.Fatal("legacy corruption no longer quarantines")
	}
	files, err := filepath.Glob(filepath.Join(root, "workspaces.json.corrupt*"))
	if err != nil || len(files) != 1 {
		t.Fatal("legacy quarantine evidence missing")
	}
}
