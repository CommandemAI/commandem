package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/links"
	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdLinks runs each registered project's links_check_command hook and
// reports broken links. The cron + registry + reporting live here; the
// repo only exposes the hook. New breakage flows into the attention bucket
// (via snapshot's links merge) and thus the single notification stream --
// `commandem links` itself does NOT notify, so there is one path.
func cmdLinks(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	interval, _ := cmd.Flags().GetDuration("interval")

	if uninstall {
		if err := launchd.LinksUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: links launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: link-check launchd agent removed.")
		return 0
	}
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve binary: %v\n", err)
			return 1
		}
		var extra []string
		if len(args) == 1 {
			extra = append(extra, args[0]) // schedule a single-project routine
		}
		if err := launchd.LinksInstall(bin, int(interval.Seconds()), extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: links launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.LinksPlistPath()
		fmt.Printf("commandem: link-check routine installed (%s), every %s.\n", plist, interval)
		fmt.Println("commandem: undo with `commandem links --uninstall`.")
		return 0
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	var projects []links.ProjectLinks
	for _, c := range configs {
		if c.LinksCheckCommand != "" {
			projects = append(projects, links.ProjectLinks{
				Name: c.Name, WorkingDir: c.WorkingDir, Command: c.LinksCheckCommand,
			})
		}
	}

	rest := args
	if len(rest) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem links` takes at most one pattern argument.")
		return 2
	}
	if len(rest) == 1 {
		pattern := strings.ToLower(rest[0])
		var filtered []links.ProjectLinks
		for _, p := range projects {
			if strings.Contains(strings.ToLower(p.Name), pattern) {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) == 0 {
			fmt.Fprintf(os.Stderr, "commandem: no project with links_check_command matching %q.\n", rest[0])
			return 1
		}
		projects = filtered
	}

	if len(projects) == 0 {
		// --json must keep stdout clean (object, not human text): emit the
		// same empty shape so a consumer parses it instead of `commandem:` lines.
		if jsonOut {
			return emitJSON(map[string]any{"results": []links.Result{}, "newly_broken": []string{}})
		}
		fmt.Println("commandem: no projects with links_check_command configured.")
		fmt.Println("commandem: add `links_check_command = \"npm run links:check\"` to a project's commandem.toml, then `commandem add <path>`.")
		return 0
	}

	results := links.RunAll(context.Background(), projects)

	var newlyBroken []string
	if err := links.MutateState(func(s *links.State) {
		newlyBroken = links.UpdateState(s, results)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save links state: %v\n", err)
	}

	if jsonOut {
		return emitJSON(map[string]any{"results": results, "newly_broken": newlyBroken})
	}
	printLinksText(results, newlyBroken)
	return 0
}

func printLinksText(results []links.Result, newlyBroken []string) {
	clean := 0
	for _, r := range results {
		if r.OK {
			clean++
		}
	}
	fmt.Printf("commandem: links -- %d project(s)\n\n", len(results))
	for _, r := range results {
		glyph := glyphUp
		detail := ""
		switch {
		case r.Error != "":
			glyph = "[?]"
			detail = fmt.Sprintf("  (hook error: %s)", firstLine(r.Error))
		case !r.OK:
			glyph = glyphDown
			detail = fmt.Sprintf("  (%d broken)", r.BrokenCount)
		}
		fmt.Printf("  %-24s %s  %6dms%s\n", r.Project, glyph, r.Duration.Milliseconds(), detail)
		// Show the broken-link list (indented, capped) for a real finding.
		if !r.OK && r.Error == "" && r.Output != "" {
			for _, line := range capLines(r.Output, 8) {
				fmt.Printf("      %s\n", line)
			}
		}
	}
	fmt.Printf("\n  %d/%d clean", clean, len(results))
	if len(newlyBroken) > 0 {
		fmt.Printf(" | newly broken: %s", strings.Join(newlyBroken, ", "))
	}
	fmt.Println()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// capLines returns the first n non-empty lines, with a "+K more" marker
// when truncated.
func capLines(s string, n int) []string {
	var out []string
	lines := strings.Split(s, "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	if len(out) > n {
		more := len(out) - n
		out = out[:n]
		out = append(out, fmt.Sprintf("… +%d more", more))
	}
	return out
}
