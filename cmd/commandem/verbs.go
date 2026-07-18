package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/sources/gh"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	notionsink "github.com/CommandemAI/commandem/internal/sync/notion"
	"github.com/CommandemAI/commandem/internal/tui"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// resolveModeCobra returns the effective --mode value using three-tier
// precedence: explicit flag > global preference > hardcoded default.
// Shared by the ask/enqueue/chat handlers now that they read flags off
// the *cobra.Command; hardcoded is the verb's own built-in default
// (e.g. "plan" for ask/enqueue, "default" for chat).
func resolveModeCobra(cmd *cobra.Command, hardcoded string) string {
	if cmd.Flags().Changed("mode") {
		m, _ := cmd.Flags().GetString("mode")
		return m
	}
	if prefs, err := support.LoadPreferences(); err == nil && prefs.DefaultMode != "" {
		return prefs.DefaultMode
	}
	return hardcoded
}

// resolveMemLimit returns the effective memory limit in MB for a
// project. Precedence: per-project mem_limit_mb (polaris.toml) > global
// worker_mem_limit_mb (preferences) > 0 (no limit).
func resolveMemLimit(cfg *registry.ProjectConfig) int {
	if cfg != nil && cfg.MemLimitMB > 0 {
		return cfg.MemLimitMB
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		return 0
	}
	if prefs.WorkerMemLimitMB > 0 {
		return prefs.WorkerMemLimitMB
	}
	return 0
}

// ----- open ---------------------------------------------------------

func cmdOpen(cmd *cobra.Command, args []string) int {
	useClaude, _ := cmd.Flags().GetBool("claude")
	useCode, _ := cmd.Flags().GetBool("code")
	useTerminal, _ := cmd.Flags().GetBool("terminal")
	agentFlag, _ := cmd.Flags().GetString("agent")
	listAgents, _ := cmd.Flags().GetBool("list-agents")

	// --list-agents is a readout mode: print the registry + availability and
	// exit (no project pattern needed).
	if listAgents {
		return printAgents()
	}

	count := 0
	for _, b := range []bool{useClaude, useCode, useTerminal} {
		if b {
			count++
		}
	}
	if count > 1 {
		fmt.Fprintln(os.Stderr, "commandem: --claude, --code, --terminal are mutually exclusive.")
		return 2
	}
	// --agent picks the coding agent; --code/--terminal pick a non-agent
	// target, so they don't combine. --claude is shorthand for --agent claude.
	if agentFlag != "" && (useCode || useTerminal) {
		fmt.Fprintln(os.Stderr, "commandem: --agent doesn't apply with --code/--terminal.")
		return 2
	}
	if useClaude && agentFlag != "" {
		fmt.Fprintln(os.Stderr, "commandem: --claude and --agent are mutually exclusive (--claude == --agent claude).")
		return 2
	}
	if useClaude {
		agentFlag = "claude"
	}

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem open` requires a project pattern.")
		return 2
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem open` takes a single pattern argument.")
		return 2
	}
	pattern := args[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	switch {
	case useCode:
		return actions.OpenCode(match.WorkingDir, match.Name)
	case useTerminal:
		return actions.OpenTerminal(match.WorkingDir, match.Name)
	default:
		// Resolve the agent: --agent flag > the project's polaris.toml `agent`
		// field > default (claude). The conductor routes per project.
		agent, err := agentcli.Resolve(agentFlag, match.AgentCLI)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		return actions.OpenAgent(match.WorkingDir, match.Name, agent)
	}
}

// printAgents lists the coding-agent CLIs commandem can dispatch to and whether
// each is installed -- the discovery surface for `open --agent` / the
// per-project `agent =` field.
func printAgents() int {
	fmt.Println("Coding-agent CLIs for `open --agent <name>`:")
	for _, a := range agentcli.Registry() {
		status := "not installed"
		if a.Available() {
			status = "available"
		}
		marker := ""
		if a.Name == agentcli.DefaultAgent {
			marker = "  (default)"
		}
		fmt.Printf("  %-8s  %-20s  %s%s\n", a.Name, a.Label, status, marker)
	}
	fmt.Println("\nSet a per-project default with `agent = \"<name>\"` in its polaris.toml.")
	return 0
}

// ----- ack ----------------------------------------------------------

