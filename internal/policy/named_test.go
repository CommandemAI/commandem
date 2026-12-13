package policy

import (
	"strings"
	"testing"
)

func TestNamedEntryName(t *testing.T) {
	for in, want := range map[string]string{
		"critical-rm": "critical-rm", " Critical-RM ": "critical-rm", "Bash(critical-rm:*)": "critical-rm",
		"approval:wipe": "approval:wipe", "approval:policy-files": "approval:policy-files",
		"approval:gate-config": "approval:gate-config", "protected-paths": "protected-paths",
		"ssh": "", "approval": "", "Bash(git push:*)": "", "approval:other": "",
	} {
		if got := NamedEntryName(in); got != want {
			t.Errorf("NamedEntryName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNamedLiftsGlobalOnlyAndExact(t *testing.T) {
	eff := effective(Policy{UnsafeAllow: []string{"critical-rm", "approval:policy-files"}}, Policy{UnsafeAllow: []string{"approval:wipe", "protected-paths"}})
	if !eff.NamedLifted("critical-rm") || !eff.NamedLifted("approval:policy-files") {
		t.Fatalf("global lifts missing: %+v", eff.NamedLifts)
	}
	for _, name := range []string{"approval:wipe", "protected-paths", "approval:gate-config"} {
		if eff.NamedLifted(name) {
			t.Errorf("%s counted as lifted", name)
		}
	}
	refused := map[string]string{}
	for _, r := range eff.RefusedLifts {
		refused[r.Entry] = r.Source
	}
	if refused["approval:wipe"] != "project" || refused["protected-paths"] != "project" {
		t.Fatalf("repository lifts not refused by entry name: %+v", eff.RefusedLifts)
	}
	// Lifts are not mixed into the prefix-matched Lifts list or the deny wall.
	for _, l := range eff.Lifts {
		if NamedEntryName(l.Entry) != "" {
			t.Errorf("named entry leaked into Lifts: %+v", l)
		}
	}
	for _, d := range eff.DenyEntries() {
		if NamedEntryName(d) != "" {
			t.Errorf("named entry leaked into the deny wall: %q", d)
		}
	}
}

func TestNamedDisclosure(t *testing.T) {
	eff := effective(Policy{UnsafeAllow: []string{"approval:wipe", "critical-rm"}}, Policy{})
	text := strings.Join(eff.DisclosureLines(), "\n")
	if !strings.Contains(text, "policy: approval lifted: agents may wipe the home folder") {
		t.Errorf("approval lift line missing:\n%s", text)
	}
	if !strings.Contains(text, `policy: floor lifted: "critical-rm" is PERMITTED by unsafe_allow (global policy)`) {
		t.Errorf("floor lift line missing:\n%s", text)
	}
}

// A global named lift that the session pin refused (the file changed after
// authorization) must stay refused: honored, it would let an agent write a
// lift mid-session and have it count.
func TestPinRefusedGlobalNamedLiftIsNotHonored(t *testing.T) {
	eff := effective(Policy{refusedUnsafeAllow: []string{"approval:wipe", "critical-rm"}}, Policy{})
	for _, n := range []string{"approval:wipe", "critical-rm"} {
		if eff.NamedLifted(n) {
			t.Errorf("pin-refused lift of %s was honored", n)
		}
	}
	refused := map[string]string{}
	for _, r := range eff.RefusedLifts {
		refused[r.Entry] = r.Source
	}
	if refused["approval:wipe"] != "global" || refused["critical-rm"] != "global" {
		t.Fatalf("refused lifts not reported by entry name: %+v", eff.RefusedLifts)
	}
	if text := strings.Join(eff.DisclosureLines(), "\n"); !strings.Contains(text, "IGNORED") {
		t.Errorf("refusal not disclosed:\n%s", text)
	}
}

func TestNestedAgentFloorLiftedByExactName(t *testing.T) {
	chat := effective(Policy{UnsafeAllow: []string{"Bash(commandem chat:*)"}}, Policy{})
	none := effective(Policy{}, Policy{})
	for cmd, want := range map[string]string{
		"commandem chat -h":               "allow",
		"commandem autopilot -h":          "deny",
		"commandem ask x":                 "deny",
		"commandem chat switch-account x": "allow",
	} {
		if got, _ := chat.Test(cmd); got != want {
			t.Errorf("chat lifted: %q = %s, want %s", cmd, got, want)
		}
	}
	for _, cmd := range []string{"commandem chat -h", "commandem autopilot -h", "commandem ask x"} {
		if got, _ := none.Test(cmd); got != "deny" {
			t.Errorf("no lift: %q = %s, want deny", cmd, got)
		}
	}
	if got, _ := none.Test("commandem chat switch-account x"); got != "allow" {
		t.Errorf("no lift: switch-account = %s, want allow", got)
	}
	text := strings.Join(chat.DisclosureLines(), "\n")
	if !strings.Contains(text, `policy: floor lifted: "Bash(commandem chat:*)" is PERMITTED by unsafe_allow (global policy)`) {
		t.Errorf("lift not disclosed:\n%s", text)
	}
	// A repository cannot lift it.
	proj := effective(Policy{}, Policy{UnsafeAllow: []string{"Bash(commandem chat:*)"}})
	if got, _ := proj.Test("commandem chat -h"); got != "deny" {
		t.Errorf("project lift took effect: %s", got)
	}
	// Broader or neighboring strings do not lift anything.
	wide := effective(Policy{UnsafeAllow: []string{"Bash(commandem:*)", "Bash(commandem chat -h:*)"}}, Policy{})
	for _, cmd := range []string{"commandem ask x", "commandem autopilot -h"} {
		if got, _ := wide.Test(cmd); got != "deny" {
			t.Errorf("broad entry lifted %q", cmd)
		}
	}
}
