package main

// Managed Agents fleet wiring (M3, design-agent-builder.md section 5.2):
// turns a registered `commandem fleet add <name> --kind managed-agents`
// fleet.Node into a managedagents.Client / execsurface.ManagedSurface, and
// holds the small pieces fleet.go, agentq.go, agentkill.go, and runner.go's
// dispatch seam all share -- the credential resolver, the test base-URL
// override, and the per-surface budget default.

import (
	"context"
	"encoding/json"
	"fmt"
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

// approveManagedSession answers a Managed Agents session parked at
// idle/requires_action -- the design's "Approve and kill" (section 5.2):
// "The owner's approve sends user.tool_confirmation. This is never
// automatic: an unattended loop never answers a hosted confirmation." (the
// caller, cmdApprove in verbs.go, is what enforces the never-automatic
// half via agentDefSelfGateRefused; this function only does the network
// call once a human invocation already cleared that gate).
//
// It reads event-derived stop_reason.event_ids and verifies each referenced
// tool/MCP event has evaluated_permission=ask before sending anything. These
// are the blocking tool-call
// event ids events-and-streaming.md's "Respond to confirmation requests"
// names -- and answers every one of them in a SINGLE POST
// /v1/sessions/{id}/events request ("You can send several confirmations in
// a single events request"), never one request per call. allow=false sends
// result:"deny", with denyMessage carried as the deny_message field
// (empty is fine; the API treats it as optional) so the agent's own tool
// result can explain why, per the same doc section.
func approveManagedSession(ctx context.Context, n fleet.Node, sessionID string, allow bool, denyMessage string) error {
	client := managedClientFor(n)
	sess, err := client.GetSessionState(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("read session: %w", err)
	}
	stop := "none"
	if sess.StopReason != nil {
		stop = sess.StopReason.Type
	}
	if sess.Status != managedagents.SessionStatusIdle || stop != managedagents.StopReasonRequiresAction {
		return fmt.Errorf("session %s is not awaiting a tool confirmation (status=%s stop_reason=%s)", sessionID, sess.Status, stop)
	}
	if len(sess.StopReason.EventIDs) == 0 {
		return fmt.Errorf("session %s has no pending tool-confirmation event ids", sessionID)
	}
	// requires_action also covers custom-tool calls. Validate every referenced
	// event before sending anything; custom results are not confirmations.
	pending := make(map[string]bool, len(sess.StopReason.EventIDs))
	for _, id := range sess.StopReason.EventIDs {
		if strings.TrimSpace(id) == "" || pending[id] {
			return fmt.Errorf("session %s has blank or duplicate pending tool-confirmation event ids", sessionID)
		}
		pending[id] = true
	}
	history, err := client.ListEvents(ctx, sessionID, managedagents.ListEventsOptions{Types: []string{
		"agent.tool_use", "agent.mcp_tool_use", "agent.custom_tool_use",
	}})
	if err != nil {
		return fmt.Errorf("read pending tool events: %w", err)
	}
	confirmed := make(map[string]bool, len(pending))
	for _, event := range history {
		if !pending[event.ID] {
			continue
		}
		if confirmed[event.ID] {
			return fmt.Errorf("session %s has ambiguous pending tool-confirmation event ids", sessionID)
		}
		if event.Type != "agent.tool_use" && event.Type != "agent.mcp_tool_use" {
			return fmt.Errorf("session %s has a pending event that needs a custom tool result, not a tool confirmation", sessionID)
		}
		var permission struct {
			EvaluatedPermission string `json:"evaluated_permission"`
		}
		if err := json.Unmarshal(event.Raw, &permission); err != nil || permission.EvaluatedPermission != "ask" {
			return fmt.Errorf("session %s has a pending tool event without an ask confirmation", sessionID)
		}
		confirmed[event.ID] = true
	}
	for id := range pending {
		if !confirmed[id] {
			return fmt.Errorf("session %s has a pending tool-confirmation event missing from event history", sessionID)
		}
	}
	result := "allow"
	if !allow {
		result = "deny"
	}
	events := make([]map[string]any, 0, len(sess.StopReason.EventIDs))
	for _, id := range sess.StopReason.EventIDs {
		ev := map[string]any{"type": managedagents.EventTypeUserToolConfirm, "tool_use_id": id, "result": result}
		if !allow && denyMessage != "" {
			ev["deny_message"] = denyMessage
		}
		events = append(events, ev)
	}
	return client.SendEvents(ctx, sessionID, events)
}

// resolveSingleManagedSurface is the deploy-target resolver `agents
// --deploy --execute` uses (agentsdef.go's cmdAgentsDeploy): it requires
// EXACTLY ONE registered `--kind managed-agents` fleet surface, refusing
// outright when none or more than one is registered rather than guessing.
// See cmdAgentsDeploy's own doc comment for why this scope limit was
// chosen (the assigned CLI shape has no flag slot left to name a target
// surface inline the way design-agent-builder.md section 5.2's own
// "--deploy <slug> --to anthropic" shape does).
func resolveSingleManagedSurface() (*fleet.Node, int) {
	nodes, err := fleet.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: list fleet surfaces: %v\n", err)
		return nil, 1
	}
	_, managed := splitManagedNodes(nodes)
	switch len(managed) {
	case 0:
		fmt.Fprintln(os.Stderr, "commandem: no Managed Agents fleet surface registered; `commandem fleet add <name> --kind managed-agents --credential-ref <ref>` first.")
		return nil, 1
	case 1:
		return &managed[0], 0
	default:
		names := make([]string, len(managed))
		for i, n := range managed {
			names[i] = n.Name
		}
		fmt.Fprintf(os.Stderr, "commandem: more than one Managed Agents surface is registered (%s); `agents --deploy` cannot disambiguate yet -- `fleet rm` the ones you don't mean to deploy to.\n", strings.Join(names, ", "))
		return nil, 1
	}
}

// deployManagedAgent sends the originated wire object (agentdef.
// OriginateManaged's output, a POST /v1/agents request body) through the
// typed managedagents.CreateAgent -- rather than a second raw-JSON POST
// path -- so agent creation always goes through the one place this
// package's credential resolution and base-URL override live.
func deployManagedAgent(ctx context.Context, n fleet.Node, object map[string]any) (*managedagents.Agent, error) {
	client := managedClientFor(n)
	p := managedagents.CreateAgentParams{Metadata: map[string]string{}}
	p.Name, _ = object["name"].(string)
	p.Model = object["model"]
	p.System, _ = object["system"].(string)
	p.Description, _ = object["description"].(string)
	if tools, ok := object["tools"].([]any); ok {
		p.Tools = tools
	}
	if servers, ok := object["mcp_servers"].([]any); ok {
		p.MCPServers = servers
	}
	p.Multiagent = object["multiagent"]
	if md, ok := object["metadata"].(map[string]any); ok {
		for k, v := range md {
			if s, ok := v.(string); ok {
				p.Metadata[k] = s
			}
		}
	}
	if len(p.Metadata) == 0 {
		p.Metadata = nil
	}
	return client.CreateAgent(ctx, p)
}