func cmdAck(cmd *cobra.Command, args []string) int {
	clear, _ := cmd.Flags().GetBool("clear")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem ack` requires a single project pattern.")
		return 2
	}
	pattern := args[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	// Enrich with gh, agent, and monitor state before hashing so the
	// ack hash reflects every attention-driving source at ack time.
	// Without this, the first status that picks up the missing data
	// would compute a different hash and auto-invalidate the ack.
	ctx := context.Background()
	ghData := gh.Snapshot(ctx, []string{match.WorkingDir})
	if hs, ok := ghData[match.WorkingDir]; ok {
		match.GH = &hs
	}
	if as, aerr := agents.LoadStore(); aerr == nil {
		if st := as.Get(match.Name); st != nil {
			match.Agent = &project.AgentStatus{
				Task:      st.Task,
				Phase:     string(st.Phase),
				UpdatedAt: st.UpdatedAt,
			}
		}
	}
	snapshot.MergeMonitorStateForProject(match)

	if clear {
		var existed bool
		if err := mutateState(func(s *State) error {
			if _, ok := s.Acked[match.Name]; !ok {
				return errStateNoChange
			}
			existed = true
			delete(s.Acked, match.Name)
			return nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if !existed {
			fmt.Printf("commandem: %s was not acked.\n", match.Name)
		} else {
			fmt.Printf("commandem: cleared ack for %s.\n", match.Name)
		}
		return 0
	}
	if err := mutateState(func(s *State) error {
		s.Acked[match.Name] = AckEntry{
			TS:   time.Now().UTC(),
			Hash: rules.Hash(*match),
		}
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: acked %s (state: %s).\n",
		match.Name, projectStateSummary(*match))
	return 0
}

// ----- snooze -------------------------------------------------------

func cmdSnooze(cmd *cobra.Command, args []string) int {
	forStr, _ := cmd.Flags().GetString("for")
	clear, _ := cmd.Flags().GetBool("clear")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem snooze` requires a single project pattern.")
		return 2
	}
	pattern := args[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	if clear {
		var existed bool
		if err := mutateState(func(s *State) error {
			if _, ok := s.Snoozed[match.Name]; !ok {
				return errStateNoChange
			}
			existed = true
			delete(s.Snoozed, match.Name)
			return nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if !existed {
			fmt.Printf("commandem: %s was not snoozed.\n", match.Name)
		} else {
			fmt.Printf("commandem: cleared snooze for %s.\n", match.Name)
		}
		return 0
	}
	dur, err := time.ParseDuration(forStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid duration '%s': %v\n", forStr, err)
		return 2
	}
	until := time.Now().Add(dur).UTC()
	if err := mutateState(func(s *State) error {
		s.Snoozed[match.Name] = SnoozeEntry{Until: until}
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: snoozed %s until %s.\n",
		match.Name, until.Local().Format(time.RFC1123))
	return 0
}

// ----- log ----------------------------------------------------------

func cmdLog(cmd *cobra.Command, args []string) int {
	linesStr, _ := cmd.Flags().GetString("lines")
	follow, _ := cmd.Flags().GetBool("follow")

	lines, err := strconv.Atoi(linesStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --lines %q: %v\n", linesStr, err)
		return 2
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem log` requires a single project pattern.")
		return 2
	}
	pattern := args[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	logPath := ""
	// Preferred: last_completion (the basename of the most recent
	// completed run, recorded by the long-running source when its
	// process tripped completion_marker).
	if match.LastCompletion != "" {
		if p, err := findLogFile(match.WorkingDir, match.LastCompletion); err == nil {
			logPath = p
		}
	}
	// Fallback: log_glob from the polaris.toml manifest. Picks the
	// newest match by mtime so a long-running project can still tail
	// the freshest log even before its first completed run trips the
	// completion marker (the user's "no log file" surface used to dead-
	// end here -- now it serves the obvious thing).
	if logPath == "" && match.LogGlob != "" {
		if p, ok := newestLogByGlob(match.WorkingDir, match.LogGlob); ok {
			logPath = p
		}
	}
	if logPath == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: no log resolvable for %s.\n", match.Name)
		fmt.Fprintf(os.Stderr,
			"  last_completion: %q\n", match.LastCompletion)
		fmt.Fprintf(os.Stderr,
			"  log_glob:        %q (relative to %s)\n",
			match.LogGlob, match.WorkingDir)
		fmt.Fprintln(os.Stderr,
			"  Edit the project's polaris.toml to match the actual log layout, ")
		fmt.Fprintln(os.Stderr,
			"  or run the project until completion_marker is tripped.")
		return 1
	}

	fmt.Fprintf(os.Stderr, "commandem: tailing %s\n", logPath)

	tailArgs := []string{"-n", fmt.Sprintf("%d", lines)}
	if follow {
		tailArgs = append(tailArgs, "-f")
	}
	tailArgs = append(tailArgs, logPath)
	execCmd := exec.Command("tail", tailArgs...)
	execCmd.Stderr = os.Stderr

	// Redact likely secrets from log content before it hits the terminal (or
	// the app's Log tab, which shells this verb). Streamed line-by-line so
	// --follow stays live. COMMANDEM_NO_REDACT=1 restores the raw passthrough.
	if secrets.Enabled() {
		pipe, perr := execCmd.StdoutPipe()
		if perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", perr)
			return 1
		}
		if serr := execCmd.Start(); serr != nil {
			fmt.Fprintf(os.Stderr, "commandem: tail failed: %v\n", serr)
			return 1
		}
		_ = secrets.CopyRedacted(os.Stdout, pipe)
		if werr := execCmd.Wait(); werr != nil {
			var exitErr *exec.ExitError
			if errors.As(werr, &exitErr) {
				return exitErr.ExitCode()
			}
			fmt.Fprintf(os.Stderr, "commandem: tail failed: %v\n", werr)
			return 1
		}
		return 0
	}

	execCmd.Stdout = os.Stdout
	if err := execCmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "commandem: tail failed: %v\n", err)
		return 1
	}
	return 0
}

// newestLogByGlob expands a manifest's log_glob against the project's
// working_dir and returns the path of the newest matching file by
// mtime. ok=false if the glob expanded to nothing or the working_dir
// itself is unreadable. The glob is interpreted relative to
// working_dir (the polaris.toml convention); absolute globs work too
// since filepath.Glob handles both.
func newestLogByGlob(workingDir, glob string) (string, bool) {
	if glob == "" || workingDir == "" {
		return "", false
	}
	pattern := glob
	if !filepath.IsAbs(pattern) {
		pattern = filepath.Join(workingDir, pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return "", false
	}
	var newestPath string
	var newestMod time.Time
	for _, p := range matches {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if newestPath == "" || st.ModTime().After(newestMod) {
			newestPath = p
			newestMod = st.ModTime()
		}
	}
	if newestPath == "" {
		return "", false
	}
	return newestPath, true
}

// logCacheEntry holds a cached findLogFile result with a timestamp so
// stale entries can be evicted after logCacheTTL.
type logCacheEntry struct {
	path string
	at   time.Time
}

const logCacheTTL = 30 * time.Second

var (
	logPathCache   = make(map[string]logCacheEntry)
	logPathCacheMu sync.Mutex
)

func findLogFile(workingDir, basename string) (string, error) {
	direct := filepath.Join(workingDir, basename)
	if _, err := os.Stat(direct); err == nil {
		return direct, nil
	}

	cacheKey := workingDir + "\x00" + basename

	logPathCacheMu.Lock()
	if ent, ok := logPathCache[cacheKey]; ok {
		if time.Since(ent.at) < logCacheTTL {
			// Verify the cached path still exists.
			if _, err := os.Stat(ent.path); err == nil {
				logPathCacheMu.Unlock()
				return ent.path, nil
			}
			delete(logPathCache, cacheKey)
		} else {
			delete(logPathCache, cacheKey)
		}
	}
	logPathCacheMu.Unlock()

	var matches []string
	walkErr := filepath.WalkDir(workingDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != workingDir && (strings.HasPrefix(name, ".") ||
				name == "node_modules" || name == "__pycache__") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == basename {
			matches = append(matches, path)
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		return "", walkErr
	}
	if len(matches) == 0 {
		return "", errors.New("file not found")
	}
	if len(matches) == 1 {
		logPathCacheMu.Lock()
		logPathCache[cacheKey] = logCacheEntry{path: matches[0], at: time.Now()}
		logPathCacheMu.Unlock()
		return matches[0], nil
	}
	var best string
	var bestTime time.Time
	for _, p := range matches {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if info.ModTime().After(bestTime) {
			bestTime = info.ModTime()
			best = p
		}
	}
	if best == "" {
		return "", errors.New("multiple matches found but none readable")
	}
	logPathCacheMu.Lock()
	logPathCache[cacheKey] = logCacheEntry{path: best, at: time.Now()}
	logPathCacheMu.Unlock()
	return best, nil
}

// ----- projects (registry listing) ----------------------------------

func cmdProjects(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if jsonOut {
		out, err := json.MarshalIndent(map[string]any{
			"registry_dir": registry.Dir(),
			"projects":     configs,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	if len(configs) == 0 {
		fmt.Printf("No projects in commandem registry (%s).\n", registry.Dir())
		fmt.Println("Run `commandem scan` to discover repos in ~/Code, or `commandem import` if you've used claude in them.")
		return 0
	}

	fmt.Printf("commandem: registry %s\n", registry.Dir())
	fmt.Printf("%-28s  %-10s  %s\n", "name", "mode", "working_dir")
	fmt.Println(strings.Repeat("-", 90))
	for _, c := range configs {
		mode := "track"
		switch {
		case c.IsPeriodic():
			mode = "periodic"
		case c.IsLongRunning():
			mode = "long-run"
		}
		fmt.Printf("%-28s  %-10s  %s\n", c.Name, mode, c.WorkingDir)
	}
	return 0
}

// ----- migrate (phase 11 step 1) ------------------------------------

func cmdMigrate(args []string) int {
	flagSet := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem migrate")
		fmt.Fprintln(flagSet.Output(),
			"  Copy beacon's project TOMLs into polaris's registry directory.")
		fmt.Fprintln(flagSet.Output(),
			"  Existing TOMLs in polaris's registry are skipped (safe to re-run).")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	copied, skipped, err := registry.MigrateFromBeacon()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: registry %s\n", registry.Dir())
	fmt.Printf("commandem: copied %d new project(s) from beacon, skipped %d already present.\n",
		copied, skipped)
	if copied > 0 {
		fmt.Println("commandem: run `commandem projects` to verify.")
	}
	return 0
}

// ----- check (on-demand check execution) ----------------------------

// cmdCheck runs a project's check_command on demand. Foundation for
// phase 11b (eventually commandem runs check schedules itself instead
// of relying on beacon). Resolves the pattern against commandem's own
// registry; falls back gracefully when the registry is empty.
func cmdCheck(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"commandem: no projects in commandem registry (%s).\n"+
				"commandem: run `commandem scan` (or `commandem import`) to register projects.\n",
			registry.Dir())
		return 1
	}

	// --tag/--group run checks across the matching set (finishes the
	// "operate on a group" workflow without a shell loop).
	if tag != "" || group != "" {
		return checkMany(configs, tag, group, jsonOut)
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem check` requires a single project pattern (or --tag/--group).")
		return 2
	}
	cfg, err := checks.MatchConfig(args[0], configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !cfg.IsPeriodic() {
		fmt.Fprintf(os.Stderr,
			"commandem: %s is not a periodic project (no check_command in %s).\n",
			cfg.Name, cfg.ConfigPath)
		return 2
	}

	report, err := checks.Run(context.Background(), *cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: check failed to run: %v\n", err)
		return 1
	}
	if jsonOut {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: marshal report: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
	} else {
		printCheckReport(report)
	}
	if report.AllOK() {
		return 0
	}
	return 1
}

// printCheckReport renders one check report in the human format.
func printCheckReport(report *checks.Report) {
	fmt.Printf("Checks for %s (%dms, exit=%d):\n",
		report.ProjectName, report.DurationMS, report.ExitCode)
	for _, r := range report.Results {
		glyph := "[ok]"
		if !r.OK {
			glyph = "[!]"
		}
		fmt.Printf("  %s %s", glyph, r.Name)
		if r.Msg != "" {
			fmt.Printf("  - %s", r.Msg)
		}
		fmt.Println()
	}
}

// checkMany runs check_command across the periodic projects matching --tag
// and/or --group, then aggregates. Exit 1 if ANY project's checks failed.
func checkMany(configs []registry.ProjectConfig, tag, group string, jsonOut bool) int {
	inGroup := map[string]bool{}
	if group != "" {
		g, found, err := registry.FindGroup(group)
		if err != nil || !found {
			fmt.Fprintf(os.Stderr, "commandem: no group %q.\n", group)
			return 1
		}
		for _, m := range g.Members {
			inGroup[m] = true
		}
	}

	var matched []registry.ProjectConfig
	for _, c := range configs {
		if !c.IsPeriodic() {
			continue
		}
		if tag != "" && !containsFold(c.Tags, tag) {
			continue
		}
		if group != "" && !inGroup[c.Name] {
			continue
		}
		matched = append(matched, c)
	}
	if len(matched) == 0 {
		fmt.Println("commandem: no periodic projects match the filter.")
		return 0
	}

	ctx := context.Background()
	anyFailed := false
	var reports []*checks.Report
	for i := range matched {
		report, err := checks.Run(ctx, matched[i])
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: check failed to run: %v\n", matched[i].Name, err)
			anyFailed = true
			continue
		}
		reports = append(reports, report)
		if !report.AllOK() {
			anyFailed = true
		}
		if !jsonOut {
			if i > 0 {
				fmt.Println()
			}
			printCheckReport(report)
		}
	}
	if jsonOut {
		emitJSON(map[string]any{"reports": reports, "all_ok": !anyFailed})
	} else {
		passed := len(reports)
		for _, r := range reports {
			if !r.AllOK() {
				passed--
			}
		}
		fmt.Printf("\ncommandem: %d/%d project(s) passing.\n", passed, len(reports))
	}
	if anyFailed {
		return 1
	}
	return 0
}

// containsString reports whether s is in xs (exact match).
func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// containsFold reports whether s is in xs, case-INsensitively -- the tag-match
// semantics filterByTag uses. The action verbs (check/enqueue/review) route tag
// filtering through here so `--tag Foo` behaves identically to the status/UI
// path instead of silently missing a differently-cased tag.
func containsFold(xs []string, s string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// projectsMatchingTagGroup returns the set of registered project NAMES matching
// a --tag and/or --group filter (intersection when both given). Empty tag+group
// returns (nil, nil) -- the caller treats nil as "no filter". Shared by the
// action verbs (check/enqueue/review/auto-triage) so "operate on a group" is
// consistent across the surface.
func projectsMatchingTagGroup(tag, group string) (map[string]bool, error) {
	if tag == "" && group == "" {
		return nil, nil
	}
	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	inGroup := map[string]bool{}
	if group != "" {
		g, found, err := registry.FindGroup(group)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("no group %q", group)
		}
		for _, m := range g.Members {
			inGroup[m] = true
		}
	}
	set := map[string]bool{}
	for _, c := range configs {
		if tag != "" && !containsFold(c.Tags, tag) {
			continue
		}
		if group != "" && !inGroup[c.Name] {
			continue
		}
		set[c.Name] = true
	}
	return set, nil
}

// ----- daemon (periodic check scheduler) ----------------------------

// cmdDaemon runs a long-lived process that executes each periodic
// project's check_command on its check_interval_minutes cadence.
// Results land in ~/Library/Application Support/commandem/check_state.json
// (read by the commandem-native status source) and state transitions
// append to history.jsonl.
//
// With --notify, the daemon also runs the attention notification
// watcher in-process. With --web (+ --web-token-file), it also
// serves the web dashboard. This lets a single `commandem daemon`
// process replace three separate long-lived processes.
//
// Foreground-only today; launchd or `commandem daemon &` is the path
// for keeping it alive across terminal sessions.
func cmdDaemon(cmd *cobra.Command, _ []string) int {
	tickStr, _ := cmd.Flags().GetString("tick")
	concurrencyStr, _ := cmd.Flags().GetString("concurrency")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	notify, _ := cmd.Flags().GetBool("notify")
	notifyIntervalStr, _ := cmd.Flags().GetString("notify-interval")
	web, _ := cmd.Flags().GetBool("web")
	webListen, _ := cmd.Flags().GetString("web-listen")
	webTokenFile, _ := cmd.Flags().GetString("web-token-file")
	webAllowDispatch, _ := cmd.Flags().GetBool("web-allow-dispatch")

	tick, err := time.ParseDuration(tickStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --tick %q: %v\n", tickStr, err)
		return 2
	}
	concurrency, err := strconv.Atoi(concurrencyStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --concurrency %q: %v\n", concurrencyStr, err)
		return 2
	}
	notifyInterval, err := time.ParseDuration(notifyIntervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --notify-interval %q: %v\n", notifyIntervalStr, err)
		return 2
	}

	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		if err := launchd.Install(bin); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.PlistPath()
		fmt.Printf("commandem: launchd agent installed and loaded (%s).\n", plist)
		fmt.Println("commandem: the daemon now runs at login and restarts if it dies.")
		fmt.Println("commandem: undo with `commandem daemon --uninstall`.")
		return 0
	}
	if uninstall {
		if err := launchd.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: launchd agent unloaded and removed.")
		return 0
	}

	// Validate web flags early.
	if web && webTokenFile == "" {
		fmt.Fprintln(os.Stderr,
			"commandem: --web-token-file is required when --web is set.")
		return 2
	}
	var webToken string
	if web {
		var err error
		webToken, err = readControlToken(webTokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if verr := validateWebToken(webToken, webAllowDispatch); verr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", verr)
			return 2
		}
	}

	if notifyInterval < 5*time.Second {
		notifyInterval = 5 * time.Second
	}

	// Single-instance guard: a launchd-installed daemon plus a manual
	// foreground `commandem daemon` (easy during debugging) would run two
	// schedulers -- duplicate check executions and whole-map
	// last-writer-wins on check_state.json. Decline the second. Held for
	// the daemon's lifetime via the deferred release. Best-effort: a
	// lock-file open error (lerr) doesn't block startup. This uses the
	// `store` package before the local `store` var below shadows it.
	if release, ok, lerr := store.TryLock(support.Path("daemon")); lerr == nil && !ok {
		fmt.Fprintln(os.Stderr,
			"commandem: another `commandem daemon` is already running; not starting a second.")
		return 1
	} else {
		defer release()
	}

	store, err := checks.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	history, err := checks.OpenHistory()
	if err != nil {
		// Non-fatal: daemon still runs without history, just no
		// transition log. Print a warning and continue.
		fmt.Fprintf(os.Stderr, "commandem: warning: history disabled: %v\n", err)
		history = nil
	}

	sched := &checks.Scheduler{
		Store:       store,
		History:     history,
		TickEvery:   tick,
		Concurrency: concurrency,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	g, gctx := errgroup.WithContext(ctx)

	// Subsystem 1: check scheduler (always runs).
	g.Go(func() error {
		return sched.Run(gctx, registry.Load)
	})

	// Subsystem 2: notification watcher (opt-in via --notify).
	if notify {
		interval := notifyInterval
		g.Go(func() error {
			log.Infof("daemon: notification watcher started (interval=%s)", interval)
			code := runNotifyWatcher(gctx, interval, snapshot.Fetch, sendNotification)
			if code != 0 {
				return fmt.Errorf("notify watcher exited with code %d", code)
			}
			return nil
		})
	}

	// Subsystem 3: web dashboard (opt-in via --web).
	var httpSrv *http.Server
	if web {
		binPath, binErr := os.Executable()
		if binErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: locate self: %v\n", binErr)
			return 1
		}
		var buildErr error
		httpSrv, buildErr = buildWebServer(webListen, webToken, binPath, 5*time.Second, webAllowDispatch)
		if buildErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", buildErr)
			return 1
		}

		// Graceful shutdown goroutine for the HTTP server.
		g.Go(func() error {
			<-gctx.Done()
			shutdownCtx, c2 := context.WithTimeout(context.Background(), 3*time.Second)
			defer c2()
			return httpSrv.Shutdown(shutdownCtx)
		})

		listen := webListen
		g.Go(func() error {
			log.Infof("daemon: web dashboard started on %s", listen)
			if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("web server: %w", err)
			}
			return nil
		})
	}

	// Log the consolidated mode summary.
	if notify && web {
		log.Infof("daemon: consolidated mode (checks + notify + web)")
	} else if notify {
		log.Infof("daemon: checks + notify")
	} else if web {
		log.Infof("daemon: checks + web")
	}

	if err := g.Wait(); err != nil {
		// Context cancellation (SIGINT/SIGTERM) is a clean exit.
		if gctx.Err() != nil {
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// ----- history -------------------------------------------------------

// cmdHistory prints the most recent state-transition events from
// history.jsonl. Useful as a post-mortem ("what happened overnight")
// without needing to keep the menubar open.
func cmdHistory(cmd *cobra.Command, _ []string) int {
	nStr, _ := cmd.Flags().GetString("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")

	n, err := strconv.Atoi(nStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --n %q: %v\n", nStr, err)
		return 2
	}

	history, err := checks.OpenHistory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	entries, err := history.Tail(n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(entries) == 0 {
		fmt.Println("No history yet (run `commandem daemon` to start recording).")
		return 0
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		for _, e := range entries {
			_ = enc.Encode(e)
		}
		return 0
	}
	for _, e := range entries {
		fmt.Printf("%s  %-28s  %s",
			e.TS.Local().Format("2006-01-02 15:04:05"),
			e.Project, e.Event)
		if e.Detail != nil {
			if d, ok := e.Detail["exit_code"]; ok {
				fmt.Printf("  (exit=%v)", d)
			}
		}
		fmt.Println()
	}
	return 0
}

// ----- sessions (Claude session history) ----------------------------

// cmdSessions lists a project's Claude Code sessions, or with --view
// tails the most recent transcript. Project pattern resolves against
// commandem's own registry (same path as `commandem check`).
// maxGraphNodes bounds the combined --all graph so the O(n^2) similarity pass
// stays cheap across a whole portfolio of sessions.
const maxGraphNodes = 500

// gatherSessionData reads one project's graph-ready sessions across ALL agents
// (claude + codex + gemini), tagged with Source and Project, with probe/canary
// and one-shot fragments filtered. Returns the data and the skipped count.
func gatherSessionData(cfg registry.ProjectConfig) ([]sessiongraph.SessionData, int) {
	var data []sessiongraph.SessionData
	skipped := 0
	cs, _ := claude.Sessions(cfg.WorkingDir)
	for _, s := range cs {
		sd, perr := sessiongraph.ParseSession(s.Path, s.ID)
		if perr != nil {
			continue
		}
		if s.Messages < sessiongraph.MinGraphMessages || sessiongraph.IsProbe(sd.Title) {
			skipped++
			continue
		}
		sd.Source = "claude"
		sd.Project = cfg.Name
		data = append(data, sd)
	}
	for _, src := range []func(string) ([]sessiongraph.SessionData, error){
		codex.Sessions, gemini.Sessions,
	} {
		more, _ := src(cfg.WorkingDir)
		for _, sd := range more {
			if sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Project = cfg.Name
			data = append(data, sd)
		}
	}
	return data, skipped
}

// cmdSessionsGraphAll builds ONE combined graph across every registered
// project's sessions (all agents). The payoff is the CROSS-project similarity
// edges: conversations about the same thing in different repos / different
// agents, surfaced in one map.
func cmdSessionsGraphAll(jsonOut, dot, analyze bool, model string) int {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no projects in the registry (run `commandem scan` or `commandem import`).")
		return 1
	}

	var data []sessiongraph.SessionData
	withSessions := 0
	truncated := false
	for i := range configs {
		d, _ := gatherSessionData(configs[i])
		if len(d) > 0 {
			withSessions++
		}
		data = append(data, d...)
		if len(data) >= maxGraphNodes {
			data = data[:maxGraphNodes]
			truncated = true
			break
		}
	}

	branches, _ := sessiongraph.Load()
	var embedFn func(string) ([]float32, error)
	if memory.EmbedAvailable() {
		embedFn = func(t string) ([]float32, error) { return memory.Embed(context.Background(), t) }
	}
	g := sessiongraph.Generate("", data, branches, embedFn) // "" -> per-node project

	if analyze {
		return analyzeSessionGraph(g, model)
	}

	switch {
	case jsonOut:
		return emitJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges, "truncated": truncated})
	case dot:
		fmt.Print(sessiongraph.DOT(g))
		return 0
	}

	// Text: a summary + the CROSS-project related pairs (the unique insight).
	bySource := map[string]int{}
	nodeByID := map[string]sessiongraph.Node{}
	for _, nd := range g.Nodes {
		bySource[nd.Source]++
		nodeByID[nd.ID] = nd
	}
	note := ""
	if truncated {
		note = fmt.Sprintf(" (capped at %d)", maxGraphNodes)
	}
	fmt.Printf("Combined session graph: %d project(s) with sessions, %d nodes%s "+
		"(claude %d, codex %d, gemini %d), %d edges.\n",
		withSessions, len(g.Nodes), note, bySource["claude"], bySource["codex"], bySource["gemini"], len(g.Edges))

	type pair struct {
		a, b sessiongraph.Node
		w    float64
	}
	var cross []pair
	for _, e := range g.Edges {
		if e.Kind != "similar" {
			continue
		}
		a, b := nodeByID[e.Parent], nodeByID[e.Child]
		if a.Project == "" || a.Project == b.Project {
			continue // same project (or untagged)
		}
		// Skip near-identical titles: a templated prompt repeated across repos
		// ("we moved the project...") is a duplicate, not an insight.
		if strings.EqualFold(shorten(a.Title, 32), shorten(b.Title, 32)) {
			continue
		}
		cross = append(cross, pair{a, b, e.Weight})
	}
	sort.Slice(cross, func(i, j int) bool { return cross[i].w > cross[j].w })
	if len(cross) == 0 {
		fmt.Println("\n(no cross-project related conversations found)")
		return 0
	}
	fmt.Println("\nRelated conversations across DIFFERENT projects:")
	for i, p := range cross {
		if i >= 20 {
			fmt.Printf("  ... and %d more\n", len(cross)-20)
			break
		}
		fmt.Printf("  [%s] %s  ~  [%s] %s  (%.2f)\n",
			p.a.Project, shorten(p.a.Title, 40), p.b.Project, shorten(p.b.Title, 40), p.w)
	}
	return 0
}

// analyzeSessionGraph runs an LLM over the combined cross-project session graph
// and prints a concise, actionable markdown analysis: themes that span repos,
// projects solving similar problems, and consolidation/coordination
// opportunities. The graph's payoff is exactly the cross-project similarity a
// per-node view can't summarize, so this turns the raw map into insight.
func analyzeSessionGraph(g sessiongraph.Graph, model string) int {
	titlesByProject := map[string][]string{}
	nodeByID := map[string]sessiongraph.Node{}
	for _, nd := range g.Nodes {
		nodeByID[nd.ID] = nd
		if nd.Project != "" && nd.Title != "" {
			titlesByProject[nd.Project] = append(titlesByProject[nd.Project], nd.Title)
		}
	}
	if len(titlesByProject) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no project sessions to analyze.")
		return 1
	}

	// Cross-project similar pairs (the unique signal), strongest first.
	type xp struct {
		ap, at, bp, bt string
		w              float64
	}
	var cross []xp
	for _, e := range g.Edges {
		if e.Kind != "similar" {
			continue
		}
		a, b := nodeByID[e.Parent], nodeByID[e.Child]
		if a.Project == "" || a.Project == b.Project {
			continue
		}
		if strings.EqualFold(shorten(a.Title, 32), shorten(b.Title, 32)) {
			continue
		}
		cross = append(cross, xp{a.Project, a.Title, b.Project, b.Title, e.Weight})
	}
	sort.Slice(cross, func(i, j int) bool { return cross[i].w > cross[j].w })

	var sb strings.Builder
	sb.WriteString("You are analyzing one developer's coding work across multiple projects, ")
	sb.WriteString("reconstructed from their AI coding sessions (claude/codex/gemini).\n\n")
	sb.WriteString("Session topics per project:\n")
	projs := make([]string, 0, len(titlesByProject))
	for p := range titlesByProject {
		projs = append(projs, p)
	}
	sort.Strings(projs)
	for _, p := range projs {
		ts := titlesByProject[p]
		if len(ts) > 12 {
			ts = ts[:12]
		}
		sb.WriteString(fmt.Sprintf("- %s: %s\n", p, strings.Join(ts, "; ")))
	}
	if len(cross) > 0 {
		sb.WriteString("\nConversations that are SIMILAR across DIFFERENT projects (strongest first):\n")
		for i, c := range cross {
			if i >= 25 {
				break
			}
			sb.WriteString(fmt.Sprintf("- [%s] %s ~ [%s] %s\n", c.ap, shorten(c.at, 50), c.bp, shorten(c.bt, 50)))
		}
	}
	sb.WriteString("\nWrite a concise, actionable analysis in markdown (under ~250 words):\n")
	sb.WriteString("1. **Cross-cutting themes** -- recurring problems/patterns showing up in multiple repos.\n")
	sb.WriteString("2. **Related work** -- which projects are solving similar problems (could share code/approach).\n")
	sb.WriteString("3. **Opportunities** -- concrete consolidation, shared-library extraction, or coordination worth doing.\n")
	sb.WriteString("Be specific to the projects/topics above; skip generic advice.\n")

	provider, err := llm.Resolve(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure its CLI/credentials, or pass --model).\n", provider.Name())
		return 1
	}
	out, err := provider.Query(sb.String(), 1200)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: analysis failed: %v\n", err)
		return 1
	}
	fmt.Println(strings.TrimSpace(out))
	return 0
}

