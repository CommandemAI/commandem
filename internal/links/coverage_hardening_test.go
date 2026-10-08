package links

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Persistence was untested at the coverage baseline. Keep every state file
// and hook inside temporary directories so these checks cannot touch real history.
func isolateLinksState(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", dir)
	return filepath.Join(dir, "links.json")
}

func TestCoverageStateRoundTripAndMutation(t *testing.T) {
	path := isolateLinksState(t)
	if got := statePath(); got != path {
		t.Fatalf("state path = %q, want %q", got, path)
	}
	if got := LoadState(); got.SchemaVersion != CurrentSchemaVersion || got.Projects == nil || len(got.Projects) != 0 {
		t.Fatalf("missing state = %+v", got)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	state := emptyState()
	UpdateState(&state, []Result{{Project: "site", BrokenCount: 2, Output: "two broken links", CheckedAt: now}})
	state.SchemaVersion = 0
	if err := SaveState(state); err != nil {
		t.Fatal(err)
	}
	state.SchemaVersion = CurrentSchemaVersion
	if got := LoadState(); !reflect.DeepEqual(got, state) {
		t.Fatalf("round trip = %+v, want %+v", got, state)
	}
	if err := MutateState(func(s *State) {
		UpdateState(s, []Result{{Project: "site", OK: true, Output: "recovered", CheckedAt: now.Add(time.Minute)}})
	}); err != nil {
		t.Fatal(err)
	}
	got := LoadState().Projects["site"]
	if !got.OK || got.BrokenCount != 0 || got.LastOutput != "recovered" || len(got.History) != 2 || got.History[0].BrokenCount != 2 || !got.History[1].OK {
		t.Fatalf("persisted recovery = %+v", got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file left after save: %v", err)
	}
}

func TestCoverageLoadStateVariants(t *testing.T) {
	for _, tc := range []struct {
		name, data          string
		quarantine, blocked bool
	}{
		{name: "legacy", data: `{}`},
		{name: "null projects", data: `{"schema_version":1,"projects":null}`},
		{name: "corrupt", data: `{"projects":`, quarantine: true},
		{name: "quarantine fails", data: `not json`, quarantine: true, blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolateLinksState(t)
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.blocked {
				if err := os.Mkdir(path+".corrupt", 0700); err != nil {
					t.Fatal(err)
				}
			}
			got := LoadState()
			if got.Projects == nil || len(got.Projects) != 0 {
				t.Fatalf("loaded projects = %+v", got)
			}
			if tc.quarantine {
				if got.SchemaVersion != CurrentSchemaVersion {
					t.Fatalf("corrupt fallback = %+v", got)
				}
				preservedPath := path + ".corrupt"
				if tc.blocked {
					preservedPath = path
				}
				data, err := os.ReadFile(preservedPath)
				if err != nil || string(data) != tc.data {
					t.Fatalf("corrupt bytes not preserved: %q, %v", data, err)
				}
				if !tc.blocked {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("original not quarantined: %v", err)
					}
					if err := MutateState(func(s *State) { s.Projects["new"] = ProjectState{OK: true} }); err != nil {
						t.Fatal(err)
					}
					data, err = os.ReadFile(preservedPath)
					if err != nil || string(data) != tc.data || !LoadState().Projects["new"].OK {
						t.Fatalf("mutation lost quarantine or new state: %q, %v", data, err)
					}
				}
			}
		})
	}
}

func TestCoverageMutationRefusesFutureSchema(t *testing.T) {
	path := isolateLinksState(t)
	original := `{"schema_version":2,"projects":{},"future_field":"preserve"}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	err := MutateState(func(s *State) { called = true })
	if err == nil || !strings.Contains(err.Error(), "refusing to rewrite") || called {
		t.Fatalf("future schema mutation: called=%v, err=%v", called, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != original {
		t.Fatalf("future state changed: %q, %v", got, err)
	}
}

func TestCoverageSaveStateErrors(t *testing.T) {
	path := isolateLinksState(t)
	// A regular file in place of the support directory deterministically rejects writes.
	blocker := filepath.Join(filepath.Dir(path), "blocker")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", blocker)
	if err := SaveState(emptyState()); err == nil {
		t.Fatal("save through a regular file succeeded")
	}
	if got := LoadState(); len(got.Projects) != 0 || got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("unreadable state = %+v", got)
	}
	if err := MutateState(func(s *State) { s.Projects["new"] = ProjectState{} }); err == nil {
		t.Fatal("mutation swallowed save error")
	}
	t.Setenv("COMMANDEM_HOME", filepath.Dir(path))
	s := emptyState()
	s.Projects["invalid time"] = ProjectState{LastChecked: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := SaveState(s); err == nil {
		t.Fatal("invalid JSON time was accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("marshal failure wrote state: %v", err)
	}
}

func TestCoverageResultParsing(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"", 0}, {" \t\n\r\n", 0}, {"one", 1}, {"\n one \n\t\n two\r\n", 2},
	} {
		if got := countLines(tc.input); got != tc.want {
			t.Errorf("countLines(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}
	for _, tc := range []struct {
		input string
		limit int
		want  string
	}{
		{"abc", 3, "abc"}, {"abc", 2, "ab\n…(truncated)"}, {"abc", 0, "\n…(truncated)"}, {"ééé", 2, "éé\n…(truncated)"},
	} {
		if got := capString(tc.input, tc.limit); got != tc.want {
			t.Errorf("capString(%q, %d) = %q, want %q", tc.input, tc.limit, got, tc.want)
		}
	}
}

func TestCoverageRunAllFakeHooks(t *testing.T) {
	isolateLinksState(t)
	dir := t.TempDir()
	scripts := map[string]string{
		"clean.sh":  "#!/bin/sh\ncat marker.txt\n",
		"broken.sh": "#!/bin/sh\nprintf ' first broken\\n\\n'\nprintf 'second broken\\n' >&2\nexit 7\n",
		"empty.sh":  "#!/bin/sh\nexit 1\n",
	}
	for name, content := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("working directory confirmed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := RunAll(context.Background(), nil); got != nil {
		t.Fatalf("empty batch = %+v", got)
	}
	results := RunAll(context.Background(), []ProjectLinks{
		{Name: "z-clean", WorkingDir: dir, Command: "./clean.sh"},
		{Name: "a-broken", WorkingDir: dir, Command: "./broken.sh"},
		{Name: "m-empty", WorkingDir: dir, Command: "./empty.sh"},
	})
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	for i, name := range []string{"a-broken", "m-empty", "z-clean"} {
		if results[i].Project != name || results[i].Error != "" || results[i].CheckedAt.IsZero() || results[i].Duration <= 0 {
			t.Fatalf("result %d = %+v", i, results[i])
		}
	}
	if r := results[0]; r.OK || r.BrokenCount != 2 || r.Output != "first broken\n\nsecond broken" {
		t.Fatalf("broken hook = %+v", r)
	}
	if r := results[1]; r.OK || r.BrokenCount != 0 || r.Output != "" {
		t.Fatalf("empty failure = %+v", r)
	}
	if r := results[2]; !r.OK || r.BrokenCount != 0 || r.Output != "working directory confirmed" {
		t.Fatalf("clean hook = %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := Run(ctx, ProjectLinks{Name: "canceled", WorkingDir: dir, Command: "./clean.sh"})
	if r.OK || r.Error == "" || r.BrokenCount != 0 || r.Output != "" {
		t.Fatalf("canceled hook = %+v", r)
	}
}
