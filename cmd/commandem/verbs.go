package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/mergedriver"
	"github.com/CommandemAI/commandem/internal/policy"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/gates"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/support"
	notionsink "github.com/CommandemAI/commandem/internal/sync/notion"
	"github.com/CommandemAI/commandem/internal/tui"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/worktree"
	"github.com/spf13/cobra"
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
// project. Precedence: per-project mem_limit_mb (commandem.toml) > global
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
	if cmd.Flags().Changed("shell-session") {
		return cmdTerminalSession(cmd, args)
	}
	if cmd.Flags().Changed("session-id") || cmd.Flags().Changed("fleet") {
		fmt.Fprintln(os.Stderr, "commandem: session-id and fleet require shell-session")
		return 2
	}

	useClaude, _ := cmd.Flags().GetBool("claude")
	useCode, _ := cmd.Flags().GetBool("code")
	useTerminal, _ := cmd.Flags().GetBool("terminal")
	usePathem, _ := cmd.Flags().GetBool("pathem")
	agentFlag, _ := cmd.Flags().GetString("agent")
	listAgents, _ := cmd.Flags().GetBool("list-agents")
	cloudTask, _ := cmd.Flags().GetString("cloud")
	useTeleport, _ := cmd.Flags().GetBool("teleport")

	// --list-agents is a readout mode: print the registry + availability and
	// exit (no project pattern needed).
	if listAgents {
		return printAgents()
	}

	count := 0
	for _, b := range []bool{useClaude, useCode, useTerminal, usePathem} {
		if b {
			count++
		}
	}
	if count > 1 {
		fmt.Fprintln(os.Stderr, "commandem: --claude, --code, --terminal, --pathem are mutually exclusive.")
		return 2
	}
	// --agent picks the coding agent; --code/--terminal/--pathem pick a non-agent
	// target, so they don't combine. --claude is shorthand for --agent claude.
	if agentFlag != "" && (useCode || useTerminal || usePathem) {
		fmt.Fprintln(os.Stderr, "commandem: --agent doesn't apply with --code/--terminal/--pathem.")
		return 2
	}
	if useClaude && agentFlag != "" {
		fmt.Fprintln(os.Stderr, "commandem: --claude and --agent are mutually exclusive (--claude == --agent claude).")
		return 2
	}
	if useClaude {
		agentFlag = "claude"
	}
	// --cloud and --teleport pick a REMOTE target (Anthropic's cloud
	// infrastructure, not any local dispatch primitive), so neither combines
	// with any other --open target, with each other, or with --agent.
	if cloudTask != "" && useTeleport {
		fmt.Fprintln(os.Stderr, "commandem: --cloud and --teleport are mutually exclusive.")
		return 2
	}
	if (cloudTask != "" || useTeleport) && (count > 0 || agentFlag != "") {
		fmt.Fprintln(os.Stderr, "commandem: --cloud/--teleport don't combine with --claude/--code/--terminal/--pathem/--agent.")
		return 2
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

	// A Mission ref (<project>@m-id, or the legacy <project>#<n>) opens it to
	// that project's Roadmap tab, at the mission, in the running app (launching it
	// if needed). ParseRef's strict ID/position grammar keeps ordinary project
	// patterns untouched.
	if ref, ok := roadmap.ParseRef(pattern); ok {
		match, code := resolveProject(ref.Project)
		if match == nil {
			return code
		}
		manifest, err := registry.LoadManifest(match.WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		// Deep-link with the canonical project name and durable Mission ID.
		// The user may still type the legacy positional alias.
		ref.Project = match.Name
		canonical, ok := roadmap.CanonicalizeRef(match.Name, ref.String(), manifest.Missions)
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: %s does not resolve to a current Mission.\n", pattern)
			return 2
		}
		if err := actions.OpenAppURL(canonical.DeepLink()); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not open the app (%v)\n", err)
			return 1
		}
		fmt.Printf("commandem: opened %s in Commandem.app (roadmap).\n", canonical)
		return 0
	}

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	if cloudTask != "" {
		return actions.OpenCloud(match.WorkingDir, match.Name, cloudTask)
	}
	if useTeleport {
		return actions.OpenTeleport(match.WorkingDir, match.Name)
	}

	// --print: emit the shell one-liner (`cd <dir> && exec <agent>`) to stdout
	// and spawn NOTHING. For a tmux/keyboard-native dev who wants to drive
	// dispatch from their own binding: `$(commandem open <pat> --print)` or pipe
	// it into a tmux/split. Applies to the coding-agent target only.
	if printMode, _ := cmd.Flags().GetBool("print"); printMode {
		if useCode || useTerminal || usePathem {
			fmt.Fprintln(os.Stderr, "commandem: --print applies to the agent target, not --code/--terminal/--pathem.")
			return 2
		}
		bare := "claude"
		agent, err := agentcli.ResolveWithDefault(agentFlag, match.AgentCLI, globalDefaultAgent())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if agent.Name != agentcli.DefaultAgent {
			bare = agent.LaunchCommand()
		}
		fmt.Println(actions.LaunchLine(match.WorkingDir, bare))
		return 0
	}

	switch {
	case useCode:
		return actions.OpenCode(match.WorkingDir, match.Name)
	case useTerminal:
		return actions.OpenTerminal(match.WorkingDir, match.Name)
	case usePathem:
		return actions.OpenPathem(match.WorkingDir, match.Name)
	default:
		// Resolve the agent: --agent flag > the project's commandem.toml `agent`
		// field > the global `agent` pref > default (claude). The conductor
		// routes per project.
		agent, err := agentcli.ResolveWithDefault(agentFlag, match.AgentCLI, globalDefaultAgent())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		return actions.OpenAgent(match.WorkingDir, match.Name, agent)
	}
}

