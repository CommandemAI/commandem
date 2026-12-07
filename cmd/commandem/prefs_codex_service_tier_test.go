package main

import "testing"

func TestCodexServiceTierPrefSetGetClearAndRefuse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_HOME", "")
	if code, out := execVerb(t, "prefs", "codex_service_tier", "priority"); code != 0 {
		t.Fatalf("set refused: exit=%d output=%q", code, out)
	}
	if code, out := execVerb(t, "prefs", "codex_service_tier"); code != 0 || out != "priority\n" {
		t.Fatalf("get: exit=%d output=%q", code, out)
	}
	if code, _ := execVerb(t, "prefs", "codex_service_tier", "turbo"); code == 0 {
		t.Fatal("an unknown tier must be refused")
	}
	if code, out := execVerb(t, "prefs", "codex_service_tier", "--clear"); code != 0 {
		t.Fatalf("clear refused: exit=%d output=%q", code, out)
	}
	if code, out := execVerb(t, "prefs", "codex_service_tier"); code != 0 || out == "priority\n" {
		t.Fatalf("clear kept the value: exit=%d output=%q", code, out)
	}
}
