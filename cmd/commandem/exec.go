package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/lowpri"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources"
)

// cmdExec runs a shell command in each selected project's working_dir, in
// parallel, and aggregates the results -- the cross-project "broadcast a
// command" console for the command center. Selection is a broadcast selector
// (--all / --group / --tag) or a positional <pattern> that matches every
// project whose name contains it (so `exec program "git status -s"` hits
// course-a + course-b).
//
// Read-oriented by design: --dry-run previews the targets, a multi-project run
// confirms once (blast radius) unless --yes, and output is secret-redacted like
// log/diff/search (COMMANDEM_NO_REDACT=1 opts out). It is deliberately NOT an
// agent verb -- it runs a shell command you typed, not an autonomous task, so
// it carries no denylist/quota machinery; you own the command.
func cmdExec(cmd *cobra.Command, args []string) int {
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	theater, _ := cmd.Flags().GetString("theater")
	projectsCSV, _ := cmd.Flags().GetString("projects")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	yes, _ := cmd.Flags().GetBool("yes")
	jsonOut, _ := cmd.Flags().GetBool("json")

	explicit := splitProjectsList(projectsCSV)
	broadcast := all || group != "" || tag != "" || theater != "" || len(explicit) > 0
	var pattern string
	var cmdArgs []string
	if broadcast {
		cmdArgs = args
	} else {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem exec [--all|--group G|--tag T|--theater N] \"<command>\"  (or `commandem exec <pattern> \"<command>\"`)")
			return 2
		}
		pattern = args[0]
		cmdArgs = args[1:]
	}
	command := strings.TrimSpace(strings.Join(cmdArgs, " "))
	if command == "" {
		fmt.Fprintln(os.Stderr, "commandem: exec needs a command, e.g. `commandem exec --all \"git status -s\"`.")
		return 2
	}

	projects, err := selectExecProjectsList(all, tag, group, theater, pattern, explicit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no matching projects.")
		return 1
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	// A cross-project broadcast is BATCH work: self-demote so a fleet-wide
	// command can never starve the GUI (the 2026-08-14 saturation wedge).
	if len(projects) > 1 {
		lowpri.Demote("cross-project exec broadcast")
	}

	if dryRun {
		if jsonOut {
			names := make([]string, len(projects))
			for i, p := range projects {
				names[i] = p.Name
			}
			return emitJSON(map[string]any{"command": command, "projects": names, "dry_run": true})
		}
		fmt.Printf("Would run in %d project(s):\n  $ %s\n", len(projects), command)
		for _, p := range projects {
			fmt.Printf("  - %s (%s)\n", p.Name, p.WorkingDir)
		}
		return 0
	}

	// Blast-radius guard: ANY run confirms once unless --yes (committee
	// audit C1, 2026-07-28). The old single-project fast path meant the
	// binary's most direct execution surface -- `sh -c <command>`, no
	// policy consult -- ran with no human beat at all, which is exactly
	// what makes it attractive to an agent that shells commandem.
	if len(projects) >= 1 && !yes && !jsonOut {
		if len(projects) == 1 {
			fmt.Printf("Run %q in %s? [y/N] ", command, projects[0].Name)
		} else {
			fmt.Printf("Run %q in %d projects? [y/N] ", command, len(projects))
		}
		if !confirmYes() {
			fmt.Println("commandem: aborted.")
			return 1
		}
	}

	results := make([]execResult, len(projects))
	g, gctx := errgroup.WithContext(context.Background())
	g.SetLimit(sources.FanoutLimit)
	for i, p := range projects {
		i, p := i, p
		g.Go(func() error {
			stdout, stderr, exit, rerr := runInDir(gctx, p.WorkingDir, command)
			r := execResult{Project: p.Name, WorkingDir: p.WorkingDir, Exit: exit,
				Stdout: secrets.Apply(stdout), Stderr: secrets.Apply(stderr)}
			if rerr != nil {
				r.Error = rerr.Error()
				r.Exit = -1
			}
			results[i] = r
			return nil // per-project failures are captured, never fail the group
		})
	}
	_ = g.Wait()

	failed := 0
	for _, r := range results {
		if r.Exit != 0 || r.Error != "" {
			failed++
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"command": command, "count": len(results), "failed": failed, "results": results,
		})
	}

	printExecResults(command, results)
	if failed > 0 {
		return 1
	}
	return 0
}

// execResult is one project's outcome (JSON-serializable for --json).
type execResult struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Exit       int    `json:"exit"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	Error      string `json:"error,omitempty"`
}

// selectExecProjects resolves the target set from the broadcast selector or a
// name-substring pattern (all matches, since exec is a broadcast verb).
func selectExecProjects(all bool, tag, group, pattern string) ([]registry.ProjectConfig, error) {
	return selectExecProjectsList(all, tag, group, "", pattern, nil)
}

// theaterProjectSet resolves theater to the set of project Names belonging
// to it (registry.ProjectsInTheater), refusing an unknown theater by naming
// the ones that DO exist -- the same error shape `op plan --theater`
// established (opsource.go's opCandidates), kept consistent across every
// theater-aware selector so a typo reads the same way everywhere a
// `--theater` flag appears. An empty/whitespace theater returns (nil, nil)
// ("no filter"), matching registry.ProjectsInTheater's own convention.
func theaterProjectSet(theater string) (map[string]bool, error) {
	theater = strings.TrimSpace(theater)
	if theater == "" {
		return nil, nil
	}
	known, err := registry.KnownTheaters()
	if err != nil {
		return nil, err
	}
	if !containsFold(known, theater) {
		if len(known) == 0 {
			return nil, fmt.Errorf("unknown theater %q (no project's commandem.toml declares a `theater = \"...\"` on any [[campaign]] yet)", theater)
		}
		return nil, fmt.Errorf("unknown theater %q (known theaters: %s)", theater, strings.Join(known, ", "))
	}
	names, err := registry.ProjectsInTheater(theater)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set, nil
}