func cmdSessions(cmd *cobra.Command, args []string) int {
	view, _ := cmd.Flags().GetBool("view")
	sessionID, _ := cmd.Flags().GetString("session")
	nStr, _ := cmd.Flags().GetString("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	graph, _ := cmd.Flags().GetBool("graph")
	dot, _ := cmd.Flags().GetBool("dot")
	all, _ := cmd.Flags().GetBool("all")
	analyze, _ := cmd.Flags().GetBool("analyze")
	model, _ := cmd.Flags().GetString("model")

	n, err := strconv.Atoi(nStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --n %q: %v\n", nStr, err)
		return 2
	}

	// --graph --all: one combined graph across EVERY registered project's
	// sessions (all agents) -- no pattern needed.
	if graph && all {
		return cmdSessionsGraphAll(jsonOut, dot, analyze, model)
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem sessions` requires a single project pattern (or --graph --all).")
		return 2
	}
	pattern := args[0]

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"commandem: no projects in commandem registry (%s).\n"+
				"commandem: run `commandem scan` (or `commandem import`) to register projects.\n",
			registry.Dir())
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	sessions, err := claude.Sessions(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading sessions for %s: %v\n", cfg.Name, err)
		return 1
	}

	// --graph: the session graph for this project -- a "Loom". It PROCESSES the
	// existing session transcripts (sessiongraph.Generate) into nodes + edges:
	// branch edges (recorded lineage + shared-uuid-prefix inference) and similar
	// edges (cosine over session summaries when an embed model is configured,
	// else keyword overlap). text | dot | json.
	if graph {
		data, skipped := gatherSessionData(*cfg)
		branches, _ := sessiongraph.Load()
		var embedFn func(string) ([]float32, error)
		if memory.EmbedAvailable() {
			embedFn = func(t string) ([]float32, error) { return memory.Embed(context.Background(), t) }
		}
		g := sessiongraph.Generate(cfg.Name, data, branches, embedFn)
		switch {
		case jsonOut:
			return emitJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges})
		case dot:
			fmt.Print(sessiongraph.DOT(g))
		default:
			note := ""
			if skipped > 0 {
				note = fmt.Sprintf(" (%d trivial/probe session(s) skipped)", skipped)
			}
			fmt.Printf("Session graph for %s (%d sessions%s):\n%s", cfg.Name, len(data), note, sessiongraph.Text(g))
		}
		return 0
	}

	if len(sessions) == 0 {
		fmt.Printf("No Claude sessions for %s (%s).\n", cfg.Name, cfg.WorkingDir)
		return 0
	}

	// --ledger: show the compaction re-seed ledger (phase 31 P2) for a session
	// -- the durable facts recovered across auto-compacts, injected into the
	// next turn. A plain markdown file the user can edit (path printed).
	if ledger, _ := cmd.Flags().GetBool("ledger"); ledger {
		target := sessions[0]
		if sessionID != "" {
			found := false
			for _, s := range sessions {
				if s.ID == sessionID {
					target, found = s, true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr, "commandem: no session %q for %s.\n", sessionID, cfg.Name)
				return 1
			}
		}
		body, lerr := reseed.Load(target.ID)
		if lerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading ledger: %v\n", lerr)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{
				"session": target.ID, "path": reseed.Path(target.ID), "ledger": body,
			})
		}
		if strings.TrimSpace(body) == "" {
			fmt.Printf("No re-seed ledger for session %s.\n"+
				"(It fills in only after a context compaction, and needs a free on-device/local model.)\n",
				shortID(target.ID))
			return 0
		}
		fmt.Printf("Re-seed ledger for %s (session %s):\n\n%s\n\nEdit: %s\n",
			cfg.Name, shortID(target.ID), strings.TrimRight(body, "\n"), reseed.Path(target.ID))
		return 0
	}

	if view {
		turns := n
		if turns == 0 {
			turns = 20
		}
		latest := sessions[0]
		if sessionID != "" {
			found := false
			for _, s := range sessions {
				if s.ID == sessionID {
					latest = s
					found = true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr,
					"commandem: no session %q for %s.\n", sessionID, cfg.Name)
				return 1
			}
		}
		tr, err := claude.Transcript(latest.Path, turns)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading transcript: %v\n", err)
			return 1
		}
		printSessionTranscript(cfg.Name, latest, tr, jsonOut)
		return 0
	}

	printSessionsList(cfg.Name, pattern, sessions, n, jsonOut)
	return 0
}

// printSessionTranscript renders a single session's transcript turns.
func printSessionTranscript(projectName string, s claude.Session, tr []claude.Turn, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		for _, t := range tr {
			_ = enc.Encode(t)
		}
		return
	}
	title := s.Title
	if title == "" {
		title = "(untitled)"
	}
	fmt.Printf("%s - session %s - %q (%d turns shown)\n\n",
		projectName, shortID(s.ID), title, len(tr))
	for _, t := range tr {
		who := t.Role
		if who == "assistant" {
			who = "claude"
		}
		fmt.Printf("[%s] %s\n", who, t.Text)
	}
}

// printSessionsList renders the session listing (table or JSON).
func printSessionsList(projectName, pattern string, sessions []claude.Session, n int, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(sessions)
		return
	}
	limit := len(sessions)
	if n > 0 && n < limit {
		limit = n
	}
	fmt.Printf("Claude sessions for %s (%d total):\n\n", projectName, len(sessions))
	for _, s := range sessions[:limit] {
		ago := "?"
		if !s.LastActivity.IsZero() {
			ago = rules.CompactSince(time.Since(s.LastActivity)) + " ago"
		}
		title := s.Title
		if title == "" {
			title = "(untitled)"
		}
		fmt.Printf("  %s  %-10s  %3d msgs  %s\n",
			shortID(s.ID), ago, s.Messages, title)
	}
	if limit < len(sessions) {
		fmt.Printf("\n  ... %d older (raise --n to see more)\n", len(sessions)-limit)
	}
	fmt.Printf("\nView the latest: commandem sessions %s --view\n", pattern)
}

// shortID trims a session UUID to its first segment for compact display.
func shortID(id string) string {
	if i := strings.IndexByte(id, '-'); i > 0 {
		return id[:i]
	}
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ----- init / add (project manifest contract) -----------------------

// cmdInit scaffolds a polaris.toml manifest in a project repo so it
// can "adopt the format" with one command. Refuses to clobber an
// existing manifest unless --force. The manifest is the authoritative
// self-description (see SPEC.md); `commandem add` materializes it into
// the central registry.
func cmdInit(cmd *cobra.Command, args []string) int {
	nameFlag, _ := cmd.Flags().GetString("name")
	force, _ := cmd.Flags().GetBool("force")

	target := "."
	if len(args) == 1 {
		target = args[0]
	} else if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem init` takes at most one path.")
		return 2
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	manifestPath := registry.ManifestPath(abs)
	if _, err := os.Stat(manifestPath); err == nil && !force {
		fmt.Fprintf(os.Stderr,
			"commandem: %s already exists (use --force to overwrite).\n", manifestPath)
		return 1
	}
	projName := nameFlag
	if projName == "" {
		projName = filepath.Base(abs)
	}
	content := fmt.Sprintf(registry.ManifestTemplate, projName, abs)
	if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write manifest: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: wrote %s\n", manifestPath)
	fmt.Println("commandem: edit it (uncomment a mode), then `commandem add " + target + "`.")
	return 0
}

// cmdAdd reads a project's in-repo polaris.toml, validates it against
// the SPEC contract, and materializes it into the central registry.
// Idempotent - re-run to re-sync after editing the manifest.
func cmdAdd(args []string) int {
	flagSet := flag.NewFlagSet("add", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem add <path>")
		fmt.Fprintln(flagSet.Output(),
			"  Reads <path>/polaris.toml, validates, registers it. Re-run to re-sync.")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem add` requires a project path.")
		return 2
	}
	abs, err := filepath.Abs(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := registry.LoadManifest(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		if _, statErr := os.Stat(registry.ManifestPath(abs)); statErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: run `commandem init %s` first to create one.\n", abs)
		}
		return 1
	}
	out, err := registry.Register(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Drop the snapshot cache so a running `commandem stream` (the menubar
	// sidebar) re-reads the registry on its next tick and the new project
	// appears immediately, instead of waiting out the cache TTL.
	cache.Invalidate()
	mode := "observe-only"
	switch {
	case cfg.IsPeriodic():
		mode = "periodic"
	case cfg.IsLongRunning():
		mode = "long-running"
	}
	fmt.Printf("commandem: registered %q (%s) -> %s\n", cfg.Name, mode, out)
	fmt.Println("commandem: `commandem status` will now include it.")
	return 0
}

// cmdRemove un-tracks a project: deletes its materialized registry
// entry. It deliberately does NOT delete the project's in-repo
// polaris.toml (the source of truth, SPEC §1) - re-add anytime with
// `commandem add <path>`. The pattern resolves against the registry
// like ack/snooze/ask, so a prefix works. Deletion keys off the
// resolved config's ConfigPath (the exact file it loaded from), not a
// slug recomputed from the name - the registry filename can drift from
// Slug(name) and a slug-only remove silently missed those files.
func cmdRemove(args []string) int {
	flagSet := flag.NewFlagSet("remove", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem remove <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Un-tracks the project (deletes its registry entry). The in-repo")
		fmt.Fprintln(flagSet.Output(),
			"  polaris.toml is untouched; re-add with `commandem add <path>`.")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem remove` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	// Prefer the exact file the config loaded from; fall back to a
	// name-based remove only if ConfigPath is somehow unset.
	var (
		out string
		err error
	)
	if cfg.ConfigPath != "" {
		out, err = registry.RemoveByPath(cfg.ConfigPath)
	} else {
		out, err = registry.Remove(cfg.Name)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cache.Invalidate() // refresh a running stream/sidebar promptly (see cmdAdd)
	fmt.Printf("commandem: removed %q from the registry (%s).\n", cfg.Name, out)
	fmt.Printf("commandem: in-repo polaris.toml untouched; re-add with `commandem add %s`.\n",
		cfg.WorkingDir)
	return 0
}

// ----- run / stop (phase 15a: process control) ----------------------

// logSlug sanitizes a project name into a filesystem-safe token for
// the run-log filename.
func logSlug(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		default:
			return '-'
		}
	}, name)
}

// resolveConfig resolves a project pattern against commandem's registry,
// mirroring cmdCheck. Returns nil + an exit code on any failure.
func resolveConfig(pattern string) (*registry.ProjectConfig, int) {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"commandem: no projects in commandem registry (%s).\n"+
				"commandem: run `commandem scan` (or `commandem import`) to register projects.\n",
			registry.Dir())
		return nil, 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	return cfg, 0
}

