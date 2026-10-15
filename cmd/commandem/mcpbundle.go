package main

// Mission 836: `commandem mcp add <project> --bundle <name>` -- named starter
// GROUPS of already-verified catalog presets, so a common setup ("the usual
// web-dev MCP servers") is one command instead of N. Dry-run (preview) by
// default; `--apply` writes. Deliberately narrow: a bundle attaches only its
// ZERO-CONFIG members (no --bearer/--header/--env multiplexing across
// different vendors' different credentials in one invocation -- "data" needs
// a DIFFERENT token for Supabase than for Sentry, so guessing which --bearer
// belongs to which member would be silently wrong). A member that needs
// credentials is reported as skipped with the exact per-server command to
// run next, never silently dropped and never guessed at.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/project"
)

// mcpBundle is one named starter group: an ordered list of catalog preset
// names (mcpCatalogLookup). Every member is a REAL, already-verified preset
// -- a bundle invents no new server, it only groups existing ones.
type mcpBundle struct {
	Name        string
	Description string
	Members     []string
}

// mcpBundles are the starter groups. web-app favors read-only-by-construction
// members (github-readonly, not github) per the Mission's "read-only variants
// by default" instruction; data's two members both need their own vendor
// token, so neither is zero-config -- see mcpBundleAuthNote.
var mcpBundles = []mcpBundle{
	{
		Name:        "web-app",
		Description: "Browser automation + perf/debugging + read-only GitHub.",
		Members:     []string{"playwright", "chrome-devtools", "github-readonly"},
	},
	{
		Name:        "data",
		Description: "Database (read-only) + error tracking.",
		Members:     []string{"supabase", "sentry"},
	},
}

func mcpBundleLookup(name string) *mcpBundle {
	for i := range mcpBundles {
		if strings.EqualFold(mcpBundles[i].Name, name) {
			return &mcpBundles[i]
		}
	}
	return nil
}

