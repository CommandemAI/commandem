package main

// Plan capacity joins only measured or explicitly configured signals. A row
// may deliberately omit used_pct/total when the underlying execution surface
// does not publish a slot ceiling; "reachable with unknown slots" is more
// useful and safer than presenting an invented green zero.

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/lanecapacity"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/sysmon"
	"github.com/CommandemAI/commandem/internal/vmowner"
	"github.com/spf13/cobra"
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

// cmdCapacity reports a passive snapshot. It never starts a provider probe or
// changes an allocation. A later caller must still acquire its own resources.
func cmdCapacity(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: capacity takes no positional arguments")
		return 2
	}
	now := time.Now()
	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: preferences: %v\n", err)
		return 1
	}
	root := support.InspectionPath()
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
	defer cancel()
	rows := lanecapacity.UsageRows(now, loadClaudeRealUsageForAccount)
	diskPath, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	report := lanecapacity.Read(ctx, root, diskPath, prefs.BuildSlots, prefs.WorkbenchPoolSize, rows, now)
	report.VMs, err = planCapacityVMs(ctx, root)
	if err != nil {
		report.Unavailable = append(report.Unavailable, "VM inventory: "+err.Error())
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"capacity": report})
	}
	fmt.Printf("Capacity %s. %s\n", report.Verdict, report.Reason)
	fmt.Printf("Build slots %d free of %d, %d builds running\n", report.FreeBuildSlots, report.BuildSlots, len(report.RunningBuilds))
	for _, b := range report.RunningBuilds {
		fmt.Printf("  %s slot %d: %s (pid %d)\n", b.Lane, b.Slot, b.Label, b.PID)
	}
	if report.LoadPerCore != nil {
		fmt.Printf("Load %.2f per core\n", *report.LoadPerCore)
	}
	if report.FreeDiskBytes != nil {
		fmt.Printf("Disk %.1f GiB available\n", float64(*report.FreeDiskBytes)/(1<<30))
	}
	fmt.Printf("Build lane cap %d: %s\n", report.BuildLaneCap, report.BuildLanesVerdict)
	fmt.Printf("VM headroom %s. %s\n", report.VMHeadroomVerdict, report.VMHeadroomReason)
	for _, p := range report.Workbenches {
		fmt.Printf("%s %s workbenches: %d free (%d existing, %d reusable, cap %d)\n", p.Project, p.Provider, p.Free, p.Existing, p.Reusable, p.Cap)
	}
	for _, v := range report.VMs {
		detail := ""
		if v.Label != "" {
			detail = " (" + v.Label + ")"
		}
		fmt.Printf("VM %s: owner %s%s\n", v.VM, v.Owner, detail)
	}
	fmt.Printf("Open squadrons %d\n", len(report.OpenSquadrons))
	for _, sq := range report.OpenSquadrons {
		fmt.Printf("  %s: %s\n", sq.Project, sq.Title)
	}
	for _, a := range report.Accounts {
		used := "not reported"
		if a.UsedPct != nil {
			used = fmt.Sprintf("%.0f%%", *a.UsedPct)
		}
		fmt.Printf("%s/%s weekly %s: %s. %s\n", a.Provider, a.Account, used, a.Verdict, a.Reason)
		short := "not reported"
		if a.FiveHourUsedPct != nil {
			short = fmt.Sprintf("%.0f%%", *a.FiveHourUsedPct)
		}
		if a.FiveHourStatus == "not_applicable" {
			short = "not applicable"
		}
		live := "not reported"
		if a.LiveLanes != nil {
			live = fmt.Sprint(*a.LiveLanes)
		}
		fmt.Printf("  Five-hour %s: %s. %s\n", short, a.FiveHourStatus, a.FiveHourReason)
		fmt.Printf("  Live chat lanes %s (%s); native helper count is not reported.\n", live, a.LiveLaneCoverage)

	}
	for _, why := range report.Unavailable {
		fmt.Printf("Unavailable %s\n", why)
	}
	return 0
}

// Keep a failed inventory distinct from a successful empty listing. VM disk
// headroom is a separate measurement and does not establish VM discovery.
func planCapacityVMs(ctx context.Context, root string) ([]vmowner.VM, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	running, err := vmowner.RunningVMsContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("tart list: %w", err)
	}
	return vmowner.Report(root, running, vmowner.ProcStart), nil
}