// cmdRun starts a project's run_command detached, in its own process
// group so it survives commandem exiting. Output goes to a commandem
// run-log. This is an explicit verb - never daemon-triggered.
func cmdRun(args []string) int {
	flagSet := flag.NewFlagSet("run", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem run <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Starts the matched project's run_command detached in its")
		fmt.Fprintln(flagSet.Output(),
			"  working_dir. Output -> ~/Library/Logs/polaris-run-<slug>.log.")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem run` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.RunCommand) == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: %s has no run_command in its manifest (%s).\n"+
				"commandem: add `run_command = \"...\"` and `commandem add` to re-sync.\n",
			cfg.Name, cfg.ConfigPath)
		return 2
	}

	pid, logPath, err := startDetachedRun(cfg, cfg.RunCommand)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: failed to start %s: %v\n", cfg.Name, err)
		return 1
	}
	fmt.Printf("commandem: started %s (pid %d, detached).\n", cfg.Name, pid)
	fmt.Printf("commandem: output -> %s\n", logPath)
	if cfg.ProcessPattern != "" {
		fmt.Printf("commandem: track with `commandem status`; stop with `commandem stop %s`.\n", rest[0])
	}
	return 0
}

// startDetachedRun launches `command` via /bin/sh -c in the project's
// working_dir, detached in its own process group so it outlives the
// commandem CLI, with stdout+stderr appended to the project's commandem
// run-log. Shared by `commandem run` (run_command) and `commandem next`
// (the dequeued queue_file line). Returns the pid and log path.
func startDetachedRun(cfg *registry.ProjectConfig, command string) (int, string, error) {
	logDir := support.LogDir()
	if logDir == "" {
		if _, herr := os.UserHomeDir(); herr != nil {
			return 0, "", fmt.Errorf("cannot determine home dir for run-log: %w", herr)
		}
		return 0, "", errors.New("cannot determine home dir for run-log")
	}
	_ = os.MkdirAll(logDir, 0o755)
	logPath := filepath.Join(logDir, "polaris-run-"+logSlug(cfg.Name)+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, "", fmt.Errorf("cannot open run-log: %w", err)
	}
	defer lf.Close()
	fmt.Fprintf(lf, "\n=== commandem run %s @ %s ===\n%s\n",
		cfg.Name, time.Now().Format(time.RFC3339), command)

	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = cfg.WorkingDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	// Own process group so the job outlives the commandem CLI exiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, "", err
	}
	pid := cmd.Process.Pid
	// Release: we don't wait. Reap nothing - it's its own group leader.
	_ = cmd.Process.Release()
	return pid, logPath, nil
}