// globalDefaultAgent reads the fleet-wide default coding agent from settings.toml
// (the `agent` pref). Best-effort: any load error yields "" so dispatch falls to
// the built-in default -- a broken/absent prefs file must never wedge `open`.
func globalDefaultAgent() string {
	p, err := support.LoadPreferences()
	if err != nil {
		return ""
	}
	return p.Agent
}

// printAgents lists the coding-agent CLIs commandem can dispatch to and whether
// each is installed -- the discovery surface for `open --agent` / the
// per-project `agent =` field. Also lists any declared acp_agents.toml
// profile (`commandem acp add`): they route the same `--agent acp:<name>` way
// (agentcli.Lookup resolves them dynamically), so this is the one place to
// see every launchable agent, built-in and declared, in one listing.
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
	if profiles, err := acpagent.List(); err == nil && len(profiles) > 0 {
		fmt.Println("\nDeclared custom ACP agents (`commandem acp ls` for details):")
		for _, p := range profiles {
			status := "not installed"
			if p.Available() {
				status = "available"
			}
			fmt.Printf("  %-8s  %-20s  %s\n", acpagent.RoutingName(p.Name), p.DisplayLabel(), status)
		}
	}
	fmt.Println("\nSet a per-project default with `agent = \"<name>\"` in its commandem.toml.")
	return 0
}

// ----- ack ----------------------------------------------------------