func mcpBundleNames() string {
	names := make([]string, len(mcpBundles))
	for i, b := range mcpBundles {
		names[i] = b.Name
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// mcpBundleAuthRequirement names what a catalog entry needs before `mcp add`
// can wire it, matching the e.authRequirement() categories mcpcatalog.go
// already computes for --json (never duplicated, just phrased for a human
// skip reason here).
func mcpBundleAuthRequirement(e *mcpCatalogEntry) string {
	var need []string
	if e.NeedsToken {
		need = append(need, "a token (--bearer/--header)")
	}
	if len(e.EnvVars) > 0 {
		need = append(need, "env vars ("+strings.Join(e.EnvVars, ", ")+")")
	}
	if e.requiresHost() {
		need = append(need, "a --host")
	}
	return strings.Join(need, " and ")
}

// mcpBundleMemberResult is one bundle member's outcome -- the --json shape
// and the basis for the text report.
type mcpBundleMemberResult struct {
	Name    string                 `json:"name"`
	Applied bool                   `json:"applied"` // true = write was attempted this run (wrote or already-existed)
	Wrote   bool                   `json:"wrote"`
	Skipped string                 `json:"skipped,omitempty"`
	Summary string                 `json:"summary,omitempty"`
	Results []mcpBundleAgentResult `json:"results,omitempty"`
}

// The preview path is resolved without calling a writer. A result's scope is
// explicit because Codex's native MCP config is global, unlike the other two.
type mcpBundleAgentResult struct {
	Agent   string `json:"agent"`
	Path    string `json:"path,omitempty"`
	Scope   string `json:"scope"`
	Preview bool   `json:"preview,omitempty"`
	Wrote   bool   `json:"wrote"`
	Skipped string `json:"skipped,omitempty"`
}

func mcpBundleAgentTarget(agent, workDir string) mcpBundleAgentResult {
	r := mcpBundleAgentResult{Agent: agent, Scope: "project"}
	switch agent {
	case mcpAgentClaude:
		r.Path = mcpPath(workDir)
	case mcpAgentGemini:
		r.Path = geminiSettingsPath(workDir)
	case mcpAgentCodex:
		r.Scope = "global"
		var err error
		r.Path, err = codexConfigPath()
		if err != nil {
			r.Skipped = err.Error()
		}
	default:
		r.Skipped = "unrecognized agent"
	}
	return r
}

// cmdMCPBundle handles the already-validated agent selection from cmdMCPAttach.
// The envelope's applied field retains its old meaning: --apply was requested,
// not that every member/target succeeded. Per-target outcomes disclose partial
// writes, and no cross-agent atomicity is promised.
func cmdMCPBundle(cmd *cobra.Command, p *project.Project, bundleName string, agents []string, jsonOut, force bool) int {
	b := mcpBundleLookup(bundleName)
	if b == nil {
		fmt.Fprintf(os.Stderr, "commandem: no MCP bundle named %q (available: %s).\n", bundleName, mcpBundleNames())
		return 2
	}
	apply, _ := cmd.Flags().GetBool("apply")
	followupAgent := ""
	if len(agents) > 1 {
		followupAgent = " --agent all"
	} else if len(agents) == 1 && agents[0] != mcpAgentClaude {
		followupAgent = " --agent " + agents[0]
	}

	var results []mcpBundleMemberResult
	for _, name := range b.Members {
		e := mcpCatalogLookup(name)
		if e == nil {
			results = append(results, mcpBundleMemberResult{Name: name, Skipped: "preset not found in the catalog (internal error)"})
			continue
		}
		if e.NeedsToken || len(e.EnvVars) > 0 || e.requiresHost() {
			results = append(results, mcpBundleMemberResult{
				Name: name,
				Skipped: fmt.Sprintf("needs %s -- add it individually: commandem mcp add %s %s%s ...",
					mcpBundleAuthRequirement(e), p.Name, name, followupAgent),
			})
			continue
		}
		spec := mcpSpecFor(e.target(), nil, nil)
		member := mcpBundleMemberResult{Name: name, Summary: mcpSummary(spec)}
		var skips []string
		for _, agent := range agents {
			r := mcpBundleAgentTarget(agent, p.WorkingDir)
			if !apply {
				r.Preview = true
			} else if r.Skipped == "" {
				written := mcpWriteForAgent(agent, p.WorkingDir, name, spec, force)
				r.Path, r.Wrote, r.Skipped = written.Path, written.Wrote, written.Skipped
			}
			member.Results = append(member.Results, r)
			member.Wrote = member.Wrote || r.Wrote
			member.Applied = member.Applied || r.Wrote || (apply && r.Skipped == mcpAlreadyWiredReason)
			if r.Skipped != "" {
				skips = append(skips, r.Skipped)
			}
		}
		// Retain legacy member fields for existing consumers. Detailed results
		// are authoritative for mixed success and failure across selected agents.
		if !member.Wrote && len(skips) > 0 {
			if len(agents) == 1 {
				member.Skipped = skips[0]
			} else {
				member.Skipped = strings.Join(skips, "; ")
			}
		}
		results = append(results, member)
	}

	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{
			"project": p.Name, "bundle": b.Name, "applied": apply, "agents": agents, "members": results,
		}, "", "  ")
		fmt.Println(string(out))
		return 0
	}

	if apply {
		fmt.Printf("commandem: bundle %q for %s:\n", b.Name, p.Name)
	} else {
		fmt.Printf("commandem: bundle %q for %s (preview -- pass --apply to write):\n", b.Name, p.Name)
	}
	for _, agent := range agents {
		if agent == mcpAgentCodex {
			fmt.Println("  note: codex's MCP config is GLOBAL (not per-project); apply makes these servers available to every codex session on this machine.")
		}
	}
	for _, r := range results {
		switch {
		case r.Wrote:
			fmt.Printf("  [%s] wired  -- %s\n", r.Name, r.Summary)
		case r.Applied && r.Skipped == mcpAlreadyWiredReason:
			fmt.Printf("  [%s] already wired (use --force to replace)\n", r.Name)
		case r.Skipped != "":
			fmt.Printf("  [%s] skip   -- %s\n", r.Name, r.Skipped)
		default:
			fmt.Printf("  [%s] would wire -- %s\n", r.Name, r.Summary)
		}
		// Omitted/default Claude output keeps its familiar member lines; an
		// explicit non-default/multi-agent selection names each actual target.
		if len(agents) > 1 || (len(agents) == 1 && agents[0] != mcpAgentClaude) {
			for _, target := range r.Results {
				switch {
				case target.Skipped != "":
					fmt.Printf("    [%s] skipped: %s\n", target.Agent, target.Skipped)
				case target.Preview:
					fmt.Printf("    [%s] would wire into %s (%s)\n", target.Agent, target.Path, target.Scope)
				case target.Wrote:
					fmt.Printf("    [%s] wired into %s (%s)\n", target.Agent, target.Path, target.Scope)
				}
			}
		}
	}
	return 0
}
