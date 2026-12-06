package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
)

// mcpTerminalToolDefinitions are the two read-only smart-terminal tools. There
// are no MCP write tools: an MCP caller cannot be tied to a lane, and typing
// into a terminal goes through the CLI's staged, owner-approved request.
func mcpTerminalToolDefinitions() []mcpToolDef {
	project := map[string]any{"type": "string", "description": "Project name or unique prefix."}
	return []mcpToolDef{
		{
			Name:        "commandem_terminal_list",
			Description: "Lists a project's terminal tabs (id, state, origin, label, and whether the owner shares the tab with agents). Equivalent to `commandem terminal ls --json`.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"project": project},
				"required":   []string{"project"},
			},
		},
		{
			Name:        "commandem_terminal_read",
			Description: "Reads the recent output of a terminal tab the owner has shared with agents. Secrets are masked, output is capped (400 lines, 64 KiB), and every read is logged. Unshared tabs are refused. Equivalent to `commandem terminal read --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": project,
					"tab":     map[string]any{"type": "string", "description": "Terminal id from commandem_terminal_list."},
					"lines":   map[string]any{"type": "integer", "description": "How many trailing lines to return (default 200, max 400)."},
				},
				"required": []string{"project", "tab"},
			},
		},
	}
}

func mcpTerminalResolve(project string) (name, root string, restricted bool, errRes *mcpToolResult) {
	if runtime.GOOS != "darwin" {
		r := mcpErrorResult("persistent terminal holders require macOS screen")
		return "", "", false, &r
	}
	if project == "" {
		r := mcpErrorResult("project is required")
		return "", "", false, &r
	}
	cfg, err := mcpAllowlistResolveProject(activeMCPAllowlist, project)
	if err != nil || cfg == nil {
		r := mcpErrorResult(fmt.Sprintf("could not resolve project %q", project))
		return "", "", false, &r
	}
	return cfg.Name, cfg.WorkingDir, terminalRestricted(cfg), nil
}

func mcpToolTerminalList(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
	}
	if len(rawArgs) > 0 && json.Unmarshal(rawArgs, &args) != nil {
		return mcpErrorResult("invalid terminal list arguments")
	}
	name, root, _, bad := mcpTerminalResolve(args.Project)
	if bad != nil {
		return *bad
	}
	rows, err := terminalRows(name, root)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("terminal: %v", err))
	}
	// Listings are not logged (see terminalLs): they would evict read receipts.
	b, _ := json.MarshalIndent(map[string]any{"terminals": rows}, "", "  ")
	return mcpTextResult(string(b))
}

func mcpToolTerminalRead(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
		Tab     string `json:"tab"`
		Lines   int    `json:"lines"`
	}
	if len(rawArgs) > 0 && json.Unmarshal(rawArgs, &args) != nil {
		return mcpErrorResult("invalid terminal read arguments")
	}
	name, root, restricted, bad := mcpTerminalResolve(args.Project)
	if bad != nil {
		return *bad
	}
	if !terminalTabRe.MatchString(args.Tab) {
		return mcpErrorResult("tab must be a terminal id from commandem_terminal_list")
	}
	agent, lane := terminalRequesterEnv()
	ctx, cancel := context.WithTimeout(ctx, mcpTerminalReadBudget(llm.LoadAvg1(), runtime.NumCPU()))
	defer cancel()
	res, err := termshare.Read(ctx, holderSource{terminals.Default(), name, root}, termshare.ReadRequest{
		Project: name, Tab: args.Tab, Lines: args.Lines, Via: "mcp", Agent: agent, Lane: lane,
		Unattended: os.Getenv("COMMANDEM_AGENT_RUN") == "1",
		Plugin:     os.Getenv("COMMANDEM_PLUGIN") == "1",
		Restricted: restricted,
	})
	if err != nil {
		return mcpErrorResult("terminal read " + err.Error())
	}
	return mcpTextResult(terminalReadJSON(res))
}

// mcpTerminalReadBudget is how long one terminal read may take: 15 s on an
// idle machine, growing with the 1-minute load per core up to 8x. A fixed 15 s
// timed out under load (2026-12-04, two lanes) while the same read alone took
// well under a second. An unknown CPU count counts as one.
func mcpTerminalReadBudget(load1 float64, cpus int) time.Duration {
	const base = 15 * time.Second
	if cpus < 1 {
		cpus = 1
	}
	f := load1 / float64(cpus)
	if f < 1 {
		f = 1
	}
	if f > 8 {
		f = 8
	}
	return time.Duration(f * float64(base))
}
