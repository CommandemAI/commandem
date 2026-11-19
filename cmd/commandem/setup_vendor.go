package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/managedagents"
	"github.com/CommandemAI/commandem/internal/setupstate"
)

// Credential-ref defaults for the two vendors that have no configurable ref
// of their own yet: each already has exactly one documented environment
// variable (sync notion's LoadConfig, cmd/commandem/linear.go's
// resolveLinearAPIKey), so that name IS this probe's credential-ref,
// resolved through the one shared mechanism internal/managedagents and
// internal/provider both already use (an environment variable name, or
// "keychain:<item>"). Neither probe reads a config file; only the named
// environment variable counts as "configured" for this read-only probe.
const notionCredentialRef = "COMMANDEM_NOTION_TOKEN"
const linearCredentialRef = "COMMANDEM_LINEAR_API_KEY"

// notionBaseURL / linearBaseURL default to the real vendor APIs (empty
// string makes each ProbeRunner fall back to its own real default).
// Tests reassign these to an httptest.Server, mirroring
// internal/sync/notion's own apiBase test seam; production code never
// reassigns them.
var notionBaseURL = ""
var linearBaseURL = ""

// resolveVendorCredential resolves ref via the shared credential-ref
// mechanism (internal/managedagents.ParseCredentialRef). No keychain reader
// is wired yet -- both default refs above are bare environment variable
// names, so a "keychain:" ref would fail fast at Resolve with a clear
// error rather than silently returning nothing. The resolved value is
// returned to the caller only to hand it straight to a probe's
// Authorization header; it is never logged.
func resolveVendorCredential(ctx context.Context, ref string) (string, bool) {
	source, err := managedagents.ParseCredentialRef(ref, nil)
	if err != nil {
		return "", false
	}
	value, err := source.Resolve(ctx)
	if err != nil || value == "" {
		return "", false
	}
	return value, true
}

// setupVendorInventoryReport builds the one-item "infra" report shape
// shared by wrangler/notion/linear, mirroring setup_gh.go's
// setupGHInventoryReport for the forge kind. kind is always "infra" today;
// vendor/id/probe/fix vary per caller.
func setupVendorInventoryReport(id, vendor, state, reason, probe, fix string, at time.Time) setupstate.InventoryReport {
	return setupstate.InventoryReport{
		SchemaVersion:  setupstate.InventorySchemaVersion,
		InventoryScope: "infra." + vendor,
		OmittedKinds:   []string{"agent", "api", "local", "forge", "device", "permission"},
		Items: []setupstate.AgentItem{{
			ID: id, Kind: "infra", Vendor: vendor, Profile: "",
			State: state, Reason: reason, BillingKind: "unknown", Posture: "unknown",
			Evidence: setupstate.ItemEvidence{Probe: probe, Free: true, CheckedAt: at, LastRealUseState: "unknown"},
			Fix:      fix,
		}},
	}
}

// collectSetupWranglerInventory is admitted only by exact --only wrangler.
// A missing wrangler binary never spawns a process (not_configured, no
// probe); `wrangler whoami --json` never triggers an interactive login --
// it only reads the stored session (see setupstate.ParseWranglerWhoami's
// doc comment for the verified contract, including the signed-out case).
func collectSetupWranglerInventory(ctx context.Context) setupstate.InventoryReport {
	at := time.Now().UTC()
	const probeLabel = "wrangler whoami --json"
	binary, _ := exec.LookPath("wrangler")
	if binary == "" {
		return setupVendorInventoryReport("infra.wrangler", "wrangler", "not_configured", "wrangler_not_installed", probeLabel,
			"install wrangler (npm install -g wrangler), then run `wrangler login`", at)
	}
	result := (setupstate.WranglerProbeRunner{Binary: binary, Env: os.Environ()}).Probe(ctx)
	fix := ""
	if result.State == "needs_attention" {
		fix = "wrangler login"
	}
	return setupVendorInventoryReport("infra.wrangler", "wrangler", result.State, result.Reason, probeLabel, fix, at)
}

// collectSetupNotionInventory is admitted only by exact --only notion. With
// no COMMANDEM_NOTION_TOKEN configured this makes no network call at all.
func collectSetupNotionInventory(ctx context.Context) setupstate.InventoryReport {
	at := time.Now().UTC()
	const probeLabel = "GET /v1/users/me"
	token, ok := resolveVendorCredential(ctx, notionCredentialRef)
	if !ok {
		return setupVendorInventoryReport("infra.notion", "notion", "not_configured", "notion_token_not_configured", probeLabel,
			"set "+notionCredentialRef+" to a Notion integration token", at)
	}
	result := (setupstate.NotionProbeRunner{BaseURL: notionBaseURL, Token: token}).Probe(ctx)
	fix := ""
	if result.State == "needs_attention" {
		fix = "the configured " + notionCredentialRef + " was rejected; generate a new Notion integration token"
	}
	return setupVendorInventoryReport("infra.notion", "notion", result.State, result.Reason, probeLabel, fix, at)
}

// collectSetupLinearInventory is admitted only by exact --only linear. With
// no COMMANDEM_LINEAR_API_KEY configured this makes no network call at all.
func collectSetupLinearInventory(ctx context.Context) setupstate.InventoryReport {
	at := time.Now().UTC()
	const probeLabel = "POST /graphql (viewer)"
	key, ok := resolveVendorCredential(ctx, linearCredentialRef)
	if !ok {
		return setupVendorInventoryReport("infra.linear", "linear", "not_configured", "linear_api_key_not_configured", probeLabel,
			"set "+linearCredentialRef+" to a Linear personal API key", at)
	}
	result := (setupstate.LinearProbeRunner{BaseURL: linearBaseURL, APIKey: key}).Probe(ctx)
	fix := ""
	if result.State == "needs_attention" {
		fix = "the configured " + linearCredentialRef + " was rejected; generate a new Linear API key"
	}
	return setupVendorInventoryReport("infra.linear", "linear", result.State, result.Reason, probeLabel, fix, at)
}

func setupVendorInventoryText(vendor string, report setupstate.InventoryReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s setup inventory (other infra, forges and setup kinds not checked)\n", strings.ToUpper(vendor[:1])+vendor[1:])
	for _, item := range report.Items {
		fmt.Fprintf(&b, "%s: %s (%s; billing %s)\n", item.ID, item.State, item.Reason, item.BillingKind)
		if item.Fix != "" {
			fmt.Fprintf(&b, "  Suggested manual action: %s\n", item.Fix)
		}
	}
	return b.String()
}
