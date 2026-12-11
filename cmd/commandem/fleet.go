package main

// `commandem fleet` -- the Mac-side registry of remote Outpost nodes and the
// window into their agent runs (Outpost phase 3). You run `commandem node` ON a
// VPS / home server; you run `commandem fleet add` on your MAC to point at it.
// Once registered, the node's runs fold into `commandem queue` (and thus the
// menubar + iOS, which read the local CLI), and `commandem kill --run
// <node>:<id>` stops one over the node's own web API.
//
//	commandem fleet                       list registered nodes + reachability
//	commandem fleet add <name> <url> --token-file <f> [--slots N]   register a node
//	commandem fleet add <name> <url> --token <tok>      (token inline)
//	commandem fleet rm <name>             unregister a node
//	commandem fleet --json                machine-readable node list
//
// It is READ-ONLY aggregation + a targeted kill-through; it never enqueues work
// to a node (a bigger surface, deliberately out of v1).

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/execsurface"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/tlscert"
)

func cmdFleet(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 || args[0] == "ls" || args[0] == "list" {
		return fleetList(jsonOut)
	}
	switch args[0] {
	case "add":
		return fleetAdd(cmd, args[1:])
	case "rm", "remove":
		return fleetRemove(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown fleet subcommand %q\n", args[0])
		fleetUsage(os.Stderr)
		return 2
	}
}

func fleetUsage(w *os.File) {
	fmt.Fprint(w, `usage: commandem fleet <subcommand>

  commandem fleet [ls]                       list nodes + reachability
  commandem fleet add <name> <url> --token-file <f> [--slots N]   register a remote node
  commandem fleet rm <name>                  unregister a node

A node is a `+"`commandem node`"+` running headless on a box you own; register it
here to see its agent runs in `+"`commandem queue`"+` and stop them with
`+"`commandem kill --run <name>:<id>`"+`.
`)
}

// activeSwarm counts live stamped runs, never the roster's outcome copies.
type activeSwarm struct {
	Surface string `json:"surface"`
	SwarmID string `json:"swarm_id"`
	Name    string `json:"name,omitempty"`
	Workers int    `json:"workers"`
}

func activeSwarmsBySurface(runs []agents.AgentRun, names map[string]string) []activeSwarm {
	type key struct{ surface, id string }
	counts := map[key]int{}
	for _, r := range runs {
		if r.SwarmID == "" {
			continue
		}
		switch r.Phase {
		case agents.Queued, agents.Done, agents.Failed, agents.Killed:
			continue
		}
		surface := r.Node
		if surface == "" {
			surface = "local"
		}
		counts[key{surface, r.SwarmID}]++
	}
	out := make([]activeSwarm, 0, len(counts))
	for k, n := range counts {
		out = append(out, activeSwarm{Surface: k.surface, SwarmID: k.id, Name: names[k.id], Workers: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Surface != out[j].Surface {
			return out[i].Surface < out[j].Surface
		}
		return out[i].SwarmID < out[j].SwarmID
	})
	return out
}

func printActiveSwarms(rows []activeSwarm) {
	if len(rows) == 0 {
		return
	}
	fmt.Println("\nActive squadrons:")
	for _, r := range rows {
		label := r.SwarmID
		if r.Name != "" {
			label = r.Name + " (" + r.SwarmID + ")"
		}
		fmt.Printf("  %s  %s: %d executing worker%s\n", r.Surface, label, r.Workers, plural(r.Workers))
	}
}

func fleetList(jsonOut bool) int {
	nodes, err := fleet.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Outpost nodes and Managed Agents surfaces speak entirely different
	// protocols (a node's own /api/queue vs internal/managedagents), so they
	// are probed separately; the Outpost path below is byte-for-byte the
	// pre-M3 logic. Probe reachability + run counts (offline-tolerant).
	outpostNodes, managedNodes := splitManagedNodes(nodes)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	runs, errs := fleet.FetchRuns(ctx, outpostNodes)
	readiness, _ := fleet.FetchReadiness(ctx, outpostNodes)
	unreachableNames := make([]string, 0, len(errs))
	for name := range errs {
		unreachableNames = append(unreachableNames, name)
	}
	// Reachability health (ConsecutiveFailures / staleness) is an Outpost-
	// node concept: it is persisted per node name and scoped to the
	// FetchRuns/FetchReadiness probe above, which (since M3) only covers
	// outpostNodes. A Managed surface has its own, separately-tracked
	// managedErrs below; folding it into recordFleetReachability/StaleNodes
	// here would incorrectly mark every unprobed Managed node "reachable".
	recordFleetReachability(outpostNodes, unreachableNames)
	staleNodes := fleet.StaleNodes(outpostNodes)
	isStale := make(map[string]bool, len(staleNodes))
	for _, n := range staleNodes {
		isStale[n] = true
	}
	countByNode := map[string]int{}
	for _, r := range runs {
		countByNode[r.Node]++
	}
	// Managed surfaces: reachability + run count come from ManagedSurface.Runs
	// (a free, read-only ListSessions call), the same offline-tolerant
	// discipline as the Outpost probe above, just over a different transport.
	// Probed per-surface (never more than a handful of registered surfaces)
	// so a reachability failure keeps its own message, matching errs' shape
	// for the Outpost path above.
	managedErrs := map[string]error{}
	for _, n := range managedNodes {
		surfaceRuns, err := managedSurfaceFor(n).Runs(ctx)
		if err != nil {
			managedErrs[n.Name] = err
			continue
		}
		countByNode[n.Name] += len(surfaceRuns)
	}

	// Capacity comes from the live run store. Swarm records supply labels only.
	// The section is display-only: an unreadable store costs the section,
	// never the node listing (fleet stays offline-tolerant).
	live := make([]agents.AgentRun, 0)
	if local, err := agents.LoadStore(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: active squadrons unavailable: %v\n", err)
	} else {
		for _, r := range local.ListRuns() {
			if r != nil {
				live = append(live, *r)
			}
		}
	}
	// RemoteRun has no swarm stamp in v1; do not infer membership from kind.
	names := map[string]string{}
	if records, err := swarm.Open().List(); err == nil {
		for _, s := range records {
			names[s.ID] = s.Name
		}
	}
	active := activeSwarmsBySurface(live, names)

	if jsonOut {
		type nodeJSON struct {
			Name      string          `json:"name"`
			Kind      string          `json:"kind,omitempty"` // additive (M3): "" = Outpost node, "managed-agents" = Managed surface
			BaseURL   string          `json:"base_url,omitempty"`
			Slots     int             `json:"slots,omitempty"`
			AddedAt   string          `json:"added_at"`
			Reachable bool            `json:"reachable"`
			Runs      int             `json:"runs"`
			Error     string          `json:"error,omitempty"`
			Readiness fleet.Readiness `json:"readiness"`
			// Stale is true once ConsecutiveFailures reaches
			// fleet.StaleFailureFloor (persisted across calls, not just this
			// one) -- the hint surface for a node worth `commandem fleet rm`.
			Stale bool `json:"stale,omitempty"`
			// Managed-only, additive/omitempty:
			EnvironmentID string  `json:"environment_id,omitempty"`
			AgentID       string  `json:"agent_id,omitempty"`
			MaxBudgetUSD  float64 `json:"max_budget_usd,omitempty"`
		}
		out := struct {
			Nodes        []nodeJSON    `json:"nodes"`
			ActiveSwarms []activeSwarm `json:"active_swarms,omitempty"`
		}{Nodes: []nodeJSON{}, ActiveSwarms: active}
		for _, n := range outpostNodes {
			nj := nodeJSON{
				Name: n.Name, BaseURL: n.BaseURL, Slots: n.Slots,
				AddedAt: n.AddedAt.Format(time.RFC3339),
				Runs:    countByNode[n.Name], Reachable: true,
				Readiness: readiness[n.Name],
				Stale:     isStale[n.Name],
			}
			if nj.Readiness.Status == "" {
				nj.Readiness.Status = fleet.ReadinessUnknown
			}
			if e, bad := errs[n.Name]; bad {
				nj.Reachable = false
				nj.Error = e.Error()
			}
			out.Nodes = append(out.Nodes, nj)
		}
		for _, n := range managedNodes {
			nj := nodeJSON{
				Name: n.Name, Kind: fleet.KindManaged,
				AddedAt: n.AddedAt.Format(time.RFC3339),
				Runs:    countByNode[n.Name], Reachable: true,
				EnvironmentID: n.EnvironmentID, AgentID: n.AgentID,
				MaxBudgetUSD: managedBudgetUSDFor(n),
			}
			if e, bad := managedErrs[n.Name]; bad {
				nj.Reachable = false
				nj.Error = e.Error()
			}
			out.Nodes = append(out.Nodes, nj)
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}

	printActiveSwarms(active)
	if len(nodes) == 0 {
		fmt.Println("commandem: no fleet nodes registered.")
		fmt.Println("  Add an Outpost node:      commandem fleet add <name> <url> --token-file <file>")
		fmt.Println("  (the <url> + token are the node's `commandem node` web address + bearer token)")
		fmt.Println("  Add a Managed surface:    commandem fleet add <name> --kind managed-agents --credential-ref <ref> --environment <id>")
		return 0
	}
	fmt.Printf("Fleet nodes (%d):\n\n", len(nodes))
	for _, n := range outpostNodes {
		if e, bad := errs[n.Name]; bad {
			fmt.Printf("  ✗ %-16s %s\n      unreachable: %v\n", n.Name, n.BaseURL, e)
			if isStale[n.Name] {
				fmt.Printf("      unreachable on %d consecutive pulls -- consider `commandem fleet rm %s`\n",
					fleet.Health(n.Name).ConsecutiveFailures, n.Name)
			}
			continue
		}
		capacity := "slots unknown"
		if n.Slots > 0 {
			capacity = fmt.Sprintf("%d slot%s", n.Slots, plural(n.Slots))
		}
		fmt.Printf("  ● %-16s %s  (%d run%s, %s)\n", n.Name, n.BaseURL,
			countByNode[n.Name], plural(countByNode[n.Name]), capacity)
		rd := readiness[n.Name]
		if rd.Status == "" {
			rd.Status = fleet.ReadinessUnknown
		}
		switch rd.Status {
		case fleet.ReadinessBlocked:
			fmt.Printf("      provider blocked: %s", rd.Reason)
			if rd.Provider != "" {
				fmt.Printf(" (%s)", rd.Provider)
			}
			fmt.Println()
		case fleet.ReadinessReady:
			fmt.Printf("      provider ready")
			if rd.Provider != "" {
				fmt.Printf(" (%s)", rd.Provider)
			}
			fmt.Println()
		default:
			fmt.Println("      provider readiness unknown (no terminal evidence)")
		}
	}
	for _, n := range managedNodes {
		if e, bad := managedErrs[n.Name]; bad {
			fmt.Printf("  ✗ %-16s managed-agents (environment %s)\n      unreachable: %v\n", n.Name, n.EnvironmentID, e)
			continue
		}
		fmt.Printf("  ● %-16s managed-agents  (%d session%s, environment %s, budget %s/session)\n",
			n.Name, countByNode[n.Name], plural(countByNode[n.Name]), n.EnvironmentID, formatUSD(managedBudgetUSDFor(n)))
	}
	fmt.Println("\nTheir runs appear in `commandem queue`; stop one with `commandem kill --run <name>:<id>`.")
	return 0
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func fleetAdd(cmd *cobra.Command, args []string) int {
	kind, _ := cmd.Flags().GetString("kind")
	switch kind {
	case fleet.KindOutpostNode:
		return fleetAddOutpostNode(cmd, args)
	case fleet.KindManaged:
		return fleetAddManaged(cmd, args)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown fleet add --kind %q (want %q or %q).\n", kind, fleet.KindOutpostNode, fleet.KindManaged)
		return 2
	}
}

// fleetAddOutpostNode is the original `fleet add <name> <url> --token-file F`
// path, unchanged (M3 only added the --kind dispatch above it).
func fleetAddOutpostNode(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: fleet add needs <name> <url>.")
		fleetUsage(os.Stderr)
		return 2
	}
	name, rawURL := args[0], args[1]
	tokenFile, _ := cmd.Flags().GetString("token-file")
	token, _ := cmd.Flags().GetString("token")
	slots, _ := cmd.Flags().GetInt("slots")
	pin, _ := cmd.Flags().GetString("pin")
	if pin = strings.TrimSpace(pin); pin != "" {
		if _, err := tlscert.ParsePin(pin); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --pin: %v\n", err)
			return 2
		}
	}
	if slots < 0 {
		fmt.Fprintln(os.Stderr, "commandem: --slots cannot be negative.")
		return 2
	}
	// Re-registering is also the credential-rotation path. Preserve a prior
	// ceiling unless the operator explicitly supplied --slots this time.
	if !cmd.Flags().Changed("slots") {
		if existing, ok := fleet.FindNode(name); ok {
			slots = existing.Slots
		}
	}
	if !cmd.Flags().Changed("pin") {
		if existing, ok := fleet.FindNode(name); ok {
			pin = existing.Pin
		}
	}
	if tokenFile != "" {
		t, err := readControlToken(tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		token = t
	}
	if strings.TrimSpace(token) == "" {
		fmt.Fprintln(os.Stderr, "commandem: fleet add needs the node's bearer token (--token-file <f> or --token <tok>).")
		return 2
	}
	if pin != "" {
		if err := verifyNodePin(rawURL, pin); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --pin: %v\n", err)
			return 1
		}
	}
	if err := fleet.Add(fleet.Node{Name: name, BaseURL: rawURL, Token: token, Slots: slots, Pin: pin}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Verify it's reachable now (a friendly check; a failure is a warning,
	// not a rollback -- the node may just be down at registration time).
	n, _ := fleet.FindNode(name)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_, errs := fleet.FetchRuns(ctx, []fleet.Node{n})
	fmt.Printf("commandem: registered fleet node %q -> %s\n", n.Name, n.BaseURL)
	if e, bad := errs[n.Name]; bad {
		fmt.Fprintf(os.Stderr, "commandem: warning: node not reachable yet: %v\n", e)
	} else {
		fmt.Println("commandem: node is reachable. Its runs will show in `commandem queue`.")
	}
	return 0
}

// fleetAddManaged registers a Managed Agents surface (M3, design-agent-
// builder.md section 5.2): `fleet add <name> --kind managed-agents
// --credential-ref <ref> --environment <id> [--agent-id <id>]
// [--max-budget-usd N]`. Unlike an Outpost node there is no <url> positional
// and no bearer token -- Anthropic's API is reached directly
// (internal/managedagents), authenticated by CredentialRef.
func fleetAddManaged(cmd *cobra.Command, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: fleet add --kind managed-agents needs <name>.")
		fleetUsage(os.Stderr)
		return 2
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: fleet add --kind managed-agents takes only <name> (no <url>; Anthropic's API is reached directly).")
		return 2
	}
	name := args[0]
	credRef, _ := cmd.Flags().GetString("credential-ref")
	envID, _ := cmd.Flags().GetString("environment")
	agentID, _ := cmd.Flags().GetString("agent-id")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	n := fleet.Node{
		Name: name, Kind: fleet.KindManaged,
		CredentialRef: credRef, EnvironmentID: envID, AgentID: agentID,
		MaxBudgetUSD: maxBudget,
	}
	if err := fleet.Add(n); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: registered managed-agents surface %q (environment %s).\n", name, envID)
	// Verify reachability with a free, read-only call (listing sessions
	// spends nothing) -- the same "friendly check, never a rollback" the
	// Outpost path applies; a credential/network problem is reported but the
	// registration stands (it may just need a fixed credential_ref).
	registered, _ := fleet.FindNode(name)
	if registered.AgentID == "" {
		fmt.Println("commandem: surface is not deployed. Create and link its default agent with `commandem agents <project> --export <name> --to managed-agents --deploy --execute`, or link an existing agent with `fleet add --agent-id`. Sessions cannot start until an agent is linked.")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if _, err := managedSurfaceFor(registered).Runs(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: surface not reachable yet: %v\n", err)
		} else {
			fmt.Println("commandem: surface is reachable. Its sessions will show in `commandem queue`.")
		}
	}
	fmt.Printf("commandem: budget default is %s per session (override per surface with --max-budget-usd).\n", formatUSD(managedBudgetUSDFor(registered)))
	return 0
}

func fleetRemove(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: fleet rm needs a <name>.")
		return 2
	}
	ok, err := fleet.Remove(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: no fleet node named %q.\n", args[0])
		return 1
	}
	fmt.Printf("commandem: removed fleet node %q.\n", args[0])
	return 0
}

// remoteRunsForQueue pulls runs from every registered fleet node and converts
// them to in-memory AgentRuns (namespaced id + Node set) ready to fold into the
// local queue. It is the shared merge helper for `commandem queue` and the web
// /api/queue. Returns the runs, a live-activity line per namespaced run id, and
// the names of any UNREACHABLE nodes (for a non-fatal note). With no nodes
// registered it is a cheap no-op (nil, nil, nil).
// fleetAttnItem is an alias onto internal/contract.FleetAttentionItem: one
// remote execution-surface run that needs YOU -- a fleet node's run that
// failed or awaits approval. It's the "attention view" half of the Outpost
// fold-in: the queue already SHOWS remote runs, but a failed/awaiting one
// never raised attention on the Mac. Namespaced run id, so `commandem kill
// --run <run>` targets it. Relocated so the `commandem stream` snapshot
// event's additive "fleet_attention" array has a checked-in schema
// (contract/schema/stream_snapshot.v1.json). See docs/design-api-contract.md.
type fleetAttnItem = contract.FleetAttentionItem

// fleetAttention pulls every registered node's runs (bounded + offline-tolerant,
// a NO-OP when no nodes are registered) and keeps the ones that need you:
// failed, or awaiting your approval. This is what lets a remote surface's work
// enter the ONE attention view, not just the queue. Cheap for the common case
// (no nodes -> remoteRunsForQueue returns nil immediately).
func fleetAttention() []fleetAttnItem {
	fctx, cancel := context.WithTimeout(context.Background(), fleetQueueTimeout)
	defer cancel()
	runs, _, _ := remoteRunsForQueue(fctx)
	return filterFleetAttention(runs)
}

// filterFleetAttention keeps only the runs that need you (failed / awaiting
// approval) and maps them to display items. Pure, so the attention policy is
// unit-tested without any network.
func filterFleetAttention(runs []*agents.AgentRun) []fleetAttnItem {
	var out []fleetAttnItem
	for _, r := range runs {
		if r == nil {
			continue
		}
		var reason string
		switch r.Phase {
		case agents.Failed:
			reason = "failed"
		case agents.AwaitingApproval, agents.Planned:
			reason = "awaiting approval"
		default:
			continue // running/queued/done are not "needs you"
		}
		out = append(out, fleetAttnItem{
			Run: r.RunID, Node: r.Node, Project: r.Project, Task: r.Task,
			Phase: string(r.Phase), Reason: reason, Err: r.Err,
		})
	}
	return out
}

// fleetSurfaces wraps every registered `commandem fleet` node or Managed
// Agents surface as an execsurface.Surface (allFleetSurfaces, M3: an Outpost
// node becomes a NodeSurface exactly as before, a `--kind managed-agents`
// node becomes a ManagedSurface). Empty on an unreadable registry or no
// nodes (so the caller's surface set is just the local host) -- the
// offline/no-op discipline the fold-in has always had.
func fleetSurfaces() []execsurface.Surface {
	nodes, err := fleet.List()
	if err != nil || len(nodes) == 0 {
		return nil
	}
	return allFleetSurfaces(nodes)
}

// remoteRunsForQueue is now a thin adapter over the ExecutionSurface seam
// (internal/execsurface): each registered node is a NodeSurface (or, since
// M3, a ManagedSurface) whose Runs() yields namespaced + control-stripped
// AgentRuns with their live line, merged offline-tolerantly. It reconstructs
// the historical (runs, live-map, unreachable) tuple its four callers
// (queueOnce, fleetAttention, the web /api/queue, the MCP queue tool)
// expect, so the fold-in output stays byte-identical while the node-specific
// adaptation lives behind the interface. No-op (nil,nil,nil) when no
// `commandem fleet` nodes are registered.
func remoteRunsForQueue(ctx context.Context) ([]*agents.AgentRun, map[string]string, []string) {
	nodes, err := fleet.List()
	if err != nil || len(nodes) == 0 {
		return nil, nil, nil
	}
	// allFleetSurfaces (M3) folds in Managed surfaces alongside Outpost
	// nodes; recordFleetReachability (ux-go-a) persists per-node health
	// from the SAME merged unreachable set, so a Managed surface's
	// reachability is tracked too, not just Outpost nodes.
	surfaceRuns, unreachable := execsurface.MergeRuns(ctx, allFleetSurfaces(nodes))
	recordFleetReachability(nodes, unreachable)
	out := make([]*agents.AgentRun, 0, len(surfaceRuns))
	live := map[string]string{}
	for _, r := range surfaceRuns {
		out = append(out, r.AgentRun)
		if r.Live != "" {
			live[r.RunID] = r.Live
		}
	}
	return out, live, unreachable
}

// recordFleetReachability persists this pull's reachability for every
// registered node (internal/fleet's ConsecutiveFailures/LastOKAt), so a
// node's health survives across process invocations -- not just within
// one `--watch` loop. This is the single choke point: remoteRunsForQueue
// is shared by queueOnce, fleetAttention, the web /api/queue, and the MCP
// queue tool (per its own doc comment), so every one of them contributes
// to -- and benefits from -- the SAME persisted record.
func recordFleetReachability(nodes []fleet.Node, unreachable []string) {
	if len(nodes) == 0 {
		return
	}
	down := make(map[string]bool, len(unreachable))
	for _, n := range unreachable {
		down[n] = true
	}
	for _, n := range nodes {
		fleet.RecordReachability(n.Name, !down[n.Name])
	}
}

// stripControl removes control runes from a remote-sourced string (tab becomes
// a space) so a compromised node's /api/queue payload can't inject terminal
// escape sequences (OSC/CSI) into rendered output. The queue fold-in strips via
// the execsurface NodeSurface now; this copy stays for the activity receipt
// fold-in (remoteReceiptEvents), which strips at event-construction time.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// rfc3339OrEmpty formats a time as RFC3339, or "" if it's the zero value.
func rfc3339OrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// fleetWarnWindow bounds how often an UNREACHABLE node re-earns a stderr
// note (fleet.ShouldWarnStderr). Without it, a genuinely dead node (the
// owner's "outpost-rehearsal", 2026-10-14) printed the same "unreachable"
// line on EVERY `commandem queue`/`--watch` tick/status pull forever --
// useful once, pure noise after. One hour is long enough that a human
// reading a terminal session won't see it repeat within a sitting, short
// enough that a node coming back up (or staying down) is still noticed
// same-day.
const fleetWarnWindow = time.Hour

// noteUnreachableNodes prints a non-fatal stderr note (so JSON stdout stays
// clean) for a fleet node that couldn't be reached this tick AND hasn't
// already warned within fleetWarnWindow. A node still inside its window is
// silently skipped -- demoted from "every call" to "once per window" -- but
// its reachability is still recorded (recordFleetReachability, called by
// remoteRunsForQueue before this), so `doctor`/the status banner can still
// name a persistently-dead node even while this function stays quiet.
func noteUnreachableNodes(names []string) {
	if len(names) == 0 {
		return
	}
	var due []string
	for _, n := range names {
		if fleet.ShouldWarnStderr(n, fleetWarnWindow) {
			due = append(due, n)
		}
	}
	if len(due) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "commandem: %d fleet node(s) unreachable: %s "+
		"(their runs are omitted this refresh)\n", len(due), strings.Join(due, ", "))
}

// fleetStaleBannerLine is the pure decision behind `status`'s interactive
// banner (cmdStatus, gated like pressureBanner/workbenchIdleBannerLine
// behind isTerminal(os.Stdout)): empty with no stale nodes, else a one-line
// nudge naming them and the fix. Split out -- rather than inlined Printf
// calls -- so it's unit-testable the same way workbenchIdleBannerLine is,
// without needing a real terminal.
func fleetStaleBannerLine(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"Fleet node(s) unreachable on repeated pulls: %s (`commandem fleet rm <name>` to clean up)",
		strings.Join(names, ", "))
}

// verifyNodePin handshakes with the node and checks that the key it presents
// has the pin. Nothing is sent but the TLS handshake: no token, no request.
// An unreachable node cannot confirm the pin, so it is refused too.
func verifyNodePin(rawURL, pin string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("a pin applies only to an https:// node URL")
	}
	cfg, err := tlscert.ClientConfig(pin)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(d, "tcp", net.JoinHostPort(u.Hostname(), port), cfg)
	if err != nil {
		if errors.Is(err, tlscert.ErrPinMismatch) {
			return fmt.Errorf("the node at %s presents a different certificate than this pin; check the pin printed by `commandem pair` on the node", rawURL)
		}
		return fmt.Errorf("could not verify the pin against %s: %v (the node must be reachable to register a pin)", rawURL, err)
	}
	return conn.Close()
}