// dequeueQueueLine takes raw queue_file content and returns the first
// runnable line (trimmed), the rewritten content with exactly that
// line removed (every other line byte-preserved), and ok=false when
// nothing is queued. Blank lines and `#` comments are skipped as
// entries but preserved in the rewrite. Pure + unit-tested.
func dequeueQueueLine(content string) (item, rest string, ok bool) {
	lines := strings.Split(content, "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		remaining := append(append([]string{}, lines[:i]...), lines[i+1:]...)
		return t, strings.Join(remaining, "\n"), true
	}
	return "", content, false
}

// cmdNext dequeues the next entry from a project's queue_file and
// starts it detached (same mechanism as `commandem run`). The dequeue
// is committed (file rewritten atomically) BEFORE the process starts:
// a crash in between loses one queued item rather than risking a
// double-run - the safer failure direction. No cross-process lock
// (single-user CLI); concurrent `commandem next` is last-writer-wins on
// the rewrite, documented not guarded. Explicit verb; never
// daemon-triggered.
func cmdNext(args []string) int {
	flagSet := flag.NewFlagSet("next", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem next <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Dequeues the next line from the project's queue_file and")
		fmt.Fprintln(flagSet.Output(),
			"  starts it detached (like `commandem run`). Blank/# lines skipped.")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem next` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.QueueFile) == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: %s has no queue_file in its manifest (%s).\n",
			cfg.Name, cfg.ConfigPath)
		return 2
	}
	qpath := cfg.QueueFile
	if !filepath.IsAbs(qpath) {
		qpath = filepath.Join(cfg.WorkingDir, qpath)
	}
	raw, err := os.ReadFile(qpath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("commandem: %s queue is empty (no %s).\n", cfg.Name, qpath)
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: cannot read queue_file %s: %v\n", qpath, err)
		return 1
	}
	item, remaining, ok := dequeueQueueLine(string(raw))
	if !ok {
		fmt.Printf("commandem: %s queue is empty (nothing runnable in %s).\n",
			cfg.Name, qpath)
		return 0
	}
	// Commit the dequeue before starting (atomic tmp+rename).
	if err := brief.AtomicWrite(qpath, []byte(remaining)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: failed to update queue_file: %v\n", err)
		return 1
	}
	pid, logPath, err := startDetachedRun(cfg, item)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: dequeued %q but failed to start: %v\n"+
				"commandem: it was removed from the queue; re-add it manually if needed.\n",
			item, err)
		return 1
	}
	fmt.Printf("commandem: started next for %s: %s (pid %d, detached).\n",
		cfg.Name, item, pid)
	fmt.Printf("commandem: output -> %s\n", logPath)
	return 0
}

// cmdStop kills a long-running project's process, identified by its
// manifest process_pattern (the same pattern the longrun source uses
// to detect liveness). Explicit verb; never daemon-triggered.
func cmdStop(args []string) int {
	flagSet := flag.NewFlagSet("stop", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem stop <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Kills the matched project's process (by manifest process_pattern).")
		flagSet.PrintDefaults()
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem stop` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.ProcessPattern) == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: %s has no process_pattern (not a long-running project); nothing to stop.\n",
			cfg.Name)
		return 2
	}

	pgrep := exec.Command("pgrep", "-f", cfg.ProcessPattern)
	out, _ := pgrep.Output()
	pids := strings.Fields(strings.TrimSpace(string(out)))
	if len(pids) == 0 {
		fmt.Printf("commandem: %s is not running (no process matches %q).\n",
			cfg.Name, cfg.ProcessPattern)
		return 0
	}
	kill := append([]string{"-TERM"}, pids...)
	if err := exec.Command("kill", kill...).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: kill failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: sent SIGTERM to %s (pid %s).\n",
		cfg.Name, strings.Join(pids, ", "))
	return 0
}

