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
	Name    string `json:"name"`
	Applied bool   `json:"applied"` // true = write was attempted this run (wrote or already-existed)
	Wrote   bool   `json:"wrote"`
	Skipped string `json:"skipped,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// cmdMCPBundle handles `mcp add <project> --bundle <name>`. jsonOut/force
// are the already-parsed --json/--force flags from the caller (cmdMCPAttach);
// --apply is read here since it is bundle-specific.
func cmdMCPBundle(cmd *cobra.Command, p *project.Project, bundleName string, jsonOut, force bool) int {
	b := mcpBundleLookup(bundleName)
	if b == nil {
		fmt.Fprintf(os.Stderr, "commandem: no MCP bundle named %q (available: %s).\n", bundleName, mcpBundleNames())
		return 2
	}
	apply, _ := cmd.Flags().GetBool("apply")

	var results []mcpBundleMemberResult
	for _, name := range b.Members {
		e := mcpCatalogLookup(name)
		if e == nil {
			// Guards against the bundle and the catalog drifting apart; never
			// hit in practice since every mcpBundles member is hand-verified
			// against mcpCatalog above.
			results = append(results, mcpBundleMemberResult{Name: name, Skipped: "preset not found in the catalog (internal error)"})
			continue
		}
		if e.NeedsToken || len(e.EnvVars) > 0 || e.requiresHost() {
			results = append(results, mcpBundleMemberResult{
				Name: name,
				Skipped: fmt.Sprintf("needs %s -- add it individually: commandem mcp add %s %s ...",
					mcpBundleAuthRequirement(e), p.Name, name),
			})
			continue
		}
		spec := mcpSpecFor(e.target(), nil, nil)
		if !apply {
			results = append(results, mcpBundleMemberResult{Name: name, Summary: mcpSummary(spec)})
			continue
		}
		wrote, err := ensureMCPServer(p.WorkingDir, name, spec, force)
		if err != nil {
			results = append(results, mcpBundleMemberResult{Name: name, Skipped: err.Error()})
			continue
		}
		if !wrote {
			results = append(results, mcpBundleMemberResult{Name: name, Applied: true, Skipped: mcpAlreadyWiredReason})
			continue
		}
		results = append(results, mcpBundleMemberResult{Name: name, Applied: true, Wrote: true, Summary: mcpSummary(spec)})
	}

	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{
			"project": p.Name, "bundle": b.Name, "applied": apply, "members": results,
		}, "", "  ")
		fmt.Println(string(out))
		return 0
	}

	if apply {
		fmt.Printf("commandem: bundle %q for %s:\n", b.Name, p.Name)
	} else {
		fmt.Printf("commandem: bundle %q for %s (preview -- pass --apply to write):\n", b.Name, p.Name)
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
	}
	return 0
}
