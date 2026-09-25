package main

// Plan capacity joins only measured or explicitly configured signals. A row
// may deliberately omit used_pct/total when the underlying execution surface
// does not publish a slot ceiling; "reachable with unknown slots" is more
// useful and safer than presenting an invented green zero.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/sysmon"
)

type planResourceCapacity struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	State   string   `json:"state"`
	Detail  string   `json:"detail"`
	Used    *int     `json:"used,omitempty"`
	Total   *int     `json:"total,omitempty"`
	UsedPct *float64 `json:"used_pct,omitempty"`
	Source  string   `json:"source"`
}

func readPlanResourceCapacity(ctx context.Context) ([]planResourceCapacity, error) {
	rows := []planResourceCapacity{planConcurrencyCapacity(), planLocalCapacity(ctx)}

	nodes, err := fleet.List()
	if err != nil {
		return rows, fmt.Errorf("registered Outposts: %w", err)
	}
	if len(nodes) == 0 {
		rows = append(rows, planResourceCapacity{
			ID: "remote:none", Kind: "remote", Name: "Outposts", State: "unknown",
			Detail: "None registered", Source: "No remote execution surfaces are configured.",
		})
		rows = append(rows, planHumanCapacity())
		return rows, nil
	}

	runs, unreachable := fleet.FetchRuns(ctx, nodes)
	activeByNode := map[string]int{}
	for _, run := range runs {
		if planRunUsesCompute(run.Phase) {
			activeByNode[run.Node]++
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	for _, node := range nodes {
		rows = append(rows, planRemoteCapacity(node, activeByNode[node.Name], unreachable[node.Name]))
	}
	rows = append(rows, planHumanCapacity())
	return rows, nil
}

func planRemoteCapacity(node fleet.Node, active int, fetchErr error) planResourceCapacity {
	row := planResourceCapacity{
		ID: "remote:" + node.Name, Kind: "remote", Name: node.Name,
		State: "available", Detail: fmt.Sprintf("%d active · slots unknown", active),
		Source: "Outpost queue is reachable; this node does not report a compute or worker ceiling.",
	}
	if node.Slots > 0 {
		row.Used = intPointer(active)
		row.Total = intPointer(node.Slots)
		row.UsedPct = floatPointer(math.Min(100, float64(active)/float64(node.Slots)*100))
		row.Detail = fmt.Sprintf("%d active · %d configured slots", active, node.Slots)
		row.Source = "Active work comes from the reachable Outpost queue; the worker ceiling was explicitly configured at fleet registration."
		if active >= node.Slots {
			row.State = "busy"
		}
	}
	if fetchErr != nil {
		row.State = "offline"
		row.Detail = "Unreachable"
		row.Source = fetchErr.Error()
	}
	return row
}

func planConcurrencyCapacity() planResourceCapacity {
	current := agents.ReadConcurrencySnapshot()
	queued := 0
	if store, err := agents.LoadStore(); err == nil {
		for _, run := range store.ListRuns() {
			if run.Phase == agents.Queued {
				queued++
			}
		}
	}
	row := planResourceCapacity{
		ID: "concurrency:agents", Kind: "concurrency", Name: "Agent slots",
		State: "available", Detail: fmt.Sprintf("%d active · %d queued", current.Active, queued),
		Used:   intPointer(current.Active),
		Source: "Active is the enforced live agent-lock ledger; queued is the durable run store.",
	}
	if current.Limit == nil {
		row.Detail += " · no global cap"
		return row
	}
	row.Total = current.Limit
	used := float64(current.Active) / float64(max(1, *current.Limit)) * 100
	row.UsedPct = floatPointer(math.Min(100, used))
	if current.Active >= *current.Limit {
		row.State = "busy"
	}
	return row
}

func planLocalCapacity(ctx context.Context) planResourceCapacity {
	machine := sysmon.Read(0)
	pressure := math.Max(machine.LoadPerCore*100, machine.MemUsedPct)
	row := planResourceCapacity{
		ID: "local:host", Kind: "local", Name: "This Mac", State: "available",
		Detail:  fmt.Sprintf("%d cores", machine.Cores),
		UsedPct: floatPointer(math.Min(100, pressure)),
		Source: fmt.Sprintf("Measured from 1-minute host load (%.2f/core) and physical-memory pressure (%.0f%%).",
			machine.LoadPerCore, machine.MemUsedPct),
	}
	if machine.Saturated || machine.MemUsedPct >= 90 {
		row.State = "busy"
	}
	if endpoint, models, found := llm.DiscoverLocal(ctx); found {
		server := llm.LocalServerName(endpoint)
		if server == "" {
			server = "local server"
		}
		row.Detail += fmt.Sprintf(" · %d %s model%s", len(models), server, plural(len(models)))
		row.Source += " Local model inventory came from the server's bounded /models endpoint."
	} else {
		row.Detail += " · no local model server"
	}
	return row
}

func planHumanCapacity() planResourceCapacity {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return planResourceCapacity{
			ID: "human:availability", Kind: "human", Name: "Human time", State: "unknown",
			Detail: "Settings unavailable", Source: "Could not read the configured weekly human-hours budget: " + err.Error(),
		}
	}
	if prefs.PlanHumanHoursWeek > 0 {
		return planResourceCapacity{
			ID: "human:availability", Kind: "human", Name: "Human time", State: "available",
			Detail: fmt.Sprintf("%d h available this week", prefs.PlanHumanHoursWeek),
			Source: "Owner-configured weekly budget from settings.toml; Commandem does not infer calendar availability or claim scheduled utilization.",
		}
	}
	return planResourceCapacity{
		ID: "human:availability", Kind: "human", Name: "Human time", State: "unknown",
		Detail: "Not configured",
		Source: "Commandem has no calendar or weekly-hours source, so human availability is unknown rather than zero.",
	}
}

func planRunUsesCompute(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case string(agents.Running), string(agents.Planning), string(agents.Executing):
		return true
	default:
		return false
	}
}

func intPointer(value int) *int           { return &value }
func floatPointer(value float64) *float64 { return &value }