// checkHealthy gates agent-spawning verbs (ask / approve / enqueue)
// on the project's most recent check_command result. Refusing to
// dispatch a claude run against a project whose build is already
// broken closes the most common autonomous-agent footgun: editing
// against a baseline the user themselves can't compile. Bypass with
// --force when the user has read the failure and still wants to
// proceed (e.g. asking the agent to fix the very thing that's
// failing). No-op for projects without a check_command.
func checkHealthy(name string, force bool) error {
	if force {
		return nil
	}
	store, err := checks.LoadStore()
	if err != nil {
		// Missing/unreadable store is not a failure -- treat as "no
		// signal" rather than blocking the verb. The user can still
		// see the dock badge / menubar attention bucket; we just
		// don't add a second nag here.
		return nil
	}
	rep := store.Get(name)
	if rep == nil || rep.AllOK() {
		return nil
	}
	var failing []string
	for _, r := range rep.Results {
		if !r.OK {
			failing = append(failing, r.Name)
		}
	}
	detail := strings.Join(failing, ", ")
	if detail == "" {
		detail = "(unknown check)"
	}
	return fmt.Errorf("commandem: %s has failing checks: %s.\n"+
		"  See `commandem status` / `commandem check %s` for details, or "+
		"pass --force to dispatch anyway (e.g. asking the agent to "+
		"fix exactly this).", name, detail, name)
}

