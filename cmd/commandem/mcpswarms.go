package main

// commandem_swarms: the read-only MCP view of swarms (swarms S11). It reuses
// the `swarm ls` / `swarm report` derivation (swarmListRowFor,
// swarmReadReport), so an MCP client sees the same status and verdict as the
// CLI. MCP doctrine holds: there is no action argument and no code path here
// that writes a swarm record, so nothing may launch, stop, kill, steer or
// merge a swarm over MCP. Goals, tasks, synthesis and outcome text are
// agent- or user-written, so they are redacted, bounded and labelled as data
// (mcpsanitize.go).

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/swarm"
)

const (
	// mcpSwarmsDefaultLimit / mcpSwarmsMaxLimit bound the list view.
	mcpSwarmsDefaultLimit = 20
	mcpSwarmsMaxLimit     = 50
	// mcpSwarmMaxWorkers / mcpSwarmMaxEvents / mcpSwarmMaxItems bound one
	// swarm's summary (a roster may hold 256 workers and 500 events).
	mcpSwarmMaxWorkers = 64
	mcpSwarmMaxEvents  = 50
	mcpSwarmMaxItems   = 100
	// mcpSwarmMaxSynthesisBytes caps the integrator's synthesis.
	mcpSwarmMaxSynthesisBytes = 8 * 1024
)

func mcpSwarmsToolDefinition() mcpToolDef {
	return mcpToolDef{
		Name:        "commandem_swarms",
		Description: "Read-only swarm summaries. With no `swarm`, lists recent swarms (id, name, origin, derived status, verdict, worker counts, goal). With `swarm` (an id or unique name), returns that swarm's report summary: totals, workers with their outcome, items, synthesis and the newest events. Cannot launch, stop, kill or steer a swarm. Equivalent to `commandem swarm ls --json` / `commandem swarm report --json`.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"swarm": map[string]any{
					"type":        "string",
					"description": "Optional swarm id or unique name to show one swarm's report summary.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": fmt.Sprintf("List view only: maximum swarms to return, newest first (default %d, max %d).", mcpSwarmsDefaultLimit, mcpSwarmsMaxLimit),
				},
			},
		},
	}
}

func mcpToolSwarms(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Swarm string `json:"swarm"`
		Limit int    `json:"limit"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid arguments: %v", err))
		}
	}
	var payload map[string]any
	if ref := strings.TrimSpace(args.Swarm); ref != "" {
		_, r, err := swarmReadReport(ref)
		if err != nil {
			return mcpErrorResult(fmt.Sprintf("swarm: %v", err))
		}
		payload = map[string]any{"swarm": mcpSwarmReport(r)}
	} else {
		limit := args.Limit
		if limit <= 0 {
			limit = mcpSwarmsDefaultLimit
		}
		if limit > mcpSwarmsMaxLimit {
			limit = mcpSwarmsMaxLimit
		}
		records, err := swarm.Open().List()
		if err != nil {
			return mcpErrorResult(fmt.Sprintf("list swarms: %v", err))
		}
		total := len(records)
		if len(records) > limit {
			records = records[:limit]
		}
		_, runs, receipts, err := swarmReadEvidence()
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		rows := make([]swarmListRow, 0, len(records))
		for _, s := range records {
			row := swarmListRowFor(s, runs, receipts)
			row.Name = mcpSanitizeLine(row.Name)
			// row.Goal was cut before any redaction, so a token straddling
			// the cut would leak half-masked: redact the FULL goal, then cut.
			row.Goal = mcpSanitizeLine(swarmGoalCut(secrets.Apply(s.Goal)))
			rows = append(rows, row)
		}
		payload = map[string]any{"swarms": rows, "count": len(rows), "total": total}
	}
	payload["content_notice"] = mcpUntrustedNotice
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal swarms: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpSwarmsResource is the commandem://swarms resource: the bounded,
// redacted swarm list (the same shape the commandem_swarms tool returns
// with no `swarm` argument). Decodes the tool's own result rather than
// re-deriving it (mcpSkillsResource's pattern in mcp.go), so the resource
// can never drift from the tool's redaction/caps.
func mcpSwarmsResource() any {
	res := mcpToolSwarms(nil)
	if res.IsError {
		return map[string]any{"error": mcpResultText(res)}
	}
	var m any
	if err := json.Unmarshal([]byte(mcpResultText(res)), &m); err != nil {
		return map[string]any{"error": err.Error()}
	}
	return m
}

// mcpSwarmReport bounds and redacts a report for an MCP client. Truncated
// slices are named in the counts so a client never mistakes a cut for the
// whole swarm.
func mcpSwarmReport(r swarm.Report) map[string]any {
	r.Name = mcpSanitizeLine(r.Name)
	r.Goal = mcpSanitizeLine(r.Goal)
	r.Synthesis = mcpSanitizeBlock(r.Synthesis, mcpSwarmMaxSynthesisBytes)
	for i := range r.Notes {
		r.Notes[i] = mcpSanitizeLine(r.Notes[i])
	}
	workersTotal, eventsTotal, itemsTotal := len(r.Workers), len(r.Events), len(r.Items)
	if len(r.Workers) > mcpSwarmMaxWorkers {
		r.Workers = r.Workers[:mcpSwarmMaxWorkers]
	}
	for i := range r.Workers {
		w := &r.Workers[i]
		w.Worker.Outcome = nil // the embedded Outcome already carries the chosen result
		w.Task = mcpSanitizeLine(w.Task)
		w.Verify = mcpSanitizeLine(w.Verify)
		w.Reason = mcpSanitizeLine(w.Reason)
		w.Err = mcpSanitizeLine(w.Err)
		w.GradeDetail = mcpSanitizeLine(w.GradeDetail)
		w.DiffStat = mcpSanitizeLine(w.DiffStat)
	}
	if len(r.Items) > mcpSwarmMaxItems {
		r.Items = r.Items[:mcpSwarmMaxItems]
	}
	for i := range r.Items {
		r.Items[i] = mcpSanitizeLine(r.Items[i])
	}
	if len(r.Events) > mcpSwarmMaxEvents {
		r.Events = r.Events[len(r.Events)-mcpSwarmMaxEvents:] // newest
	}
	for i := range r.Events {
		r.Events[i].Detail = mcpSanitizeLine(r.Events[i].Detail)
	}
	return map[string]any{
		"report":        r,
		"workers_total": workersTotal,
		"events_total":  eventsTotal,
		"items_total":   itemsTotal,
	}
}
