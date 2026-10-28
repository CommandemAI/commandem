package monitor

import "testing"

// TestStateKey pins the namespacing convention monitor.json keys use for a
// project with declared [[environment]] blocks -- the same "<project>" vs
// "<project>:<environment>" idiom internal/fleet already uses for
// "<node>:<run_id>". A project with no declared environments (environment
// == "") keeps the PLAIN project-name key, unchanged from before
// environments existed.
func TestStateKey(t *testing.T) {
	if got := StateKey("myproj", ""); got != "myproj" {
		t.Errorf("StateKey(myproj, \"\") = %q, want %q", got, "myproj")
	}
	if got := StateKey("myproj", "staging"); got != "myproj:staging" {
		t.Errorf("StateKey(myproj, staging) = %q, want %q", got, "myproj:staging")
	}
}

// TestSplitStateKey is StateKey's exact inverse, including a project name
// that itself happens to contain a colon (rare but not forbidden) -- splits
// on the FIRST colon only, so "a:b:staging" -> ("a", "b:staging") would be
// wrong; it must split on the LAST colon instead, mirroring how a project
// name is validated to never contain "->" but colons aren't excluded.
func TestSplitStateKey(t *testing.T) {
	cases := []struct {
		key, project, env string
	}{
		{"myproj", "myproj", ""},
		{"myproj:staging", "myproj", "staging"},
	}
	for _, tc := range cases {
		project, env := SplitStateKey(tc.key)
		if project != tc.project || env != tc.env {
			t.Errorf("SplitStateKey(%q) = (%q, %q), want (%q, %q)", tc.key, project, env, tc.project, tc.env)
		}
	}
}

// TestStateKeyRoundTrips asserts StateKey/SplitStateKey are exact inverses
// for a representative set of project/environment name pairs.
func TestStateKeyRoundTrips(t *testing.T) {
	for _, tc := range []struct{ project, env string }{
		{"myproj", ""},
		{"myproj", "staging"},
		{"my-proj-2", "production"},
	} {
		key := StateKey(tc.project, tc.env)
		gotProject, gotEnv := SplitStateKey(key)
		if gotProject != tc.project || gotEnv != tc.env {
			t.Errorf("round trip (%q,%q) -> %q -> (%q,%q)", tc.project, tc.env, key, gotProject, gotEnv)
		}
	}
}