// ----- ask / approve (phase 15b: agent orchestration, dry-run-first) -

// cmdAsk runs a headless Claude agent against a project. Default
// --mode plan is read-only dry-run-first: Claude proposes, changes
// nothing, the plan is stored, and an explicit `commandem approve`
// executes it. Non-plan modes (acceptEdits/dontAsk/bypassPermissions)
// are the user's explicit "approve in advance" path - they execute
// immediately with no approve step. Flags precede positionals
// (stdlib flag): commandem ask --mode plan <pattern> <task...>
func cmdAsk(cmd *cobra.Command, args []string) int {
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	force, _ := cmd.Flags().GetBool("force")
	useWorktree, _ := cmd.Flags().GetBool("worktree")
	useSeed, _ := cmd.Flags().GetBool("seed")

	mode := resolveModeCobra(cmd, "plan")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"commandem: invalid --mode %q (%s).\n", mode, agents.ModesHelp())
		return 2
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem ask [--mode M] <pattern> <task...>")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	task := strings.Join(args[1:], " ")

	promptTask := task
	if useSeed {
		stateSeed := buildStateSeed(cfg)
		memorySeed, n := buildMemorySeed(task, 5)
		var prefix strings.Builder
		if stateSeed != "" {
			prefix.WriteString(stateSeed)
			fmt.Printf("commandem: seeded the run with live project state.\n")
		}
		if n > 0 {
			prefix.WriteString(memorySeed)
			fmt.Printf("commandem: seeded the run with %d cross-project lesson(s).\n", n)
		}
		if prefix.Len() > 0 {
			promptTask = prefix.String() + "\n--- GOAL ---\n" + task
		}
	}

	// --worktree: isolate the run in a throwaway git worktree on a fresh branch.
	// Same isolation as autopilot --worktree; meaningful for write modes.
	var wt *worktree.Worktree
	runDir := cfg.WorkingDir
	if useWorktree {
		w, werr := worktree.Create(cfg.WorkingDir, "ask-"+cfg.Name, time.Now().Format("20060102-150405"))
		if werr != nil {
			fmt.Fprintf(os.Stderr, "commandem: --worktree: %v\n", werr)
			return 1
		}
		wt = w
		runDir = w.Dir
		fmt.Printf("commandem: isolated run in %s (branch %s)\n", w.Dir, w.Branch)
	}

	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	now := time.Now().UTC()
	st := &agents.State{Project: cfg.Name, Task: task, Model: model, Effort: effort, CreatedAt: now}
	// Record Running before the (blocking) subprocess so a concurrent
	// `commandem status` in another terminal sees the agent in flight.
	st.Phase = agents.Running
	_ = agentStore.Set(st)

	if mode == "plan" {
		fmt.Printf("commandem: planning (read-only) for %s - this consumes Claude quota...\n", cfg.Name)
	} else {
		fmt.Printf("commandem: running agent on %s in --mode %s (autonomous, no approve step)...\n", cfg.Name, mode)
	}
	// Cancellable: Ctrl-C / SIGTERM aborts the in-flight claude
	// instead of orphaning it (the old context.Background() couldn't).
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	out, _, runErr := agents.Run(ctx, runDir, promptTask, mode, model, effort, resolveMemLimit(cfg))
	if runErr != nil {
		if wt != nil {
			_ = wt.Discard()
		}
		st.Phase = agents.Failed
		st.Err = runErr.Error()
		_ = agentStore.Set(st)
		fmt.Fprintf(os.Stderr, "commandem: agent failed: %v\n", runErr)
		return 1
	}
	if mode == "plan" {
		if wt != nil {
			presentWorktree(wt, "commandem ask run") // plan is read-only; will almost always discard
		}
		st.Plan = out
		st.Phase = agents.Planned
		if serr := agentStore.Set(st); serr != nil {
			// The plan is printed below, but `commandem approve` reads it back
			// from here -- if this write is lost, approve silently can't find it.
			fmt.Fprintf(os.Stderr, "commandem: warning: could not persist plan (%v); `commandem approve` won't find it\n", serr)
		}
		fmt.Printf("\n--- proposed plan (%s) ---\n%s\n\n", cfg.Name, out)
		fmt.Printf("commandem: review above, then `commandem approve %s` to execute.\n", args[0])
		return 0
	}
	if wt != nil {
		presentWorktree(wt, "commandem ask run")
	}
	st.Plan = out
	st.Phase = agents.Executed
	_ = agentStore.Set(st)
	fmt.Printf("\n--- agent output (%s, --mode %s) ---\n%s\n", cfg.Name, mode, out)
	return 0
}

