package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func TestAntigravitySuccessfulCatalogWarningKeepsProviderDetailsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake Antigravity CLI")
	}
	const private = "fixture-private-provider-warning"
	const catalog = "synthetic-high\tSynthetic Model\n"
	fakeAntigravityModelCatalog(t, catalog, private+"\n", "0")
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	for _, jsonOut := range []bool{false, true} {
		code, out, diagnostic := runAntigravityModelCatalog(t, jsonOut)
		if code != 0 || strings.Contains(out, private) || strings.Contains(diagnostic, private) {
			t.Error("successful catalog exposed private stderr or changed exit status")
		}
		if !strings.Contains(diagnostic, "Antigravity reported a model catalog warning") {
			t.Error("successful catalog dropped the warning")
		}
		if jsonOut {
			var wire antigravityModelCatalog
			if json.Unmarshal([]byte(out), &wire) != nil || wire.CatalogStatus != "available" ||
				len(wire.Models) != 1 || wire.Models[0] != "synthetic-high" {
				t.Error("successful JSON catalog lost its existing fields")
			}
		} else if out != catalog {
			t.Error("successful plain catalog changed")
		}
	}
}

func TestAntigravityManagedHomeErrorKeepsPathPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses the overlay before checking the home path")
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	const private = "fixture-private-managed-home"
	home := filepath.Join(t.TempDir(), private)
	if err := os.WriteFile(home, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := agentaccount.Profile{Name: "fixture", Home: home, Managed: true}

	code, out, diagnostic := runModelAgentWithAccount(t, profile)
	if code != 1 || out != "" || strings.Contains(diagnostic, private) {
		t.Error("failed managed home setup exposed the path or changed CLI status")
	}
	if !strings.Contains(diagnostic, "Check the account setup") {
		t.Error("failed managed home setup omitted recovery guidance")
	}

	report, detail, ok := antigravityAccountReport(t.Context(), home, profile.Name)
	if ok || report != nil || strings.Contains(detail, private) {
		t.Error("account probe exposed the managed home path or changed result")
	}
	if !strings.Contains(detail, "Check the account setup") {
		t.Error("account probe omitted setup recovery guidance")
	}
}
