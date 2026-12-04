package usagefleet

import (
	"strings"
	"testing"
	"time"
)

func TestFleetOrdersAntigravityBeforeLegacyGemini(t *testing.T) {
	rows := Fold(Inputs{Now: time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC)})
	agyIdx, gemIdx := -1, -1
	var gemSource string
	for i, r := range rows {
		if r.Provider == "antigravity" && agyIdx == -1 {
			agyIdx = i
		}
		if r.Provider == "gemini" && gemIdx == -1 {
			gemIdx = i
			gemSource = r.Source
		}
	}
	if agyIdx == -1 || gemIdx == -1 {
		t.Fatalf("expected both antigravity (%d) and gemini (%d) rows", agyIdx, gemIdx)
	}
	if agyIdx >= gemIdx {
		t.Fatalf("expected antigravity (%d) before gemini (%d)", agyIdx, gemIdx)
	}
	if !strings.Contains(strings.ToLower(gemSource), "legacy") || !strings.Contains(gemSource, "Antigravity") {
		t.Fatalf("expected gemini row source to explain legacy/Antigravity status, got %q", gemSource)
	}
}