// cmdApprove executes the plan a prior `commandem ask` (plan mode)
// stored, this time with write permission (acceptEdits). Requires a
// project whose recorded agent task is still in the Planned phase -
// the dry-run-first gate: nothing executes that wasn't planned and
// explicitly approved.
func cmdApprove(cmd *cobra.Command, args []string) int {
	allRuns, _ := cmd.Flags().GetBool("all")
	runID, _ := cmd.Flags().GetString("run")
	force, _ := cmd.Flags().GetBool("force")

	// AgentRun aggregated-approval path (runner output). The legacy
	// single-pattern State path below is byte-unchanged.
	if allRuns || runID != "" {
		return approveRuns(allRuns, runID)
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem approve` requires a single project pattern (or --run/--all).")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	st := agentStore.Get(cfg.Name)
	if st == nil {
		fmt.Fprintf(os.Stderr, "commandem: no agent task recorded for %s - run `commandem ask` first.\n", cfg.Name)
		return 1
	}
	if st.Phase != agents.Planned {
		fmt.Fprintf(os.Stderr,
			"commandem: %s agent task is %q, not 'planned' - nothing to approve.\n",
			cfg.Name, st.Phase)
		return 1
	}
	fmt.Printf("commandem: executing approved plan for %s (write permission)...\n", cfg.Name)
	st.Phase = agents.Running
	_ = agentStore.Set(st)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	out, _, runErr := agents.Execute(ctx, cfg.WorkingDir, st.Task, "", st.Model, st.Effort, resolveMemLimit(cfg))
	if runErr != nil {
		st.Phase = agents.Failed
		st.Err = runErr.Error()
		_ = agentStore.Set(st)
		fmt.Fprintf(os.Stderr, "commandem: execute failed: %v\n", runErr)
		return 1
	}
	st.Phase = agents.Executed
	st.Err = ""
	_ = agentStore.Set(st)
	fmt.Printf("\n--- agent output (%s) ---\n%s\n", cfg.Name, out)
	return 0
}

// ----- ui (phase 13: interactive terminal UI) -----------------------

// cmdUI runs the SSH-friendly interactive TUI. In-process consumer:
// the fetch closure calls snapshot.Fetch + rules directly (no stream
// parsing); dispatch shells back to this same binary so the TUI need
// not import internal/actions. Refuses non-TTY stdout so
// `commandem ui | cat` / non-interactive ssh degrades cleanly to a
// message instead of a crash.
func cmdUI(cmd *cobra.Command, _ []string) int {
	intervalStr, _ := cmd.Flags().GetString("interval")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}

	if fi, _ := os.Stdout.Stat(); fi == nil || fi.Mode()&os.ModeCharDevice == 0 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem ui` needs an interactive terminal. Use `commandem status` for non-interactive output.")
		return 1
	}

	fetch := func(ctx context.Context) ([]tui.Row, error) {
		snap, err := snapshot.Fetch(ctx)
		if err != nil {
			return nil, err
		}
		st, _ := loadState()
		if st == nil {
			st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
		}
		now := time.Now()
		var rows []tui.Row
		for _, p := range snap.Projects {
			if muted, _ := isMuted(p, st, now); muted {
				continue
			}
			r := tui.Row{
				Name:       p.Name,
				Bucket:     rules.Bucket(p),
				Summary:    projectStateSummary(p),
				Tags:       rules.Tags(p),
				Group:      p.Group,
				Action:     rules.Suggest(p),
				WorkingDir: p.WorkingDir,
			}
			if p.Git != nil {
				r.GitBranch = p.Git.Branch
				r.GitDirty = p.Git.Dirty
				r.GitAhead = p.Git.Ahead
				r.GitBehind = p.Git.Behind
			}
			for _, cr := range p.CheckResults {
				status := "ok"
				if !cr.OK {
					status = "FAIL"
				}
				r.CheckResults = append(r.CheckResults, cr.Name+": "+status)
			}
			rows = append(rows, r)
		}
		return rows, nil
	}

	self, exErr := os.Executable()
	if exErr != nil {
		self = "polaris"
	}
	dispatch := func(action, project string) error {
		out, err := exec.Command(self, action, project).CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("%s", msg)
		}
		return nil
	}

	if err := tui.Run(tui.New(fetch, dispatch, interval)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: tui: %v\n", err)
		return 1
	}
	return 0
}

// ----- sync (phase 12: one-way export to a sink) --------------------

// cmdSync pushes commandem's current per-project status to a downstream
// sink. STRICTLY ONE-WAY and contractual (SPEC §6): the sink is never
// read back into commandem state. Only target today: notion. Flags
// follow the target (stdlib flag quirk): commandem sync notion --dry-run
func cmdSync(cmd *cobra.Command, args []string) int {
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem sync <notion|linear> [flags]")
		return 2
	}
	target := args[0]
	switch target {
	case "notion":
		// fall through to existing notion logic below
	case "linear":
		return cmdLinearSync(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown sync target %q (supported: notion, linear)\n", target)
		return 2
	}

	var cfg notionsink.Config
	if !dryRun {
		c, err := notionsink.LoadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		cfg = c
	}

	ctx := context.Background()
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	st, _ := loadState()
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()
	var rows []notionsink.Row
	for _, p := range snap.Projects {
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		rows = append(rows, notionsink.Row{
			Name:       p.Name,
			State:      rules.Bucket(p),
			Action:     rules.Suggest(p),
			WorkingDir: p.WorkingDir,
		})
	}
	if len(rows) == 0 {
		fmt.Println("commandem: nothing to sync (no unmuted projects).")
		return 0
	}

	logf := func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, "commandem: notion: "+format+"\n", a...)
	}
	r, err := notionsink.Push(ctx, cfg, rows, dryRun, logf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if dryRun {
		fmt.Printf("commandem: dry-run - %d project(s) would be upserted to Notion.\n", len(rows))
		return 0
	}
	fmt.Printf("commandem: notion sync done - %d created, %d updated, %d failed.\n",
		r.Created, r.Updated, r.Failed)
	if r.Failed > 0 {
		return 1
	}
	return 0
}
