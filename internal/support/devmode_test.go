package support

import "testing"

func TestDevModeRule(t *testing.T) {
	yes := func() bool { return true }
	no := func() bool { return false }
	cases := []struct {
		name string
		env  string
		pref func() bool
		want bool
	}{
		{"off by default", "", no, false},
		{"env on", "1", no, true},
		{"pref on", "", yes, true},
		{"env other value is not on", "true", no, false},
		{"env 0 does not override pref", "0", yes, true},
	}
	for _, c := range cases {
		if got := devModeResolve(c.env, c.pref); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestDevModeOffWithPrivateHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DevEnv, "")
	if DevMode() {
		t.Fatal("dev mode must be off with no env and no pref")
	}
	t.Setenv(DevEnv, "1")
	if !DevMode() {
		t.Fatal("COMMANDEM_DEV=1 must turn dev mode on")
	}
}
