package i18n

import "testing"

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