func cmdAck(cmd *cobra.Command, args []string) int {
	clear, _ := cmd.Flags().GetBool("clear")
	checkName, _ := cmd.Flags().GetString("check")
	forStr, _ := cmd.Flags().GetString("for")
	forChanged := cmd.Flags().Changed("for")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem ack` requires a single project pattern.")
		return 2
	}
	pattern := args[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	// Hash the SAME fully merged project snapshot that status/stream use.
	// Reconstructing selected sources here used to omit Git + long-run state
	// and overwrite the actionable AgentRun with the legacy agent pointer;
	// the saved ack therefore invalidated on the very next stream tick.
	ctx := context.Background()
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not read current state for ack: %v\n", err)
		return 1
	}
	current, ok := projectForAck(match.Name, snap.Projects)
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: %s disappeared while acknowledging it; try again.\n", match.Name)
		return 1
	}
	match = current

	if checkName != "" {
		return cmdAckCheck(match, checkName, forStr, forChanged, clear)
	}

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

// projectForAck selects a value-copy from the fully merged snapshot. Keeping
// this boundary pure pins the regression where cmdAck reconstructed only a
// subset of fields and immediately produced a stale rules.Hash.
func projectForAck(name string, projects []project.Project) (*project.Project, bool) {
	for i := range projects {
		if projects[i].Name == name {
			p := projects[i]
			return &p, true
		}
	}
	return nil, false
}

// cmdAckCheck handles `commandem ack <pattern> --check <name> [--for D]`
// and `--check <name> --clear`: a PER-CHECK acknowledge keyed by project +
// check name + sha256(the check's CURRENT failure message), distinct from
// (and never affecting) the whole-project ack above. Trigger: a project
// whose check_command deliberately reports a known, triaged failure on a
// fixed cadence (Exampleapp's hourly patch-status check, pending a human
// reviewing upstream data) couldn't be dismissed without muting the WHOLE
// project -- which would also hide a genuinely NEW failure. match carries
// the fully merged snapshot's CheckResults (the same source cmdAck already
// fetches), so the ack is keyed to the REAL current message, not a stale
// or reconstructed one.
func cmdAckCheck(match *project.Project, checkName, forStr string, forChanged, clear bool) int {
	var current *project.CheckResult
	for i := range match.CheckResults {
		if match.CheckResults[i].Name == checkName {
			current = &match.CheckResults[i]
			break
		}
	}
	if current == nil {
		fmt.Fprintf(os.Stderr, "commandem: %s has no check named %q (run `commandem check %s` to see its current checks).\n",
			match.Name, checkName, match.Name)
		return 2
	}

	if clear {
		var existed bool
		if err := mutateState(func(s *State) error {
			byCheck := s.CheckAcked[match.Name]
			if _, ok := byCheck[checkName]; !ok {
				return errStateNoChange
			}
			existed = true
			delete(byCheck, checkName)
			if len(byCheck) == 0 {
				delete(s.CheckAcked, match.Name)
			} else {
				s.CheckAcked[match.Name] = byCheck
			}
			return nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if !existed {
			fmt.Printf("commandem: %s/%s was not acked.\n", match.Name, checkName)
		} else {
			fmt.Printf("commandem: cleared ack for %s/%s.\n", match.Name, checkName)
		}
		return 0
	}

	// --for is optional here (unlike snooze's always-on default): an unset
	// expiry means the ack holds until the message changes, mirroring
	// whole-project ack's "holds across reruns until state changes" model.
	var expiry *time.Time
	if forChanged {
		dur, err := time.ParseDuration(forStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: invalid duration '%s': %v\n", forStr, err)
			return 2
		}
		until := time.Now().Add(dur).UTC()
		expiry = &until
	}

	entry := CheckAckEntry{
		TS:     time.Now().UTC(),
		Hash:   hashCheckMsg(current.Msg),
		Expiry: expiry,
	}
	if err := mutateState(func(s *State) error {
		if s.CheckAcked == nil {
			s.CheckAcked = map[string]map[string]CheckAckEntry{}
		}
		byCheck := s.CheckAcked[match.Name]
		if byCheck == nil {
			byCheck = map[string]CheckAckEntry{}
		}
		byCheck[checkName] = entry
		s.CheckAcked[match.Name] = byCheck
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	status := "ok"
	if !current.OK {
		status = "failing"
	}
	suffix := ""
	if expiry != nil {
		suffix = fmt.Sprintf(" until %s", expiry.Local().Format(time.RFC1123))
	}
	fmt.Printf("commandem: acked %s/%s (currently %s)%s.\n", match.Name, checkName, status, suffix)
	return 0
}

// ----- snooze -------------------------------------------------------

func cmdSnooze(cmd *cobra.Command, args []string) int {
	forStr, _ := cmd.Flags().GetString("for")
	// When --for wasn't explicitly given, fall back to the snooze_duration pref
	// (empty pref keeps the built-in 24h default). An explicit --for always wins.
	if !cmd.Flags().Changed("for") {
		if p, err := support.LoadPreferences(); err == nil && p.SnoozeDuration != "" {
			forStr = p.SnoozeDuration
		}
	}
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

// exitNoLogResolvable is the exit code of `commandem log` when the project has
// no log to show (no last_completion, no matching log_glob). It is distinct
// from 1 (a real failure) so the app's Output tab can show its empty state by
// exit code, never by matching stderr prose. Existing codes are unchanged.
const exitNoLogResolvable = 3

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
	// Fallback: log_glob from the commandem.toml manifest. Picks the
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
			"  Edit the project's commandem.toml to match the actual log layout, ")
		fmt.Fprintln(os.Stderr,
			"  or run the project until completion_marker is tripped.")
		return exitNoLogResolvable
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
// working_dir (the commandem.toml convention); absolute and ~-prefixed
// globs work too.
func newestLogByGlob(workingDir, glob string) (string, bool) {
	if glob == "" || workingDir == "" {
		return "", false
	}
	// A leading "~" expands to HOME so a log outside the repo (for example
	// ~/Library/Logs/...) resolves; only still-relative globs join working_dir.
	pattern := support.ExpandHome(glob)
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
	includeWB, _ := cmd.Flags().GetBool("include-workbenches")

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Per-base agent-workbench lane count (cheap string-match, no I/O),
	// tallied over the FULL registry regardless of includeWB so a UI can
	// still show "N workbenches" once lane rows are excluded below (Mission
	// 800, 2026-10-14: 191 of 264 registered projects were lanes).
	baseNames := make([]string, 0, len(configs))
	for _, c := range configs {
		if !workbench.IsLaneProject(c.Tags, c.WorkingDir) {
			baseNames = append(baseNames, c.Name)
		}
	}
	wbCount := map[string]int{}
	hiddenLanes := 0
	shown := configs
	if !includeWB {
		shown = make([]registry.ProjectConfig, 0, len(configs))
		for _, c := range configs {
			if workbench.IsLaneProject(c.Tags, c.WorkingDir) {
				hiddenLanes++
				if base := workbench.BaseOf(c.Name, c.Tags, baseNames); base != "" {
					wbCount[base]++
				}
				continue
			}
			shown = append(shown, c)
		}
	}

	if jsonOut {
		out, err := json.MarshalIndent(map[string]any{
			"registry_dir":       registry.Dir(),
			"projects":           shown,
			"workbench_counts":   wbCount, // additive: base project name -> lane count, empty with --include-workbenches
			"hidden_workbenches": hiddenLanes,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	if len(shown) == 0 {
		if hiddenLanes > 0 {
			fmt.Printf("No non-workbench projects in commandem registry (%s); %d agent-workbench lane(s) hidden.\n", registry.Dir(), hiddenLanes)
			fmt.Println("Pass --include-workbenches to show them.")
			return 0
		}
		fmt.Printf("No projects in commandem registry (%s).\n", registry.Dir())
		fmt.Println("Run `commandem scan` to discover repos in ~/Code, or `commandem import` if you've used claude in them.")
		return 0
	}

	fmt.Printf("commandem: registry %s\n", registry.Dir())
	fmt.Printf("%-28s  %-10s  %s\n", "name", "mode", "working_dir")
	fmt.Println(strings.Repeat("-", 90))
	for _, c := range shown {
		mode := "track"
		switch {
		case c.IsPeriodic():
			mode = "periodic"
		case c.IsLongRunning():
			mode = "long-run"
		}
		suffix := ""
		if n := wbCount[c.Name]; n > 0 {
			suffix = fmt.Sprintf("  (%d workbench%s)", n, plural(n))
		}
		fmt.Printf("%-28s  %-10s  %s%s\n", c.Name, mode, c.WorkingDir, suffix)
	}
	if hiddenLanes > 0 {
		fmt.Printf("\n%d agent-workbench lane(s) hidden (--include-workbenches to show).\n", hiddenLanes)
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

	// --last READS the stored report from check_state.json without running
	// anything (phase 153: the app's check-findings bar shells this to map
	// failure file:line into the editor -- a passive read must never re-run
	// tests). Includes per-result msgs + raw_output, the file:line carriers.
	if last, _ := cmd.Flags().GetBool("last"); last {
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: `check --last` takes a single project pattern.")
			return 2
		}
		cfg, err := checks.MatchConfig(args[0], configs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		store, serr := checks.LoadStore()
		if serr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", serr)
			return 1
		}
		rep := store.Get(cfg.Name)
		if rep == nil && jsonOut {
			// No stored check report, but the other real gates (nightly,
			// pre-push, slot-run) may have results: answer with them and a
			// null "report". Without any gate the frozen error below stays.
			if gs := gates.Collect(cfg.Name, cfg.WorkingDir, nil, time.Now()); len(gs) > 0 {
				return emitJSON(map[string]any{"report": nil, "gates": gs})
			}
		}
		if rep == nil {
			// The menubar Control pane tells "never ran" from a real failure by this
			// exact text ("no stored check report"); ControlPaneTests pins it.
			fmt.Fprintf(os.Stderr, "commandem: no stored check report for %s (run `commandem check %s` first).\n", cfg.Name, cfg.Name)
			return 1
		}
		if jsonOut {
			// "report" is frozen; "gates" is additive: the newest real gate
			// result per source (check, nightly, pre-push, slot-run).
			return emitJSON(map[string]any{"report": rep,
				"gates": gates.Collect(cfg.Name, cfg.WorkingDir, rep, time.Now())})
		}
		fmt.Printf("%s: last check %s (exit %d, %s)\n", cfg.Name,
			map[bool]string{true: "PASSED", false: "FAILED"}[rep.AllOK()],
			rep.ExitCode, rep.StartedAt.Local().Format("01-02 15:04"))
		for _, r := range rep.Results {
			mark := "ok"
			if !r.OK {
				mark = "FAIL"
			}
			fmt.Printf("  [%s] %s\n", mark, r.Name)
			if !r.OK && r.Msg != "" {
				fmt.Printf("       %s\n", strings.ReplaceAll(strings.TrimSpace(r.Msg), "\n", "\n       "))
			}
		}
		return 0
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
// cmdInit scaffolds a commandem.toml manifest in a project repo so it
// can "adopt the format" with one command. Refuses to clobber an
// existing manifest unless --force. The manifest is the authoritative
// self-description (see SPEC.md); `commandem add` materializes it into
// the central registry.
// installMergeDriver is a seam so tests can fake a Mac without git.
var installMergeDriver = mergedriver.Install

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
	content := fmt.Sprintf(registry.ManifestTemplate, projName)
	if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write manifest: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: wrote %s\n", manifestPath)
	// Concurrent Mission appends merge through this repository's own driver.
	res, err := installMergeDriver(abs, false)
	switch {
	case err == nil:
		fmt.Printf("commandem: merge driver for commandem.toml installed for this repository only (.gitattributes %s, local git config %s)\n", res.Attributes, res.Config)
	case gitbin.MissingDiagnostic(err.Error()):
		fmt.Fprintf(os.Stderr, "commandem: git is missing on this Mac, so the merge driver for %s could not be set up. The manifest was written. Install Apple's Command Line Tools with `xcode-select --install`, then run `commandem init --force %s` again.\n", filepath.Base(manifestPath), shellQuote(abs))
		fmt.Fprintf(os.Stderr, "commandem: install merge driver: %v\n", err)
		return 1
	case !errors.Is(err, mergedriver.ErrNotGitRepository):
		fmt.Fprintf(os.Stderr, "commandem: install merge driver: %v\n", err)
		return 1
	}
	fmt.Println("commandem: edit it (uncomment a mode), then `commandem add " + target + "`.")
	return 0
}

// cmdAdd reads a project's in-repo commandem.toml, validates it against
// the SPEC contract, and materializes it into the central registry.
// Idempotent - re-run to re-sync after editing the manifest.
func cmdAdd(cmd *cobra.Command, args []string) int {
	yes, _ := cmd.Flags().GetBool("yes")
	asJSON, _ := cmd.Flags().GetBool("json")
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem add` requires a project path.")
		return 2
	}
	// JSON stdout is reserved for the registered identity. Confirmation and
	// command disclosures still happen, on stderr, before/after the same grant.
	disclosure := os.Stdout
	if asJSON {
		disclosure = os.Stderr
	}
	abs, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := registry.LoadManifest(abs)
	if err != nil {
		// Init guidance only when the manifest is really absent; a permission
		// or read error is reported as itself.
		if _, statErr := os.Stat(registry.ManifestPath(abs)); errors.Is(statErr, os.ErrNotExist) {
			q := shellQuote(abs)
			fmt.Fprintf(os.Stderr, "commandem: %s has no commandem.toml yet, so it cannot be registered. Run these in order:\n  1. commandem init %s   (writes commandem.toml)\n  2. commandem add %s    (registers the project)\n", abs, q, q)
			return 1
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// AUDIT H3 (release gate): a manifest's command fields are SCHEDULED HOST
	// EXECUTION -- checks run under the daemon, links under launchd, run and
	// deploy on dispatch, all through `sh -c` and none of them policy-
	// consulting. Registering a repo therefore grants recurring execution of
	// whatever that repo's manifest happens to say, which is a real decision
	// and was previously disclosed only AFTER it had been made.
	//
	// So the disclosure moves BEFORE the grant, where declining still means
	// something. Interactive only: a non-TTY `add` (the scan path, CI, the
	// e2e harness) proceeds and prints the same disclosure afterwards, since
	// blocking there would break automation without protecting anyone -- the
	// person who typed a script already made the decision.
	cmds := manifestCommandSummary(cfg)
	if len(cmds) > 0 && !yes && stdinIsInteractive() {
		fmt.Fprintf(disclosure, "commandem: %q declares commands commandem will RUN on your machine:\n", cfg.Name)
		for _, c := range cmds {
			fmt.Fprintf(disclosure, "  %s\n", c)
		}
		fmt.Fprintln(disclosure, "commandem: they run via `sh -c` (checks on the daemon's schedule, others on dispatch).")
		fmt.Fprint(disclosure, "Register this project? [y/N] ")
		if !confirmYes() {
			fmt.Fprintln(disclosure, "commandem: not registered.")
			return 1
		}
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
	if !asJSON {
		fmt.Fprintf(disclosure, "commandem: registered %q (%s) -> %s\n", cfg.Name, mode, out)
		fmt.Fprintln(disclosure, "commandem: `commandem status` will now include it.")
	}
	// Repoint hygiene: if the in-repo manifest's working_dir is a STALE/redundant
	// absolute path (the classic "moved the folder, repointed, but the project
	// files still point at the old dir"), normalize it to "." so the manifest
	// tracks the move. Best-effort -- never fails the registration.
	if changed, nerr := registry.NormalizeManifestWorkingDir(abs); nerr == nil && changed {
		fmt.Fprintln(disclosure, "commandem: normalized the in-repo manifest working_dir to \".\" (it pointed at a stale path).")
	}
	// Audit H3: a manifest's command fields are SCHEDULED HOST EXECUTION --
	// checks run under the daemon, links under launchd, run/deploy on
	// dispatch, all via /bin/sh -c and none policy-consulting. Registering
	// a repo therefore grants recurring execution of whatever that repo's
	// manifest says. Show the commands at the moment of the grant instead
	// of leaving it implicit.
	if len(cmds) > 0 && (yes || !stdinIsInteractive()) {
		fmt.Fprintln(disclosure, "commandem: this project's manifest declares commands commandem will RUN on your machine:")
		for _, c := range cmds {
			fmt.Fprintf(disclosure, "  %s\n", c)
		}
		fmt.Fprintln(disclosure, "commandem: they run via `sh -c` (checks on the daemon's schedule, others on dispatch).")
		fmt.Fprintln(disclosure, "commandem: review them with `commandem manifest "+cfg.Name+"`; `commandem remove` un-tracks the project.")
	}
	if asJSON {
		// These are the exact validated values just passed to registry.Register;
		// the picked manifest directory can differ from the registered root/name.
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
			"project": map[string]string{"name": cfg.Name, "working_dir": cfg.WorkingDir},
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	return 0
}

// cmdRemove un-tracks a project: deletes its materialized registry
// entry. It deliberately does NOT delete the project's in-repo
// commandem.toml (the source of truth, SPEC §1) - re-add anytime with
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
			"  commandem.toml is untouched; re-add with `commandem add <path>`.")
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
	_, _ = quick.PurgeCache(quickCacheDir(), cfg.Name) // quick-actions prompt/context cache
	_ = quick.PurgePins(quickPinsPath(), cfg.Name)
	cache.Invalidate() // refresh a running stream/sidebar promptly (see cmdAdd)
	fmt.Printf("commandem: removed %q from the registry (%s).\n", cfg.Name, out)
	fmt.Printf("commandem: in-repo commandem.toml untouched; re-add with `commandem add %s`.\n",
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
	if refusedInsideChatLane("ask") {
		return 1
	}
	policy.PinGlobal()
	defer policy.UnpinGlobal()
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
	agentName, _ := cmd.Flags().GetString("agent")
	binding := resolveTaskRunRole(*cfg, "research", strings.Join(args[1:], " "), agentName, model, explicitCommandRole(cmd))
	binding = executionRole(binding)
	if effort == "" {
		effort = binding.Effort
	}
	discloseRole(binding)
	model = binding.Model
	adapter, roleErr := resolveAutopilotAgent(binding.Agent)
	if roleErr == nil && mode != "plan" {
		roleErr = validateAgentFlags(binding.Agent, false, false, nil, nil, "", force)
	}
	if roleErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", roleErr)
		return 2
	}
	task := strings.Join(args[1:], " ")

	promptTask := task
	if useSeed {
		stateSeed := buildStateSeed(cfg)
		memorySeed, n := buildMemorySeed(cfg.Name, task, 5)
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
		w, werr := worktree.CreateForRun(cfg.WorkingDir, "ask-"+cfg.Name, time.Now().Format("20060102-150405"))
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
	st := &agents.State{Agent: binding.Agent, Project: cfg.Name, Task: task, Model: model, Effort: effort, CreatedAt: now}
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
	var out string
	var runErr error
	ctx = agents.WithRunSessionPolicy(ctx, runDir)
	if adapter == nil {
		out, _, runErr = agents.Run(ctx, runDir, promptTask, mode, model, effort, resolveMemLimit(cfg))
	} else if mode == "plan" {
		out, _, _, runErr = agents.PlanAgentTurn(ctx, adapter, cfg.Name, runDir, model, effort, promptTask)
	} else {
		out, _, _, runErr = agents.UnattendedTurn(ctx, adapter, cfg.Name, runDir, model, effort, promptTask, "")
	}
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
		// A write-mode run whose worktree plumbing was tampered with must fail
		// like the other callers, not print the commit error and read Executed.
		if ierr := captureForRun(wt, "commandem ask run"); ierr != nil {
			st.Phase = agents.Failed
			st.Err = ierr.Error()
			_ = agentStore.Set(st)
			fmt.Fprintf(os.Stderr, "commandem: run failed, its work was kept in %s for inspection and nothing was merged: %v\n", wt.Dir, ierr)
			return 1
		}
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
	if handled, code := approveDiscard(cmd, args); handled {
		return code
	}
	policy.PinGlobal()
	defer policy.UnpinGlobal()
	allRuns, _ := cmd.Flags().GetBool("all")
	runID, _ := cmd.Flags().GetString("run")
	force, _ := cmd.Flags().GetBool("force")
	inPlace, _ := cmd.Flags().GetBool("in-place")
	contextDecision, _ := cmd.Flags().GetString("context")
	deny, _ := cmd.Flags().GetBool("deny")
	reason, _ := cmd.Flags().GetString("reason")
	expectedPlan, _ := cmd.Flags().GetString("expect-plan")
	if cmd.Flags().Changed("expect-plan") && expectedPlan == "" {
		fmt.Fprintln(os.Stderr, "commandem: --expect-plan requires a nonempty reviewed revision; nothing executed.")
		return 2
	}
	if expectedPlan != "" && (runID != "" || allRuns || deny || contextDecision != "") {
		fmt.Fprintln(os.Stderr, "commandem: --expect-plan binds a stored project plan; cannot combine it with a run, all, denial or context decision.")
		return 2
	}

	// Managed Agents tool-confirmation path (M3c, design-agent-builder.md
	// section 5.2 "Approve and kill"): a namespaced run id whose node is a
	// Managed Agents surface names a LIVE session parked at
	// idle/requires_action, never a locally staged AgentRun --
	// ManagedSurface.Runs is ephemeral (nothing is persisted locally for
	// it, see its doc comment), so it would never be found by
	// approveRuns' store.GetRun lookup below. Route it straight to the
	// Managed API, mirroring `kill --run <node>:<id>`'s own namespaced
	// branch in agentkill.go.
	if runID != "" {
		if nodeName, sessionID, ok := fleet.SplitRunID(runID); ok {
			n, found := fleet.FindNode(nodeName)
			if !found {
				fmt.Fprintf(os.Stderr, "commandem: no fleet node %q registered for run %s (see `commandem fleet ls`).\n", nodeName, runID)
				return 1
			}
			if n.IsManaged() {
				// "Never automatic": an unattended run or a plugin must
				// never answer a hosted confirmation on its own, the same
				// invariant approveRuns already enforces for the
				// pre-creation local-approval case.
				if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
					fmt.Fprintf(os.Stderr, "commandem: a Managed Agents tool confirmation needs an exact owner `approve --run`; unattended and plugin approval refused.\n")
					return 1
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := approveManagedSession(ctx, n, sessionID, !deny, reason); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: approve managed session %s on %q: %v\n", sessionID, nodeName, err)
					return 1
				}
				verb := "Allowed"
				if deny {
					verb = "Denied"
				}
				fmt.Printf("commandem: %s the pending tool call(s) on managed session %s (%q).\n", verb, sessionID, nodeName)
				return 0
			}
		}
	}
	if deny {
		fmt.Fprintln(os.Stderr, "commandem: --deny only applies to a Managed Agents run awaiting a tool confirmation (`approve --run <surface>:<session-id> --deny`).")
		return 2
	}

	// AgentRun aggregated-approval path (runner output).
	if allRuns || runID != "" {
		return approveRuns(allRuns, runID, inPlace, contextDecision)
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem approve` requires a single project pattern (or --run/--all).")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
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
		if st.Phase == agents.Dismissed {
			fmt.Fprintln(os.Stderr, "commandem: plan was discarded; nothing to approve.")
			return 1
		}
		if st.Phase == agents.Running || st.Phase == agents.Executed || st.Phase == agents.Executing || st.Phase == agents.Done {
			fmt.Fprintln(os.Stderr, "commandem: plan already approved; nothing to approve.")
			return 1
		}
		fmt.Fprintf(os.Stderr,
			"commandem: %s agent task is %q, not 'planned' - nothing to approve.\n",
			cfg.Name, st.Phase)
		return 1
	}
	if expectedPlan != "" {
		revision, err := agents.PlanDiscardRevision(st)
		if err != nil || revision != expectedPlan {
			fmt.Fprintln(os.Stderr, "commandem: plan revision changed; reload the stored plan before approving.")
			return 1
		}
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	// Audit H3: this path ran any adapter unattended with no admission, so
	// `ask --agent goose` (plan mode skips the flag check) then `approve` ran an
	// unsandboxed, ungated engine. Same rules as every other execute seam.
	if _, err := admitEngine(engineAdmission{Agent: st.Agent, Surface: engineSurfaceApprove, Phase: engineExecute, Force: force}); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	callerContext, callerCancel := context.WithTimeout(context.Background(), 2*time.Second)
	callerStarted := agents.ProcLstartCtx(callerContext, os.Getpid())
	callerCancel()
	if callerStarted == "" {
		fmt.Fprintln(os.Stderr, "commandem: approval caller identity is unavailable; nothing executed.")
		return 1
	}
	now := time.Now().UTC()
	run := &agents.AgentRun{RunID: agents.NewRunID(), Project: cfg.Name,
		Agent: st.Agent, Task: st.Task, Plan: st.Plan, Model: st.Model, Effort: st.Effort,
		Phase: agents.Executing, EnqueuedAt: now, StartedAt: now, PID: os.Getpid(), ProcStarted: callerStarted,
		PlanExecution: &agents.PlanExecutionRecord{BranchDisposition: agents.PlanBranchUnknown}}
	if st.Agent == "" || st.Agent == "claude" {
		run.Mode = "acceptEdits"
	}
	st, err = claimStoredPlanExecution(agentStore, st, run, expectedPlan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: approval claim refused; nothing executed: %v\n", err)
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// Same two fixes as the runner path (executeRun): run in an isolated
	// worktree unless --in-place, and execute the reviewed plan, not the
	// bare task.
	runDir := cfg.WorkingDir
	var wt *worktree.Worktree
	if !inPlace {
		w, werr := worktree.CreateForRun(cfg.WorkingDir, "approve-"+cfg.Name, time.Now().Format("20060102-150405"))
		if werr != nil {
			fmt.Fprintf(os.Stderr, "commandem: isolated worktree: %v (retry with --in-place)\n", werr)
			st.Phase = agents.Planned
			st.RunID = ""
			if err := agentStore.Set(st); err != nil {
				werr = errors.Join(werr, err)
			}
			return finishStoredPlanExecution(agentStore, nil, run, fmt.Errorf("isolated worktree: %w", werr))
		}
		wt, runDir = w, w.Dir
		run.WorktreeBranch, run.WorktreePath = w.Branch, w.Dir
		if err := agentStore.PutRun(run); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: worktree kept at %s on branch %s; its run record could not be updated, so nothing executed: %v\n", w.Dir, w.Branch, err)
			return finishStoredPlanExecution(agentStore, st, run, fmt.Errorf("record worktree before execution: %w", err))
		}
		fmt.Printf("commandem: executing in isolated worktree %s (branch %s)\n", w.Dir, w.Branch)
	}
	fmt.Printf("commandem: executing approved plan for %s (write permission)...\n", cfg.Name)
	execTask := approvedPlanTask(st.Task, agents.ResolveStoredPlan(st.Plan, os.ReadFile))
	var out string
	var runErr error
	adapter, runErr := resolveAutopilotAgent(st.Agent)
	ctx = agents.WithRunSessionPolicy(ctx, runDir)
	if runErr == nil {
		if adapter == nil {
			out, _, runErr = agents.Execute(ctx, runDir, execTask, "", st.Model, st.Effort, resolveMemLimit(cfg))
		} else {
			out, _, _, runErr = agents.UnattendedTurn(ctx, adapter, cfg.Name, runDir, st.Model, st.Effort, execTask, "")
		}
	}
	noChangesObserved := false
	captureConfirmed := false
	if wt != nil {
		msg := "commandem approve: " + shorten(st.Task, 50)
		if runErr != nil {
			// The agent failed: keep whatever it left, quietly. A failed run never
			// prints "no changes" or discards the worktree.
			if captureErr := captureForRun(wt, msg); captureErr != nil {
				runErr = errors.Join(runErr, fmt.Errorf("capture remains unconfirmed; work kept at %s: %w", wt.Dir, captureErr))
			} else {
				captureConfirmed = true
			}
		} else if ierr := captureForRun(wt, msg); ierr != nil {
			runErr = fmt.Errorf("run failed, its work was kept in %s for inspection and nothing was merged: %w", wt.Dir, ierr)
		} else {
			captureConfirmed = true
			if committed, err := wt.HasCommits(); err == nil {
				noChangesObserved = !committed
			}
			presentWorktree(wt, msg)
		}
	}
	run.PlanExecution.BranchDisposition = observeStoredPlanBranch(ctx, wt, captureConfirmed, noChangesObserved)
	code = finishStoredPlanExecution(agentStore, st, run, runErr)
	if code != 0 {
		return code
	}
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
				Urgency:    rules.Urgency(p),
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
	runSelf := func(args ...string) error {
		out, err := exec.Command(self, args...).CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("%s", msg)
		}
		return nil
	}
	dispatch := func(action, project string) error {
		return runSelf(action, project)
	}

	// inboxFetch reuses gatherInbox -- the SAME aggregation `commandem inbox`
	// and the menubar's unified inbox read, so the TUI ranks and shows the
	// same items in the same order (audit 2026-09-23: the TUI had "no inbox,
	// approvals or kill switch", the one thing the Mac app's core loop has
	// that the SSH surface didn't). PRs included: `i`/`r` are interactive,
	// on-demand presses, never a background poll, so the gh fan-out's cost is
	// paid only when asked for, bounded by inboxFetchCmd's 20s context.
	inboxFetch := func(ctx context.Context) ([]tui.InboxItem, error) {
		items := gatherInbox(ctx, time.Now().Add(-48*time.Hour), "", false)
		out := make([]tui.InboxItem, len(items))
		for i, it := range items {
			out[i] = tui.InboxItem{
				Kind: it.Kind, Project: it.Project, Title: it.Title,
				Detail: it.Detail, Ref: it.Ref, Node: it.Node,
			}
		}
		return out, nil
	}
	// inboxAct translates a decision into the same verbs a human would type:
	// approve-tool for an approval, approve --run for a plan. The TUI only
	// ever calls this after checking Kind against the decision (inboxDecide),
	// so kind/decision here are always one of the two known-valid pairs.
	inboxAct := func(item tui.InboxItem, decision string) error {
		switch {
		case item.Kind == "approval" && decision == "allow":
			return runSelf("approve-tool", item.Ref, "--allow")
		case item.Kind == "approval" && decision == "deny":
			return runSelf("approve-tool", item.Ref, "--deny")
		case item.Kind == "plan" && decision == "approve":
			return runSelf("approve", "--run", item.Ref)
		default:
			return fmt.Errorf("no %q decision for a %q item", decision, item.Kind)
		}
	}

	if err := tui.Run(tui.New(fetch, dispatch, interval).WithInbox(inboxFetch, inboxAct)); err != nil {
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
	if cmd.Flags().Changed(recoveryRetryPreviewFlag) {
		path, _ := cmd.Flags().GetString(recoveryRetryPreviewFlag)
		if path == "" && len(args) == 1 && args[0] == "collaboration" {
			// Preserve these strict readers' existing refusal-cause contracts.
			// Both reject every irrelevant changed flag before any input read.
			if cmd.Flags().Changed("inspect-git-workspace") {
				_, code := dispatchCollaborationGitWorkspaceInspection(cmd)
				return code
			}
			if cmd.Flags().Changed("preview-saved-local-markdown-comment") {
				_, code := dispatchSavedLocalMarkdownCommentPreview(cmd)
				return code
			}
			if cmd.Flags().Changed("preview-native-local-markdown-comment-delivery") {
				_, code := dispatchNativeSavedLocalMarkdownCommentDelivery(cmd)
				return code
			}
		}
		return cmdRecoveryRetryPreview(cmd, args)
	}
	if cmd.Flags().Changed(missionPollFlag) {
		path, _ := cmd.Flags().GetString(missionPollFlag)
		if path == "" && len(args) == 1 && args[0] == "collaboration" {
			// An explicitly empty polling mode is an irrelevant flag on
			// these existing standalone readers. Preserve their exact refusal
			// cause; both Visit all changed flags before reading any input.
			if cmd.Flags().Changed("inspect-git-workspace") {
				_, code := dispatchCollaborationGitWorkspaceInspection(cmd)
				return code
			}
			if cmd.Flags().Changed("preview-saved-local-markdown-comment") {
				_, code := dispatchSavedLocalMarkdownCommentPreview(cmd)
				return code
			}
		}
		return cmdMissionPoll(cmd, args)
	}
	if cmd.Flags().Changed("inspect-recovery-inbox") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-recovery-inbox is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("inspect-native-catalog") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-catalog is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("inspect-native-comment-inventory") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-comment-inventory is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("inspect-native-note-inventory") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-note-inventory is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("preview-native-local-markdown-comment-delivery") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --preview-native-local-markdown-comment-delivery is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("inspect-native-source") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-source is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("preview-saved-local-markdown-comment") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --preview-saved-local-markdown-comment is only used with sync collaboration")
		return 2
	}
	for _, name := range []string{"preview-saved-local-markdown-comment-delivery", "apply-saved-local-markdown-comment-delivery"} {
		if cmd.Flags().Changed(name) && (len(args) == 0 || args[0] != "collaboration") {
			fmt.Fprintf(os.Stderr, "commandem: --%s is only used with sync collaboration\n", name)
			return 2
		}
	}
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	for _, name := range []string{"prepare-github-campaign", "preview-mission", "preview-campaign", "preview-task"} {
		if cmd.Flags().Changed(name) && (len(args) == 0 || args[0] != "planning") {
			fmt.Fprintf(os.Stderr, "commandem: --%s is only used with sync planning\n", name)
			return 2
		}
	}
	for _, name := range []string{"preview-git-delivery", "apply-git-delivery", "pull-git-binding", "preview-webdav-delivery", "apply-webdav-delivery", "pull-webdav-binding", "retry-webdav-delivery", "inspect-git-workspace", "preview-note-resolution", "apply-note-resolution", "preview-delivery-retry", "apply-delivery-retry", "preview-local-markdown-setup", "apply-local-markdown-setup", "preview-binding-removal", "apply-binding-removal", "preview-mission-comment"} {
		if cmd.Flags().Changed(name) && (len(args) == 0 || args[0] != "collaboration") {
			fmt.Fprintf(os.Stderr, "commandem: --%s is only used with sync collaboration\n", name)
			return 2
		}
	}
	if cmd.Flags().Changed("inspect-obsidian-vault") && (len(args) == 0 || args[0] != "collaboration") {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-obsidian-vault is only used with sync collaboration")
		return 2
	}
	if cmd.Flags().Changed("github-login") && (len(args) == 0 || args[0] != "planning") {
		fmt.Fprintln(os.Stderr, "commandem: --github-login is only used with sync planning --discover-github PROJECT")
		return 2
	}

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem sync <notion|linear|planning|collaboration> [flags]")
		return 2
	}
	target := args[0]
	switch target {
	case "notion":
		// fall through to existing notion logic below
	case "linear":
		return cmdLinearSync(args[1:])
	case "planning":
		return cmdPlanningSync(cmd, args[1:])
	case "collaboration":
		return cmdCollaborationSync(cmd, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown sync target %q (supported: notion, linear, planning, collaboration)\n", target)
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

// manifestCommandSummary lists the manifest fields that become host
// execution, for the disclosure at registration time (audit H3).
func manifestCommandSummary(cfg registry.ProjectConfig) []string {
	var out []string
	add := func(label, v string) {
		if strings.TrimSpace(v) != "" {
			out = append(out, label+": "+v)
		}
	}
	add("check_command", cfg.CheckCommand)
	add("run_command", cfg.RunCommand)
	add("deploy_command", cfg.DeployCommand)
	add("links_check_command", cfg.LinksCheckCommand)
	return out
}
