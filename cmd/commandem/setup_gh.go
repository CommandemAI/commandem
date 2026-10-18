package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

// collectSetupGHInventory is admitted only by exact --only gh. It deliberately
// does not enumerate agent registries, receipts, or other infrastructure. The
// native environment selects gh's configuration; it is not a named profile.
func collectSetupGHInventory(ctx context.Context) setupstate.InventoryReport {
	binary, _ := exec.LookPath("gh")
	result := (setupstate.GHProbeRunner{Binary: binary, Env: os.Environ()}).Probe(ctx)
	return setupGHInventoryReport(result, time.Now().UTC())
}

func setupGHInventoryReport(result setupstate.GHStatusEvidence, at time.Time) setupstate.InventoryReport {
	expected := "unknown"
	switch result.Reason {
	case "gh_active_status_success":
		expected = "ok"
	case "gh_no_configured_hosts":
		expected = "needs_setup"
	case "gh_active_status_error", "gh_active_status_timeout", "gh_status_invalid", "gh_probe_unavailable", "gh_probe_failed", "gh_probe_cancelled", "gh_probe_timeout":
	default:
		result = setupstate.GHStatusEvidence{State: "unknown", Reason: "gh_status_invalid"}
	}
	if result.State != expected {
		result = setupstate.GHStatusEvidence{State: "unknown", Reason: "gh_status_invalid"}
	}
	return setupstate.InventoryReport{SchemaVersion: setupstate.InventorySchemaVersion, InventoryScope: "forge.github",
		OmittedKinds: []string{"agent", "api", "local", "infra", "device", "permission"},
		Items: []setupstate.AgentItem{{ID: "forge.github", Kind: "forge", Vendor: "github", Profile: "", State: result.State, Reason: result.Reason, BillingKind: "unknown", Posture: "unknown",
			Evidence: setupstate.ItemEvidence{Probe: "gh auth status --json hosts --active", Free: true, CheckedAt: at, LastRealUseState: "unknown"}}}}
}

func setupGHInventoryText(report setupstate.InventoryReport) string {
	var b strings.Builder
	b.WriteString("GitHub setup inventory (active known-host entries; other forges and setup kinds not checked)\n")
	for _, item := range report.Items {
		fmt.Fprintf(&b, "%s: %s (%s; billing %s)\n", item.ID, item.State, item.Reason, item.BillingKind)
	}
	return b.String()
}
