package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestParsePromoteSpec(t *testing.T) {
	a, b, err := parsePromoteSpec("staging->production")
	if err != nil || a != "staging" || b != "production" {
		t.Errorf("parsePromoteSpec(staging->production) = (%q,%q,%v)", a, b, err)
	}
	for _, bad := range []string{"staging", "staging->", "->production", "a->b->c", "same->same"} {
		if _, _, err := parsePromoteSpec(bad); err == nil {
			t.Errorf("parsePromoteSpec(%q): expected an error, got nil", bad)
		}
	}
}

func TestResolvePromoteWindow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Environment's own promote_window wins.
	env := registry.Environment{Name: "staging", PromoteWindow: "48h"}
	got, err := resolvePromoteWindow(env)
	if err != nil || got != 48*time.Hour {
		t.Errorf("env promote_window: got (%v, %v), want 48h", got, err)
	}

	// Empty falls back to the built-in default (no pref set).
	got, err = resolvePromoteWindow(registry.Environment{Name: "staging"})
	if err != nil || got != 24*time.Hour {
		t.Errorf("default: got (%v, %v), want 24h", got, err)
	}

	// An invalid env promote_window is a real error (a typo'd manifest
	// value should be loud, not silently ignored).
	if _, err := resolvePromoteWindow(registry.Environment{PromoteWindow: "garbage"}); err == nil {
		t.Error("expected an error for an invalid promote_window")
	}
}

func TestLatestSuccessfulReceipt(t *testing.T) {
	receipts := []deployReceipt{
		{Environment: "staging", OK: false, Version: "v1"},
		{Environment: "staging", OK: true, Version: "v2"},
		{Environment: "production", OK: true, Version: "v9"},
		{Environment: "staging", OK: true, Version: "v3"},
	}
	got := latestSuccessfulReceipt(receipts)
	if got == nil || got.Version != "v3" {
		t.Errorf("latestSuccessfulReceipt = %#v, want v3 (the last OK one)", got)
	}
	if got := latestSuccessfulReceipt(nil); got != nil {
		t.Errorf("latestSuccessfulReceipt(nil) = %#v, want nil", got)
	}
}
