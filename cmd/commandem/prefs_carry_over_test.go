package main

import "testing"

// carry_over_mode and carry_over_limit drive cross-account chat carry-over
// (mission m-ee802714): defaults read back, valid values persist, invalid ones
// are refused without writing, and --clear restores the default.
func TestPrefsCarryOverModeAndLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_HOME", "")
	if code, out := execVerb(t, "prefs", "carry_over_mode"); code != 0 || out != "carry_over\n" {
		t.Fatalf("default mode: %d %q", code, out)
	}
	if code, out := execVerb(t, "prefs", "carry_over_limit"); code != 0 || out != "3000\n" {
		t.Fatalf("default limit: %d %q", code, out)
	}
	if code, _ := execVerb(t, "prefs", "carry_over_mode", "digest"); code != 0 {
		t.Fatal("set digest refused")
	}
	if code, out := execVerb(t, "prefs", "carry_over_mode"); code != 0 || out != "digest\n" {
		t.Fatalf("mode after set: %d %q", code, out)
	}
	if code, _ := execVerb(t, "prefs", "carry_over_mode", "everything"); code == 0 {
		t.Fatal("an unknown mode must be refused")
	}
	if code, out := execVerb(t, "prefs", "carry_over_mode"); out != "digest\n" || code != 0 {
		t.Fatalf("a refused value must not write: %q", out)
	}
	for _, bad := range []string{"0", "-5", "many"} {
		if code, _ := execVerb(t, "prefs", "carry_over_limit", bad); code == 0 {
			t.Fatalf("limit %q must be refused", bad)
		}
	}
	if code, _ := execVerb(t, "prefs", "carry_over_limit", "500"); code != 0 {
		t.Fatal("set limit refused")
	}
	if code, out := execVerb(t, "prefs", "carry_over_limit"); code != 0 || out != "500\n" {
		t.Fatalf("limit after set: %d %q", code, out)
	}
	if code, _ := execVerb(t, "prefs", "carry_over_limit", "--clear"); code != 0 {
		t.Fatal("clear refused")
	}
	if code, out := execVerb(t, "prefs", "carry_over_limit"); out != "3000\n" || code != 0 {
		t.Fatalf("limit after clear: %q", out)
	}
}
