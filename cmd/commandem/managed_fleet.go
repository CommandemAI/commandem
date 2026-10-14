package main

// Managed Agents fleet wiring (M3, design-agent-builder.md section 5.2):
// turns a registered `commandem fleet add <name> --kind managed-agents`
// fleet.Node into a managedagents.Client / execsurface.ManagedSurface, and
// holds the small pieces fleet.go, agentq.go, agentkill.go, and runner.go's
// dispatch seam all share -- the credential resolver, the test base-URL
// override, and the per-surface budget default.

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/execsurface"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/managedagents"
	"github.com/CommandemAI/commandem/internal/provider"
)

// managedAgentsBaseURLEnv overrides the Managed Agents API base URL. This is
// the deterministic seam `test/e2e` pins at an httptest server ahead of the
// real https://api.anthropic.com, the same pattern COMMANDEM_CLAUDE_BIN uses
// for the claude binary (internal/claudebin) and COMMANDEM_CLAUDE_BIN-driven
// web_chat tests use for a fake claude: a PATH-only override can't reach a
// subprocess commandem spawns itself, but an env var it reads at Client
// construction time can. Empty uses managedagents.DefaultBaseURL.
const managedAgentsBaseURLEnv = "COMMANDEM_MANAGED_AGENTS_BASE_URL"

// defaultManagedBudgetUSD is the conservative per-session spend cap commandem
// applies when a managed-agents fleet.Node was registered with no
// --max-budget-usd (M3 acceptance criterion: "a REQUIRED budget... default
// from a per-surface max_budget_usd with a conservative default like $2").
const defaultManagedBudgetUSD = 2.0

// providerCredential adapts internal/provider's existing env/keychain
// resolver -- the SAME resolver + Keychain service every other
// `--credential-ref` surface in commandem uses (`commandem provider add`) --
// to managedagents.CredentialSource, so Managed Agents does not grow a
// second credential-reading implementation for the identical reference
// shape (an environment variable name, or "keychain:<item>").
type providerCredential string

// Resolve implements managedagents.CredentialSource.
func (p providerCredential) Resolve(ctx context.Context) (string, error) {
	return provider.Credential(provider.Profile{CredentialRef: string(p)})
}

// managedClientFor builds a managedagents.Client for a registered
// managed-agents fleet.Node. When n.CredentialRef is empty the returned
// Client's Credential is nil, which execsurface.ManagedSurface.configured()
// reads as "registered but not yet credentialed" -- a cheap no-op, never an
// HTTP call (ManagedSurface's own contract, unchanged here).
func managedClientFor(n fleet.Node) *managedagents.Client {
	var cred managedagents.CredentialSource
	if strings.TrimSpace(n.CredentialRef) != "" {
		cred = providerCredential(n.CredentialRef)
	}
	client := managedagents.NewClient(cred)
	if base := strings.TrimSpace(os.Getenv(managedAgentsBaseURLEnv)); base != "" {
		client.BaseURL = base
	}
	return client
}

// managedSurfaceFor wraps a managed-agents fleet.Node as an
// execsurface.ManagedSurface, namespaced under the node's registered name.
func managedSurfaceFor(n fleet.Node) execsurface.ManagedSurface {
	return execsurface.NewManagedSurface(n.Name, managedClientFor(n))
}

// managedBudgetUSDFor resolves the per-session spend cap for a managed-agents
// surface: the surface's own --max-budget-usd when set (> 0), else the
// conservative default. Never zero/unbounded -- CreateSession refuses a
// session with no budget at all (managedagents.ErrBudgetRequired).
func managedBudgetUSDFor(n fleet.Node) float64 {
	if n.MaxBudgetUSD > 0 {
		return n.MaxBudgetUSD
	}
	return defaultManagedBudgetUSD
}

// managedBudgetCentsFor is managedBudgetUSDFor converted to whole cents, the
// unit managedagents.NewUSDBudget takes.
func managedBudgetCentsFor(n fleet.Node) int64 {
	return int64(managedBudgetUSDFor(n)*100 + 0.5)
}

// splitManagedNodes partitions registered fleet nodes into Outpost nodes and
// Managed Agents surfaces, so a caller can keep the existing Outpost HTTP
// path (BaseURL + bearer token) entirely unchanged and only add a parallel
// path for the Kind the Outpost protocol was never meant to carry.
func splitManagedNodes(nodes []fleet.Node) (outpost, managed []fleet.Node) {
	for _, n := range nodes {
		if n.IsManaged() {
			managed = append(managed, n)
		} else {
			outpost = append(outpost, n)
		}
	}
	return outpost, managed
}

// allFleetSurfaces wraps every registered fleet node -- Outpost or Managed --
// as an execsurface.Surface, so a merge call site (queue/attention/activity)
// needs one slice instead of special-casing each kind. Outpost nodes keep
// using execsurface.FromNode (NodeSurface, its existing HTTP-to-node path);
// Managed surfaces use managedSurfaceFor. Order is Outpost-then-Managed,
// which is not load-bearing (MergeRuns/MergeReceipts re-sort).
func allFleetSurfaces(nodes []fleet.Node) []execsurface.Surface {
	outpost, managed := splitManagedNodes(nodes)
	out := make([]execsurface.Surface, 0, len(outpost)+len(managed))
	for _, n := range outpost {
		out = append(out, execsurface.FromNode(n))
	}
	for _, n := range managed {
		out = append(out, managedSurfaceFor(n))
	}
	return out
}

// formatUSD renders a dollar amount the way spawn-line / log disclosures
// elsewhere in commandem do (cost/tokens): two decimal places, no currency
// symbol ambiguity.
func formatUSD(usd float64) string {
	return "$" + strconv.FormatFloat(usd, 'f', 2, 64)
}

// killManagedSession stops a Managed Agents session the way
// design-agent-builder.md section 5.2 "Approve and kill" specifies:
// user.interrupt, THEN archive -- interrupt stops the agent mid-execution
// (events-and-streaming.md), archive ends the session's lifecycle
// (session-operations.md "Deleting a session" discusses DeleteSession
// instead; archive is the one this unit's kill path uses, matching the
// design doc exactly and leaving the session's record/events inspectable
// afterward, unlike delete). Order is the acceptance contract (M3: "kill
// sends interrupt then archive in that order") -- archiving first could
// leave an in-flight tool call running with no way left to stop it.
func killManagedSession(ctx context.Context, n fleet.Node, sessionID string) error {
	client := managedClientFor(n)
	if err := client.Interrupt(ctx, sessionID); err != nil {
		return err
	}
	_, err := client.ArchiveSession(ctx, sessionID)
	return err
}
