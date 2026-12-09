package main

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

// signingSecurityBinary is the macOS `security` tool. Absolute on purpose (no
// PATH lookup); tests point it at a fake.
var signingSecurityBinary = "/usr/bin/security"

// collectSetupSigningInventory is admitted only by exact --only signing
// (roadmap 778 G9). It counts valid code-signing identities in the Keychain
// and reports nothing that names one: no certificate name, team or hash.
func collectSetupSigningInventory(ctx context.Context) setupstate.InventoryReport {
	at := time.Now().UTC()
	const probeLabel = "security find-identity -v -p codesigning"
	report := func(state, reason, fix string) setupstate.InventoryReport {
		return setupstate.InventoryReport{
			SchemaVersion:  setupstate.InventorySchemaVersion,
			InventoryScope: "device.signing",
			OmittedKinds:   []string{"agent", "api", "local", "forge", "infra", "permission"},
			Items: []setupstate.AgentItem{{
				ID: "device.signing", Kind: "device", Vendor: "signing", Profile: "",
				State: state, Reason: reason, BillingKind: "unknown", Posture: "unknown",
				Evidence: setupstate.ItemEvidence{Probe: probeLabel, Free: true, CheckedAt: at, LastRealUseState: "unknown"},
				Fix:      fix,
			}},
		}
	}
	if runtime.GOOS != "darwin" {
		return report("not_configured", "signing_not_macos", "")
	}
	if info, err := os.Stat(signingSecurityBinary); err != nil || info.IsDir() {
		return report("unknown", "signing_probe_unavailable", "")
	}
	result := (setupstate.SigningProbeRunner{Binary: signingSecurityBinary, Env: []string{}}).Probe(ctx)
	fix := ""
	if result.State == "needs_attention" {
		fix = "add an Apple Development or Developer ID certificate in Xcode > Settings > Accounts (needed only to sign builds yourself)"
	}
	return report(result.State, result.Reason, fix)
}
