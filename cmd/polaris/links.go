package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/launchd"
	"github.com/example-org/private-repo/internal/links"
	"github.com/example-org/private-repo/internal/registry"
)

// cmdLinks runs each registered project's links_check_command hook and
// reports broken links. The cron + registry + reporting live here; the
// repo only exposes the hook. New breakage flows into the attention bucket
// (via snapshot's links merge) and thus the single notification stream --
// `polaris links` itself does NOT notify, so there is one path.
func cmdLinks(args []string) int {
	flagSet := flag.NewFlagSet("links", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris links [--json] [--install [--interval 24h]] [--uninstall] [<pattern>]")
		fmt.Fprintln(flagSet.Output(),
			"  Runs each project's links_check_command (exit 0 = clean, non-zero = broken")
		fmt.Fprintln(flagSet.Output(),
			"  links, output = the list) and reports the rollup. --install schedules it.")
	}
	jsonOut := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	install := flagSet.Bool("install", false, "Install a launchd agent that runs the routine on a schedule, then exit.")
	uninstall := flagSet.Bool("uninstall", false, "Remove the link-check launchd agent, then exit.")
	interval := flagSet.Duration("interval", 24*time.Hour, "Schedule cadence for --install (default 24h).")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *uninstall {
		if err := launchd.LinksUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: links launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("polaris: link-check launchd agent removed.")
		return 0
	}
	if *install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: resolve binary: %v\n", err)
			return 1
		}
		var extra []string
		if rest := flagSet.Args(); len(rest) == 1 {
			extra = append(extra, rest[0]) // schedule a single-project routine
		}
		if err := launchd.LinksInstall(bin, int(interval.Seconds()), extra); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: links launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.LinksPlistPath()
		fmt.Printf("polaris: link-check routine installed (%s), every %s.\n", plist, *interval)
		fmt.Println("polaris: undo with `polaris links --uninstall`.")
		return 0
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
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

	rest := flagSet.Args()
	if len(rest) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris links` takes at most one pattern argument.")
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
			fmt.Fprintf(os.Stderr, "polaris: no project with links_check_command matching %q.\n", rest[0])
			return 1
		}
		projects = filtered
	}

	if len(projects) == 0 {
		fmt.Println("polaris: no projects with links_check_command configured.")
		fmt.Println("polaris: add `links_check_command = \"npm run links:check\"` to a project's polaris.toml, then `polaris add <path>`.")
		return 0
	}

	results := links.RunAll(context.Background(), projects)

	var newlyBroken []string
	if err := links.MutateState(func(s *links.State) {
		newlyBroken = links.UpdateState(s, results)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: save links state: %v\n", err)
	}

	if *jsonOut {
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
	fmt.Printf("polaris: links -- %d project(s)\n\n", len(results))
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
