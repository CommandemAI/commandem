package i18n

import (
	"strings"
	"testing"
)

func TestPrimarySubtag(t *testing.T) {
	cases := map[string]string{
		"es_ES.UTF-8": "es",
		"en-US":       "en",
		"de_DE@euro":  "de",
		"FR":          "fr",
		"zh_Hans_CN":  "zh",
		"":            "",
		"  pt_BR  ":   "pt",
	}
	for in, want := range cases {
		if got := primarySubtag(in); got != want {
			t.Errorf("primarySubtag(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFallbackChain(t *testing.T) {
	// English is byte-identical to the original literal.
	SetLocale("en")
	if got := T("status.muted", "1 acked"); got != "Muted: 1 acked" {
		t.Errorf("en: %q", got)
	}
	// A supported locale translates.
	SetLocale("es")
	if got := T("status.active_header", 3); got != "Activo (3):" {
		t.Errorf("es: %q", got)
	}
	// A key missing in the locale falls back to English (not blank).
	// (Every seeded key has es, so simulate via an unknown key below.)
	if got := T("does.not.exist"); got != "does.not.exist" {
		t.Errorf("missing key should surface itself, got %q", got)
	}
	// An unsupported locale falls back to English entirely.
	SetLocale("xx")
	if Locale() != "en" {
		t.Errorf("unsupported locale should resolve to en, got %q", Locale())
	}
	if got := T("status.active_header", 3); got != "Active (3):" {
		t.Errorf("fallback to en: %q", got)
	}
	SetLocale("en") // reset for other tests
}

func TestPlural(t *testing.T) {
	SetLocale("es")
	if got := Plural(1, "status.acked", 1); got != "1 confirmado" {
		t.Errorf("es singular: %q", got)
	}
	if got := Plural(3, "status.acked", 3); got != "3 confirmados" {
		t.Errorf("es plural: %q", got)
	}
	// English uses one form for both.
	SetLocale("en")
	if got := Plural(1, "status.snoozed", 1); got != "1 snoozed" {
		t.Errorf("en singular: %q", got)
	}
	if got := Plural(5, "status.snoozed", 5); got != "5 snoozed" {
		t.Errorf("en plural: %q", got)
	}
}

// TestAgentVerbKeys covers the agent-runtime catch-up keys (enqueue/design/
// conduct/kill): English stays byte-identical to the literals each replaced
// (the e2e suite pins substrings of them), and the seeded locales resolve.
func TestAgentVerbKeys(t *testing.T) {
	SetLocale("en")
	enCases := map[string]string{
		T("agent.enqueued", "fix the bug", "alpha", "plan", "r1"): "commandem: queued fix the bug for alpha (mode plan, run r1).",
		T("agent.enqueued_hint"):                                  "commandem: inspect with `commandem queue`; nothing runs until `commandem runner`.",
		T("design.staged", "alpha", "plan", "r1"):                 "commandem: staged the design task for alpha (mode plan, run r1).",
		T("conduct.dispatching", 3, 2):                            "commandem: conducting 3 project(s) (fan-out 2)...",
		T("kill.fleet_worker", "r1"):                              "commandem: r1 is a fleet worker; marked killed, stops at its next turn boundary.",
		T("confirm.proceed"):                                      "Proceed? [y/N] ",
	}
	for got, want := range enCases {
		if got != want {
			t.Errorf("en: %q, want %q", got, want)
		}
	}

	// The seeded locales translate (spot checks; full coverage is the
	// every-key sweep below).
	SetLocale("es")
	if got := T("confirm.proceed"); got != "¿Continuar? [y/N] " {
		t.Errorf("es confirm.proceed: %q", got)
	}
	if got := T("conduct.dispatching", 3, 2); got == "commandem: conducting 3 project(s) (fan-out 2)..." {
		t.Error("es conduct.dispatching did not translate")
	}
	SetLocale("de")
	if got := T("kill.fleet_worker", "r1"); !strings.Contains(got, "r1") {
		t.Errorf("de kill.fleet_worker lost the run id: %q", got)
	}
	SetLocale("en") // reset for other tests
}

// TestNewKeysCarryAllSeededLocales keeps the catch-up keys honest: each new
// key ships es + de alongside the mandatory en.
func TestNewKeysCarryAllSeededLocales(t *testing.T) {
	keys := []string{
		"agent.enqueued", "agent.enqueued_hint", "agent.enqueued_for", "agent.enqueued_summary",
		"design.staged", "design.staged_hint",
		"conduct.plan_header", "conduct.dispatching",
		"conduct.confirm_1", "conduct.confirm_2", "conduct.confirm_3",
		"confirm.proceed", "kill.fleet_worker",
	}
	for _, k := range keys {
		m, ok := messages[k]
		if !ok {
			t.Errorf("key %q missing from the catalog", k)
			continue
		}
		for _, loc := range []string{"en", "es", "de"} {
			if m[loc] == "" {
				t.Errorf("key %q has no %q template", k, loc)
			}
		}
	}
}

func TestEnglishTemplatesExistForEveryKey(t *testing.T) {
	// The fallback contract: every key MUST have an English template.
	for key, m := range messages {
		if m[DefaultLocale] == "" {
			t.Errorf("key %q has no %q template (breaks the fallback chain)", key, DefaultLocale)
		}
	}
}

func TestAvailableAndLocales(t *testing.T) {
	if !Available("en") || !Available("es") || !Available("de") {
		t.Error("en/es/de should all be available")
	}
	if Available("xx") {
		t.Error("xx should not be available")
	}
	locs := Locales()
	if len(locs) == 0 || locs[0] != "en" {
		t.Errorf("Locales() should start with en, got %v", locs)
	}
}
