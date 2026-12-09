package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

func fakeSecurity(t *testing.T, body string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "security")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat <<'EOF'\n"+body+"EOF\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := signingSecurityBinary
	signingSecurityBinary = bin
	t.Cleanup(func() { signingSecurityBinary = old })
}

func TestSetupSigningCountsIdentitiesWithoutNames(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-only probe")
	}
	const name = "Developer ID Application: NAME_CANARY (TEAMCANARY)"
	fakeSecurity(t, "  1) 0123456789ABCDEF0123456789ABCDEF01234567 \""+name+"\"\n     1 valid identity found\n")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "signing")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Contains(out, "CANARY") || strings.Contains(out, "0123456789ABCDEF") {
		t.Fatalf("signing inventory leaks an identity: %s", out)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "device.signing" || len(report.Items) != 1 {
		t.Fatalf("report %+v", report)
	}
	item := report.Items[0]
	if item.ID != "device.signing" || item.Kind != "device" || item.State != "ok" || item.Reason != "signing_identity_found" || item.Fix != "" {
		t.Fatalf("item %+v", item)
	}

	// Opposite: no identities is needs_attention with a manual fix, and
	// --check exits 1 for it (the same contract as wrangler signed out).
	fakeSecurity(t, "     0 valid identities found\n")
	code, out, _ = setupFixtureCall(t, "--json", "--check", "--only", "signing")
	if code != 1 || !strings.Contains(out, `"signing_identity_missing"`) || !strings.Contains(out, "Xcode") {
		t.Fatalf("no-identity case: exit %d %s", code, out)
	}
}

// A bare `setup --json` must not run the signing probe: it is opt-in like
// gh, wrangler, notion and linear.
func TestSetupDefaultInventoryDoesNotProbeSigning(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	bin := filepath.Join(t.TempDir(), "security")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := signingSecurityBinary
	signingSecurityBinary = bin
	t.Cleanup(func() { signingSecurityBinary = old })
	_, out, _ := setupFixtureCall(t, "--json", "--check")
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("default setup inventory ran the signing probe")
	}
	if strings.Contains(out, "device.signing") {
		t.Fatalf("default inventory lists signing: %s", out)
	}
}