// splitProjectsList parses a --projects value (comma- or newline-separated
// project names -- the app passes its pinned set here) into a trimmed,
// non-empty list.
func splitProjectsList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' })
	var out []string
	for _, f := range fields {
		if t := strings.TrimSpace(f); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// selectExecProjectsList is selectExecProjects plus an EXPLICIT name list, the
// highest-precedence selector: the app's "Pinned" broadcast passes the pinned
// project names here (pinning is a menubar pref the CLI can't otherwise see).
// Names are matched exact + case-insensitive; unknown names are skipped (the
// caller's "no eligible projects" guard handles an empty result).
//
// theater (theater-synergy #3, "messages to a whole theater") is an
// ADDITIONAL, COMPOSING filter, not a fifth mutually-exclusive selector: per
// the design survey (orchestration/evidence/theater-synergies-20261029/
// DESIGN.md section 3), a theater's resolved project set INTERSECTS with
// whatever --all/--tag/--group/explicit already resolved -- the same way the
// tag/group branch already intersects with the active workspace below -- so
// `exec --theater clients --tag flaky "..."` means "projects in theater
// clients that ALSO carry tag flaky", not an error. A bare `--theater`, with
// none of the other selectors set, is its own standalone branch: every
// project in the theater, intersected with the active workspace like every
// other broadcast branch. An unknown theater name is refused up front (see
// theaterProjectSet), naming the theaters that do exist.
func selectExecProjectsList(all bool, tag, group, theater, pattern string, explicit []string) ([]registry.ProjectConfig, error) {
	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	theaterSet, terr := theaterProjectSet(theater)
	if terr != nil {
		return nil, terr
	}
	filterTheater := func(in []registry.ProjectConfig) []registry.ProjectConfig {
		if theaterSet == nil {
			return in
		}
		var out []registry.ProjectConfig
		for _, c := range in {
			if theaterSet[c.Name] {
				out = append(out, c)
			}
		}
		return out
	}
	if len(explicit) > 0 {
		want := map[string]bool{}
		for _, n := range explicit {
			if t := strings.TrimSpace(n); t != "" {
				want[strings.ToLower(t)] = true
			}
		}
		var out []registry.ProjectConfig
		for _, c := range configs {
			if want[strings.ToLower(c.Name)] {
				out = append(out, c)
			}
		}
		return filterTheater(out), nil
	}
	if all {
		// A broadcast to "all" means all IN THE ACTIVE WORKSPACE (--all-workspaces
		// breaks out). Shared by exec/orchestrate-across/repos via this resolver.
		return filterTheater(workspaceScopeConfigs(configs)), nil
	}
	if tag != "" || group != "" {
		set, serr := projectsMatchingTagGroup(tag, group)
		if serr != nil {
			return nil, serr
		}
		var out []registry.ProjectConfig
		for _, c := range configs {
			if set[c.Name] {
				out = append(out, c)
			}
		}
		// Intersect the tag/group set with the active workspace, then the theater.
		return filterTheater(workspaceScopeConfigs(out)), nil
	}
	if theaterSet != nil && pattern == "" {
		// Bare theater selection (no --all/--tag/--group/explicit/pattern):
		// every project in the theater, intersected with the active workspace --
		// the same treatment every other standalone broadcast branch gets above.
		var out []registry.ProjectConfig
		for _, c := range configs {
			if theaterSet[c.Name] {
				out = append(out, c)
			}
		}
		return workspaceScopeConfigs(out), nil
	}
	var out []registry.ProjectConfig
	low := strings.ToLower(pattern)
	for _, c := range configs {
		if strings.Contains(strings.ToLower(c.Name), low) {
			out = append(out, c)
		}
	}
	return filterTheater(out), nil
}

// runInDir runs `sh -c command` in dir, capturing stdout/stderr separately. A
// non-zero command exit is returned as the exit code (err nil); a start failure
// (missing dir/shell) is returned as err.
func runInDir(ctx context.Context, dir, command string) (stdout, stderr string, exit int, err error) {
	c := exec.CommandContext(ctx, "sh", "-c", command)
	c.Dir = dir
	var so, se bytes.Buffer
	c.Stdout = &so
	c.Stderr = &se
	runErr := c.Run()
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			return so.String(), se.String(), ee.ExitCode(), nil
		}
		return so.String(), se.String(), -1, runErr
	}
	return so.String(), se.String(), 0, nil
}

func printExecResults(command string, results []execResult) {
	fmt.Printf("$ %s\n\n", command)
	for _, r := range results {
		status := "ok"
		if r.Error != "" {
			status = "error: " + r.Error
		} else if r.Exit != 0 {
			status = fmt.Sprintf("exit %d", r.Exit)
		}
		fmt.Printf("=== %s (%s) [%s] ===\n", r.Project, r.WorkingDir, status)
		if out := strings.TrimRight(r.Stdout, "\n"); out != "" {
			fmt.Println(out)
		}
		if se := strings.TrimRight(r.Stderr, "\n"); se != "" {
			fmt.Fprintln(os.Stderr, se)
		}
		fmt.Println()
	}
	ok := len(results)
	for _, r := range results {
		if r.Exit != 0 || r.Error != "" {
			ok--
		}
	}
	fmt.Printf("%d/%d ok\n", ok, len(results))
}
