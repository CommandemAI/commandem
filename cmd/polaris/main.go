// Polaris CLI entry point.
//
// Subcommands so far:
//
//	polaris status [--json]    Cross-project status. Sources: beacon
//	                           (project registry + attention state) + git
//	                           (per-project branch, ahead/behind, dirty).
//	                           Future sources (gh, claude session state)
//	                           fold in additively. Sources fan out in
//	                           parallel via errgroup.
//
//	polaris open <pattern>     First dispatch verb. Resolves <pattern> against
//	                           beacon's project list and opens the project in
//	                           claude (default), VS Code (--code), or Terminal
//	                           (--terminal).
//
//	polaris ack <pattern>      Mute a project from the attention bucket until
//	                           its underlying state changes (hash mismatch).
//	                           --clear removes an existing ack.
//
//	polaris snooze <pattern>   Defer a project from the attention bucket for a
//	                           duration (default 24h, Go syntax via --for).
//	                           --clear removes an existing snooze.
//
//	polaris log <pattern>      Tail the most recent log file for the matched
//	                           project. --lines N (default 50), --follow for
//	                           live tail.
//
// Sources live in internal/sources/<name>/ and contribute their own
// data into project.Project. Dispatch actions stay inline here until
// a second non-trivial verb beyond open/log forces extraction into
// internal/actions/. State (ack/snooze) stays inline until it grows
// past two maps.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/actions"
	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/launchd"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/rules"
	"github.com/example-org/private-repo/internal/sources/claude"
	"github.com/example-org/private-repo/internal/sources/gh"
	"github.com/example-org/private-repo/internal/sources/git"
	polarisSrc "github.com/example-org/private-repo/internal/sources/polaris"
	"github.com/example-org/private-repo/internal/sources/vscode"
	"github.com/example-org/private-repo/internal/support"
	notionsink "github.com/example-org/private-repo/internal/sync/notion"
	"github.com/example-org/private-repo/internal/tui"
)

// State is persisted in ~/Library/Application Support/polaris/state.json.
// Acked entries suppress a project from the attention bucket as long
// as its attention-relevant state is unchanged (hash match). Snoozed
// entries suppress until a timestamp passes.
type State struct {
	SchemaVersion int                    `json:"schema_version"`
	Acked         map[string]AckEntry    `json:"acked"`
	Snoozed       map[string]SnoozeEntry `json:"snoozed"`
}

type AckEntry struct {
	TS   time.Time `json:"ts"`
	Hash string    `json:"hash"`
}

type SnoozeEntry struct {
	Until time.Time `json:"until"`
}

const stateSchemaVersion = 1

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printRootHelp()
		return 0
	}
	switch args[0] {
	case "-h", "--help":
		printRootHelp()
		return 0
	case "--version":
		fmt.Printf("polaris %s\n", resolveVersion())
		return 0
	case "status":
		return cmdStatus(args[1:])
	case "open":
		return cmdOpen(args[1:])
	case "ack":
		return cmdAck(args[1:])
	case "snooze":
		return cmdSnooze(args[1:])
	case "log":
		return cmdLog(args[1:])
	case "stream":
		return cmdStream(args[1:])
	case "ui":
		return cmdUI(args[1:])
	case "sync":
		return cmdSync(args[1:])
	case "brief":
		return cmdBrief(args[1:])
	case "version":
		return cmdVersion(args[1:])
	case "update":
		return cmdUpdate(args[1:])
	case "projects":
		return cmdProjects(args[1:])
	case "migrate":
		return cmdMigrate(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "add":
		return cmdAdd(args[1:])
	case "remove":
		return cmdRemove(args[1:])
	case "check":
		return cmdCheck(args[1:])
	case "run":
		return cmdRun(args[1:])
	case "stop":
		return cmdStop(args[1:])
	case "next":
		return cmdNext(args[1:])
	case "ask":
		return cmdAsk(args[1:])
	case "approve":
		return cmdApprove(args[1:])
	case "enqueue":
		return cmdEnqueue(args[1:])
	case "queue":
		return cmdQueue(args[1:])
	case "kill":
		return cmdKill(args[1:])
	case "runner":
		return cmdRunner(args[1:])
	case "sessions":
		return cmdSessions(args[1:])
	case "chat":
		return cmdChat(args[1:])
	case "__chat-permission-hook":
		// Hidden: claude spawns this as the chat PreToolUse hook. Not
		// in printRootHelp by design - it is not a user-facing verb.
		return cmdChatPermissionHook(args[1:])
	case "config":
		return cmdConfig(args[1:])
	case "stats":
		return cmdStats(args[1:])
	case "usage":
		return cmdUsage(args[1:])
	case "account":
		return cmdAccount(args[1:])
	case "daemon":
		return cmdDaemon(args[1:])
	case "history":
		return cmdHistory(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "polaris: unknown command %q\n", args[0])
		printRootHelp()
		return 2
	}
}

func printRootHelp() {
	fmt.Print(`polaris - Personal command center for coordinating coding work across projects.

Usage: polaris [--version] <command> [options]

Commands:
  status    Cross-project status (sources: registry + git + gh + claude).
  open      Open a project in claude (default), VS Code, or Terminal.
  ack       Mute a project from the attention bucket until its state changes.
  snooze    Defer a project from the attention bucket for a duration.
  log       Tail the most recent log file for a project.
  stream    Long-lived NDJSON stream of status snapshots + attention deltas.
  ui        Interactive terminal UI (SSH-friendly); live status + dispatch.
  sync      One-way push of current status to a sink (notion). --dry-run.
  version   Print the build-stamped version; --check notifies if newer.
  update    Explicit self-update via go install @latest (never automatic).
  check     Run a project's check_command on demand.
  run       Start a project's run_command (detached). Phase 15a.
  stop      Stop a long-running project's process (by process_pattern). Phase 15a.
  next      Dequeue + start the next queue_file entry (detached). Phase 15a.
  ask       Run a headless Claude agent on a project. --mode plan (default,
            dry-run) | acceptEdits | dontAsk | bypassPermissions. Phase 15b.
  approve   Execute the plan from a prior 'polaris ask' (write permission).
  enqueue   Queue a cross-project agent task (no run yet). Phase 15b runtime.
  queue     List queued/in-flight/finished agent runs across projects. 15b.
  kill      Hard-stop the agent runtime (--all | <pattern> | --run | --clear). 15b.
  runner    Opt-in PLAN-ONLY unattended loop draining the queue. 15b runtime.
  sessions  List a project's Claude sessions; --view tails the latest transcript.
  chat      Live bidirectional Claude proxy (NDJSON); backs the desktop window's chat.
  config    List/print a project's Claude config files (CLAUDE.md, settings, mcp).
  stats     Per-project Claude usage (your vs agent msgs, tokens) + git facts.
  usage     Claude usage summed across all projects (+ per-project breakdown).
  account   Claude auth: status / login (switch account) / logout (claude auth).
  daemon    Long-lived process that runs check_commands on each project's interval.
  history   Show the most recent state-transition events.
  projects  List projects in the polaris registry (prints the dir).
  init      Scaffold a polaris.toml manifest in a project repo.
  add       Register a project from its in-repo polaris.toml manifest.
  remove    Un-track a project (deletes its registry entry; in-repo toml kept).
  migrate   Copy beacon's project TOMLs into the polaris registry (phase 11).
  brief     Sync polaris-awareness + standing directives into every project's CLAUDE.md (--apply to write).

Run "polaris <command> -h" for command-specific usage.
`)
}

// snapshot is the merged cross-source view that drives both status
// rendering and the stream protocol. Populated by fetchSnapshot.
type snapshot struct {
	Projects   []project.Project
	GitData    map[string]project.GitStatus
	GHData     map[string]project.GHStatus
	ClaudeData map[string]project.ClaudeStatus
	VSCodeData map[string]bool
}

// fetchSnapshot is the shared pipeline behind cmdStatus and cmdStream.
// Source priority after phase 11e: polaris's own registry +
// check_state + longrun inspection wins when populated; the beacon
// source remains only as a transitional fallback when the polaris
// registry is empty (fresh install before `polaris migrate`). Once
// beacon is fully archived, that fallback can be removed.
//
// Augmentation sources (git, gh) fan out via errgroup against the
// project list from whichever primary source supplied it. Source-
// level errors below the primary are swallowed inside each source's
// Fetch - they never abort the snapshot.
func fetchSnapshot(ctx context.Context) (*snapshot, error) {
	// Beacon-source retirement (steps 2-4): the polaris registry is
	// the sole project source. Beacon the app / its history / the
	// `polaris migrate` on-ramp are unaffected - only the
	// `beacon status --json` project adapter is gone.
	var projects []project.Project
	if polarisSrc.Available() {
		ps, err := polarisSrc.Fetch(ctx)
		if err != nil {
			return nil, err
		}
		projects = ps
	} else {
		return nil, errors.New(
			"no project source available - populate polaris's registry " +
				"(`polaris add <path>` or `polaris migrate`)")
	}

	snap := &snapshot{Projects: projects}
	if len(projects) == 0 {
		return snap, nil
	}

	workingDirs := make([]string, 0, len(projects))
	for _, p := range projects {
		workingDirs = append(workingDirs, p.WorkingDir)
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		snap.GitData = git.Fetch(gctx, workingDirs)
		return nil
	})
	g.Go(func() error {
		snap.ClaudeData = claude.Fetch(gctx, workingDirs)
		return nil
	})
	g.Go(func() error {
		snap.VSCodeData = vscode.Fetch(gctx, workingDirs)
		return nil
	})
	g.Go(func() error {
		// Snapshot is cache-first and cheap when gh is absent
		// (fast LookPath, no network), so it joins the fan-out
		// unconditionally; an empty map merges as "no gh data".
		snap.GHData = gh.Snapshot(gctx, workingDirs)
		return nil
	})
	_ = g.Wait()

	for i := range snap.Projects {
		wd := snap.Projects[i].WorkingDir
		if gs, ok := snap.GitData[wd]; ok {
			gs := gs
			snap.Projects[i].Git = &gs
		}
		if hs, ok := snap.GHData[wd]; ok {
			hs := hs
			snap.Projects[i].GH = &hs
		}
		if cs, ok := snap.ClaudeData[wd]; ok {
			cs := cs
			snap.Projects[i].Claude = &cs
		}
		if snap.VSCodeData[wd] {
			snap.Projects[i].VSCodeOpen = true
		}
	}
	return snap, nil
}

// attentionSet returns the names of projects currently in the attention
// bucket, applying ack/snooze suppression. Used by stream's delta logic.
func attentionSet(projects []project.Project, state *State, now time.Time) map[string]struct{} {
	set := make(map[string]struct{}, len(projects))
	for _, p := range projects {
		if muted, _ := isMuted(p, state, now); muted {
			continue
		}
		if rules.Bucket(p) == "attention" {
			set[p.Name] = struct{}{}
		}
	}
	return set
}

// ----- status -------------------------------------------------------

func cmdStatus(args []string) int {
	flagSet := flag.NewFlagSet("status", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris status [--json]")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "Emit machine-readable JSON instead of a human summary.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	ctx := context.Background()

	snap, err := fetchSnapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	if len(snap.Projects) == 0 {
		if *jsonOut {
			out, err := wrapSourcesJSON(nil, nil, nil)
			if err == nil {
				fmt.Println(string(out))
			}
			return 0
		}
		fmt.Println("No projects in the polaris registry yet (`polaris add <path>` / `polaris migrate`).")
		return 0
	}

	projects := snap.Projects

	if *jsonOut {
		out, err := wrapSourcesJSON(projects, snap.GitData, snap.GHData)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	state, err := loadState()
	if err != nil {
		// Non-fatal: status still works without state, just no muting.
		fmt.Fprintf(os.Stderr, "polaris: warning: %v\n", err)
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	attention, active, quiet, mutedAcked, mutedSnoozed := bucket(projects, state, time.Now())

	fmt.Printf("Needs attention (%d):\n", len(attention))
	if len(attention) > 0 {
		for _, p := range attention {
			fmt.Printf("  %-28s  %s%s\n",
				p.Name, projectStateSummary(p), rules.Tags(p))
			fmt.Printf("  %-28s  → %s\n", "", rules.Suggest(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	fmt.Println()
	fmt.Printf("Active (%d):\n", len(active))
	if len(active) > 0 {
		for _, p := range active {
			fmt.Printf("  %-28s  %s%s\n",
				p.Name, projectStateSummary(p), rules.Tags(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	if len(quiet) > 0 {
		// Focused projects are now promoted to the active bucket
		// (rules.Bucket), so the quiet bucket is genuinely "nothing
		// going on" - a compact names line is right; per-row tags here
		// would be noise.
		names := make([]string, 0, len(quiet))
		for _, p := range quiet {
			names = append(names, p.Name)
		}
		fmt.Println()
		fmt.Printf("Idle (%d): %s\n", len(quiet), strings.Join(names, ", "))
	}
	if mutedAcked > 0 || mutedSnoozed > 0 {
		var parts []string
		if mutedAcked > 0 {
			parts = append(parts, fmt.Sprintf("%d acked", mutedAcked))
		}
		if mutedSnoozed > 0 {
			parts = append(parts, fmt.Sprintf("%d snoozed", mutedSnoozed))
		}
		fmt.Println()
		fmt.Printf("Muted: %s\n", strings.Join(parts, ", "))
	}
	return 0
}

// wrapSourcesJSON produces the polaris status --json envelope.
//
// Schema change (beacon-source retirement): the project list now
// rides under `sources.polaris` as the MERGED project array (the
// system-of-record view, augmentations folded in), replacing the old
// raw `sources.beacon` passthrough - that was the *only* place the
// project list appeared in --json, so it had to be replaced, not
// just dropped. `git`/`gh` map keys are retained unchanged for any
// consumer reading them (they're also already merged into each
// project). A consumer that parsed `sources.beacon` must move to
// `sources.polaris`.
func wrapSourcesJSON(
	projects []project.Project,
	gitData map[string]project.GitStatus,
	ghData map[string]project.GHStatus,
) ([]byte, error) {
	sources := map[string]any{}
	if len(projects) > 0 {
		sources["polaris"] = projects
	}
	if len(gitData) > 0 {
		sources["git"] = gitData
	}
	if len(ghData) > 0 {
		sources["gh"] = ghData
	}
	return json.MarshalIndent(map[string]any{"sources": sources}, "", "  ")
}

// gitTag returns a compact " [main +2 -1 dirty]" suffix if the
// project has noteworthy git state, otherwise an empty string.
// ghTag returns a compact " [PR: 1 mine, 2 review]" suffix when the
// project has noteworthy GitHub state, otherwise empty. ReviewRequested
// is highlighted first because it's the strongest "act now" signal.
// claudeTag returns a compact " {claude: 3 sessions, 5m ago}" suffix
// when the project has Claude session history, otherwise empty. The
// recency hint is the strongest signal ("did I leave a session
// mid-task here?"), so it leads.
// agentTag surfaces a phase-15b agent task. A "planned" task is the
// loud one - it's waiting on the user's `polaris approve` - so it
// leads; executed/failed are quieter post-states.
// compactSince renders a duration as a short human string: 45s, 12m,
// 3h, 2d. Coarse on purpose - status is a glance, not a stopwatch.
func bucket(projects []project.Project, state *State, now time.Time) (
	attention, active, quiet []project.Project, mutedAcked, mutedSnoozed int,
) {
	for _, p := range projects {
		if muted, reason := isMuted(p, state, now); muted {
			switch reason {
			case "acked":
				mutedAcked++
			case "snoozed":
				mutedSnoozed++
			}
			continue
		}
		switch rules.Bucket(p) {
		case "attention":
			attention = append(attention, p)
		case "active":
			active = append(active, p)
		default:
			quiet = append(quiet, p)
		}
	}
	return
}

func projectStateSummary(p project.Project) string {
	if p.IsPeriodic {
		if p.CheckOK == nil {
			return "(no check yet)"
		}
		if *p.CheckOK {
			return fmt.Sprintf("OK (%d checks)", len(p.CheckResults))
		}
		var failNames []string
		for _, c := range p.CheckResults {
			if !c.OK {
				failNames = append(failNames, c.Name)
			}
		}
		return fmt.Sprintf("FAILING %d/%d: %s",
			len(failNames), len(p.CheckResults), strings.Join(failNames, ", "))
	}
	if p.Error != "" {
		return fmt.Sprintf("ERROR: %s", p.Error)
	}
	if p.RunningPID != nil {
		tag := fmt.Sprintf("running pid=%d", *p.RunningPID)
		if p.ProgressTotal != nil && *p.ProgressTotal > 0 && p.ProgressDone != nil {
			tag += fmt.Sprintf("  %d/%d", *p.ProgressDone, *p.ProgressTotal)
		}
		if p.RunningElapsed != "" {
			tag += fmt.Sprintf("  elapsed=%s", p.RunningElapsed)
		}
		return tag
	}
	if p.LastCompletion != "" {
		return fmt.Sprintf("finished: %s", p.LastCompletion)
	}
	return "idle"
}

// ----- open ---------------------------------------------------------

func cmdOpen(args []string) int {
	flagSet := flag.NewFlagSet("open", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris open <pattern> [--claude | --code | --terminal]")
		flagSet.PrintDefaults()
	}
	useClaude := flagSet.Bool("claude", false, "Open a claude session in the project working_dir (default).")
	useCode := flagSet.Bool("code", false, "Open the project in VS Code.")
	useTerminal := flagSet.Bool("terminal", false, "Open a Terminal window in the project working_dir.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	count := 0
	for _, b := range []bool{*useClaude, *useCode, *useTerminal} {
		if b {
			count++
		}
	}
	if count > 1 {
		fmt.Fprintln(os.Stderr, "polaris: --claude, --code, --terminal are mutually exclusive.")
		return 2
	}
	positional := flagSet.Args()
	if len(positional) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris open` requires a project pattern.")
		return 2
	}
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris open` takes a single pattern argument.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	switch {
	case *useCode:
		return actions.OpenCode(match.WorkingDir, match.Name)
	case *useTerminal:
		return actions.OpenTerminal(match.WorkingDir, match.Name)
	default:
		return actions.OpenClaude(match.WorkingDir, match.Name)
	}
}

func matchProject(pattern string, projects []project.Project) *project.Project {
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no projects known (empty registry, beacon unavailable).")
		return nil
	}
	for i := range projects {
		if projects[i].Name == pattern {
			return &projects[i]
		}
	}
	patternLower := strings.ToLower(pattern)
	var prefix []*project.Project
	for i := range projects {
		if strings.HasPrefix(strings.ToLower(projects[i].Name), patternLower) {
			prefix = append(prefix, &projects[i])
		}
	}
	if len(prefix) == 1 {
		return prefix[0]
	}
	if len(prefix) > 1 {
		printAmbiguous(pattern, "prefix", prefix)
		return nil
	}
	var substr []*project.Project
	for i := range projects {
		if strings.Contains(strings.ToLower(projects[i].Name), patternLower) {
			substr = append(substr, &projects[i])
		}
	}
	if len(substr) == 1 {
		return substr[0]
	}
	if len(substr) > 1 {
		printAmbiguous(pattern, "substring", substr)
		return nil
	}
	names := make([]string, 0, len(projects))
	for _, p := range projects {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	fmt.Fprintf(os.Stderr, "polaris: no project matches '%s'.\n", pattern)
	fmt.Fprintf(os.Stderr, "polaris: known projects: %s\n", strings.Join(names, ", "))
	return nil
}

func printAmbiguous(pattern, kind string, matches []*project.Project) {
	fmt.Fprintf(os.Stderr,
		"polaris: pattern '%s' matches multiple projects by %s:\n", pattern, kind)
	for _, p := range matches {
		fmt.Fprintf(os.Stderr, "  %s\n", p.Name)
	}
	fmt.Fprintln(os.Stderr, "polaris: be more specific.")
}

// ----- stream -------------------------------------------------------

// streamSchemaVersion is the format version emitted in the hello event.
// Bump on any breaking change to the event vocabulary or payload shape.
const streamSchemaVersion = 1

// cmdStream emits a long-lived NDJSON stream over stdout, suitable for
// always-on consumers (menubar shells, watch loops, jq pipelines).
// Format:
//
//	{"event":"hello","schema_version":1,"ts":"..."}
//	{"event":"snapshot","projects":[...],"ts":"..."}
//	{"event":"attention_enter","project":"...","ts":"..."}
//	{"event":"attention_leave","project":"...","ts":"..."}
//	{"event":"error","message":"...","ts":"..."}
//
// Polls fetchSnapshot at --interval (default 3s) and diffs the attention
// set between ticks. SIGINT/SIGTERM exit cleanly with status 0.
func cmdStream(args []string) int {
	flagSet := flag.NewFlagSet("stream", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris stream [--interval 3s] [--listen 127.0.0.1:7373]")
		fmt.Fprintln(flagSet.Output(),
			"  Default: NDJSON to stdout. --listen serves the same stream")
		fmt.Fprintln(flagSet.Output(),
			"  over TCP (one independent stream per connection) for a")
		fmt.Fprintln(flagSet.Output(),
			"  remote consumer via SSH tunnel. Loopback bind; non-loopback")
		fmt.Fprintln(flagSet.Output(),
			"  warns. SIGINT/SIGTERM exit cleanly.")
		flagSet.PrintDefaults()
	}
	interval := flagSet.Duration("interval", 3*time.Second, "Polling interval.")
	listen := flagSet.String("listen", "", "host:port to serve over TCP (e.g. 127.0.0.1:7373). Empty = stdout.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *interval < 250*time.Millisecond {
		fmt.Fprintln(os.Stderr,
			"polaris: --interval below 250ms is too aggressive for the source fan-out; clamping to 250ms.")
		*interval = 250 * time.Millisecond
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if *listen == "" {
		_ = streamConn(ctx, os.Stdout, *interval)
		return 0
	}

	if !isLoopback(*listen) {
		fmt.Fprintf(os.Stderr,
			"polaris: warning: --listen %s is not loopback - this exposes the "+
				"stream to the network. The intended model is a loopback bind + "+
				"your own SSH tunnel, not polaris listening publicly.\n", *listen)
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: cannot listen on %s: %v\n", *listen, err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "polaris: streaming on %s (Ctrl-C to stop)\n", ln.Addr())
	go func() { <-ctx.Done(); _ = ln.Close() }()
	for {
		conn, aerr := ln.Accept()
		if aerr != nil {
			if ctx.Err() != nil {
				return 0
			}
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = streamConn(ctx, c, *interval)
		}(conn)
	}
}

// streamConn writes the NDJSON protocol (hello, snapshot, then a
// snapshot + attention deltas every interval) to w until ctx is done
// or a write fails. A dropped client ends that connection's loop
// instead of spinning. Shared by the stdout and --listen paths.
func streamConn(ctx context.Context, w io.Writer, interval time.Duration) error {
	enc := json.NewEncoder(w)
	var werr error
	emit := func(event string, payload map[string]any) {
		if werr != nil {
			return
		}
		if payload == nil {
			payload = map[string]any{}
		}
		payload["event"] = event
		payload["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
		werr = enc.Encode(payload)
	}

	emit("hello", map[string]any{"schema_version": streamSchemaVersion})

	snap, err := fetchSnapshot(ctx)
	if err != nil {
		emit("error", map[string]any{"message": err.Error()})
		return werr
	}
	emit("snapshot", map[string]any{"projects": snap.Projects})
	if werr != nil {
		return werr
	}

	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	last := attentionSet(snap.Projects, state, time.Now())

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			next, ferr := fetchSnapshot(ctx)
			if ferr != nil {
				if ctx.Err() != nil {
					return nil
				}
				emit("error", map[string]any{"message": ferr.Error()})
				if werr != nil {
					return werr
				}
				continue
			}
			state, _ = loadState()
			if state == nil {
				state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
			}
			emit("snapshot", map[string]any{"projects": next.Projects})
			cur := attentionSet(next.Projects, state, time.Now())
			for name := range cur {
				if _, was := last[name]; !was {
					emit("attention_enter", map[string]any{"project": name})
				}
			}
			for name := range last {
				if _, still := cur[name]; !still {
					emit("attention_leave", map[string]any{"project": name})
				}
			}
			last = cur
			if werr != nil {
				return werr
			}
		}
	}
}

// isLoopback reports whether host:port binds only the loopback
// interface (the local-first default for --listen).
func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	switch host {
	case "127.0.0.1", "::1", "localhost", "":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// ----- state (ack / snooze) -----------------------------------------

func stateDir() string { return support.Dir() }

func statePath() string {
	return filepath.Join(stateDir(), "state.json")
}

func loadState() (*State, error) {
	s := &State{
		SchemaVersion: stateSchemaVersion,
		Acked:         map[string]AckEntry{},
		Snoozed:       map[string]SnoozeEntry{},
	}
	data, err := os.ReadFile(statePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parse state: %w", err)
	}
	if s.Acked == nil {
		s.Acked = map[string]AckEntry{}
	}
	if s.Snoozed == nil {
		s.Snoozed = map[string]SnoozeEntry{}
	}
	return s, nil
}

func saveState(s *State) error {
	s.SchemaVersion = stateSchemaVersion
	dir := stateDir()
	if dir == "" {
		return errors.New("could not determine state directory (UserHomeDir failed)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := os.Rename(tmp, statePath()); err != nil {
		return fmt.Errorf("rename state: %w", err)
	}
	return nil
}

func isMuted(p project.Project, s *State, now time.Time) (muted bool, reason string) {
	if snz, ok := s.Snoozed[p.Name]; ok && now.Before(snz.Until) {
		return true, "snoozed"
	}
	if ack, ok := s.Acked[p.Name]; ok {
		if rules.Hash(p) == ack.Hash {
			return true, "acked"
		}
	}
	return false, ""
}

// resolveProject resolves a project pattern against the polaris
// registry (the same source `fetchSnapshot` uses). Dispatch
// (open/ack/snooze/log) shares status's source-of-record; the beacon
// project source is retired (steps 2-4) so there is no fallback -
// an empty/unavailable registry is a clear error. matchProject
// prints its own no-match / ambiguity messages, so this stays thin.
func resolveProject(pattern string) (*project.Project, int) {
	if !polarisSrc.Available() {
		fmt.Fprintln(os.Stderr,
			"polaris: no project source available - populate polaris's "+
				"registry (`polaris add <path>` or `polaris migrate`).")
		return nil, 1
	}
	projects, err := polarisSrc.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return nil, 1
	}
	match := matchProject(pattern, projects)
	if match == nil {
		return nil, 1
	}
	return match, 0
}

// ----- ack ----------------------------------------------------------

func cmdAck(args []string) int {
	flagSet := flag.NewFlagSet("ack", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris ack <pattern> [--clear]")
		fmt.Fprintln(flagSet.Output(),
			"  Marks the matched project as acked. It will not appear in the")
		fmt.Fprintln(flagSet.Output(),
			"  attention bucket until its underlying state changes.")
		flagSet.PrintDefaults()
	}
	clear := flagSet.Bool("clear", false, "Remove existing ack instead of adding one.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris ack` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	// Enrich with gh state before hashing so the ack hash reflects every
	// attention-driving source at ack time. Without this, the first
	// status that picks up gh data would compute a different hash and
	// auto-invalidate the ack.
	ctx := context.Background()
	ghData := gh.Snapshot(ctx, []string{match.WorkingDir})
	if hs, ok := ghData[match.WorkingDir]; ok {
		match.GH = &hs
	}

	state, err := loadState()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *clear {
		if _, existed := state.Acked[match.Name]; !existed {
			fmt.Printf("polaris: %s was not acked.\n", match.Name)
			return 0
		}
		delete(state.Acked, match.Name)
		if err := saveState(state); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Printf("polaris: cleared ack for %s.\n", match.Name)
		return 0
	}
	state.Acked[match.Name] = AckEntry{
		TS:   time.Now().UTC(),
		Hash: rules.Hash(*match),
	}
	if err := saveState(state); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: acked %s (state: %s).\n",
		match.Name, projectStateSummary(*match))
	return 0
}

// ----- snooze -------------------------------------------------------

func cmdSnooze(args []string) int {
	flagSet := flag.NewFlagSet("snooze", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris snooze <pattern> [--for <duration>] [--clear]")
		fmt.Fprintln(flagSet.Output(),
			"  Duration uses Go syntax: 1h, 30m, 24h, etc. Default 24h.")
		flagSet.PrintDefaults()
	}
	forStr := flagSet.String("for", "24h", "Snooze duration (Go syntax: 1h, 30m, 24h).")
	clear := flagSet.Bool("clear", false, "Remove existing snooze instead of adding one.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris snooze` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	state, err := loadState()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *clear {
		if _, existed := state.Snoozed[match.Name]; !existed {
			fmt.Printf("polaris: %s was not snoozed.\n", match.Name)
			return 0
		}
		delete(state.Snoozed, match.Name)
		if err := saveState(state); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Printf("polaris: cleared snooze for %s.\n", match.Name)
		return 0
	}
	dur, err := time.ParseDuration(*forStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: invalid duration '%s': %v\n", *forStr, err)
		return 2
	}
	until := time.Now().Add(dur).UTC()
	state.Snoozed[match.Name] = SnoozeEntry{Until: until}
	if err := saveState(state); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: snoozed %s until %s.\n",
		match.Name, until.Local().Format(time.RFC1123))
	return 0
}

// ----- log ----------------------------------------------------------

func cmdLog(args []string) int {
	flagSet := flag.NewFlagSet("log", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris log <pattern> [--lines N] [--follow]")
		fmt.Fprintln(flagSet.Output(),
			"  Tails the most recent log file for the matched project.")
		fmt.Fprintln(flagSet.Output(),
			"  Log basename comes from beacon's last_completion; path is")
		fmt.Fprintln(flagSet.Output(),
			"  resolved by walking the project's working_dir.")
		flagSet.PrintDefaults()
	}
	lines := flagSet.Int("lines", 50, "Number of trailing lines to show.")
	follow := flagSet.Bool("follow", false, "Tail live (Ctrl-C to exit).")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris log` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProject(pattern)
	if match == nil {
		return code
	}

	if match.LastCompletion == "" {
		fmt.Fprintf(os.Stderr,
			"polaris: no log file recorded for %s yet (beacon's last_completion is empty).\n",
			match.Name)
		return 1
	}

	logPath, err := findLogFile(match.WorkingDir, match.LastCompletion)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: could not locate log file '%s' under %s: %v\n",
			match.LastCompletion, match.WorkingDir, err)
		return 1
	}

	fmt.Fprintf(os.Stderr, "polaris: tailing %s\n", logPath)

	tailArgs := []string{"-n", fmt.Sprintf("%d", *lines)}
	if *follow {
		tailArgs = append(tailArgs, "-f")
	}
	tailArgs = append(tailArgs, logPath)
	cmd := exec.Command("tail", tailArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "polaris: tail failed: %v\n", err)
		return 1
	}
	return 0
}

func findLogFile(workingDir, basename string) (string, error) {
	direct := filepath.Join(workingDir, basename)
	if _, err := os.Stat(direct); err == nil {
		return direct, nil
	}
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
	return best, nil
}

// ----- projects (registry listing) ----------------------------------

func cmdProjects(args []string) int {
	flagSet := flag.NewFlagSet("projects", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris projects [--json]")
		fmt.Fprintln(flagSet.Output(),
			"  List projects in polaris's own registry (independent of beacon).")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	if *jsonOut {
		out, err := json.MarshalIndent(map[string]any{
			"registry_dir": registry.Dir(),
			"projects":     configs,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	if len(configs) == 0 {
		fmt.Printf("No projects in polaris registry (%s).\n", registry.Dir())
		fmt.Println("Run `polaris migrate` to copy beacon's projects, or drop TOMLs there yourself.")
		return 0
	}

	fmt.Printf("polaris registry: %s\n", registry.Dir())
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
		fmt.Fprintln(flagSet.Output(), "Usage: polaris migrate")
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
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: registry %s\n", registry.Dir())
	fmt.Printf("polaris: copied %d new project(s) from beacon, skipped %d already present.\n",
		copied, skipped)
	if copied > 0 {
		fmt.Println("polaris: run `polaris projects` to verify.")
	}
	return 0
}

// ----- check (on-demand check execution) ----------------------------

// cmdCheck runs a project's check_command on demand. Foundation for
// phase 11b (eventually polaris runs check schedules itself instead
// of relying on beacon). Resolves the pattern against polaris's own
// registry; falls back gracefully when the registry is empty.
func cmdCheck(args []string) int {
	flagSet := flag.NewFlagSet("check", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris check <pattern> [--json]")
		fmt.Fprintln(flagSet.Output(),
			"  Runs the matched project's check_command in its working_dir.")
		fmt.Fprintln(flagSet.Output(),
			"  Project list comes from polaris's own registry; run")
		fmt.Fprintln(flagSet.Output(),
			"  `polaris migrate` once to import beacon's TOMLs.")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "Emit the full Report as JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris check` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"polaris: no projects in polaris registry (%s).\n"+
				"polaris: run `polaris migrate` to import beacon's TOMLs.\n",
			registry.Dir())
		return 1
	}

	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if !cfg.IsPeriodic() {
		fmt.Fprintf(os.Stderr,
			"polaris: %s is not a periodic project (no check_command in %s).\n",
			cfg.Name, cfg.ConfigPath)
		return 2
	}

	ctx := context.Background()
	report, err := checks.Run(ctx, *cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: check failed to run: %v\n", err)
		return 1
	}

	if *jsonOut {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: marshal report: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
		if report.AllOK() {
			return 0
		}
		return 1
	}

	// Human output: per-check glyph + name, footer with timing.
	fmt.Printf("Checks for %s (%dms, exit=%d):\n",
		report.ProjectName, report.DurationMS, report.ExitCode)
	for _, r := range report.Results {
		glyph := "✓"
		if !r.OK {
			glyph = "✗"
		}
		fmt.Printf("  %s %s", glyph, r.Name)
		if r.Msg != "" {
			fmt.Printf("  - %s", r.Msg)
		}
		fmt.Println()
	}
	if report.AllOK() {
		return 0
	}
	return 1
}

// ----- daemon (periodic check scheduler) ----------------------------

// cmdDaemon runs a long-lived process that executes each periodic
// project's check_command on its check_interval_minutes cadence.
// Results land in ~/Library/Application Support/polaris/check_state.json
// (read by the polaris-native status source) and state transitions
// append to history.jsonl.
//
// Foreground-only today; launchd or `polaris daemon &` is the path
// for keeping it alive across terminal sessions.
func cmdDaemon(args []string) int {
	flagSet := flag.NewFlagSet("daemon", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris daemon [--tick 30s] [--concurrency 4]")
		fmt.Fprintln(flagSet.Output(),
			"  Runs periodic checks on each project's check_interval_minutes.")
		fmt.Fprintln(flagSet.Output(),
			"  Results land in check_state.json; transitions in history.jsonl.")
		flagSet.PrintDefaults()
	}
	tick := flagSet.Duration("tick", 30*time.Second, "Scheduler tick interval (how often we look for due checks).")
	concurrency := flagSet.Int("concurrency", 4, "Maximum concurrent check executions.")
	install := flagSet.Bool("install", false, "Install + load the launchd agent so the daemon survives logout, then exit.")
	uninstall := flagSet.Bool("uninstall", false, "Unload + remove the launchd agent, then exit.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: cannot resolve own path: %v\n", err)
			return 1
		}
		if err := launchd.Install(bin); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.PlistPath()
		fmt.Printf("polaris: launchd agent installed and loaded (%s).\n", plist)
		fmt.Println("polaris: the daemon now runs at login and restarts if it dies.")
		fmt.Println("polaris: undo with `polaris daemon --uninstall`.")
		return 0
	}
	if *uninstall {
		if err := launchd.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("polaris: launchd agent unloaded and removed.")
		return 0
	}

	store, err := checks.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	history, err := checks.OpenHistory()
	if err != nil {
		// Non-fatal: daemon still runs without history, just no
		// transition log. Print a warning and continue.
		fmt.Fprintf(os.Stderr, "polaris: warning: history disabled: %v\n", err)
		history = nil
	}

	sched := &checks.Scheduler{
		Store:       store,
		History:     history,
		TickEvery:   *tick,
		Concurrency: *concurrency,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := sched.Run(ctx, registry.Load); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	return 0
}

// ----- history -------------------------------------------------------

// cmdHistory prints the most recent state-transition events from
// history.jsonl. Useful as a post-mortem ("what happened overnight")
// without needing to keep the menubar open.
func cmdHistory(args []string) int {
	flagSet := flag.NewFlagSet("history", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris history [--n N] [--json]")
		fmt.Fprintln(flagSet.Output(),
			"  Reads polaris's history.jsonl. Each line is one transition")
		fmt.Fprintln(flagSet.Output(),
			"  (check_failed, check_recovered, first_check, etc.).")
		flagSet.PrintDefaults()
	}
	n := flagSet.Int("n", 20, "Number of trailing entries to show (0 for all).")
	jsonOut := flagSet.Bool("json", false, "Emit raw NDJSON instead of formatted lines.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	history, err := checks.OpenHistory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	entries, err := history.Tail(*n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if len(entries) == 0 {
		fmt.Println("No history yet (run `polaris daemon` to start recording).")
		return 0
	}
	if *jsonOut {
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
// polaris's own registry (same path as `polaris check`).
func cmdSessions(args []string) int {
	flagSet := flag.NewFlagSet("sessions", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris sessions <pattern> [--view] [--n N] [--json]")
		fmt.Fprintln(flagSet.Output(),
			"  Lists Claude sessions for the matched project (newest first).")
		fmt.Fprintln(flagSet.Output(),
			"  --view shows a session's recent turns (most recent, or --session ID).")
		flagSet.PrintDefaults()
	}
	view := flagSet.Bool("view", false, "Show recent conversation turns of a session.")
	session := flagSet.String("session", "", "With --view: target this session id (default: most recent).")
	n := flagSet.Int("n", 0, "Limit: sessions listed, or turns shown with --view (0 = sensible default).")
	jsonOut := flagSet.Bool("json", false, "Emit JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris sessions` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"polaris: no projects in polaris registry (%s).\n"+
				"polaris: run `polaris migrate` to import beacon's TOMLs.\n",
			registry.Dir())
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	sessions, err := claude.Sessions(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: reading sessions for %s: %v\n", cfg.Name, err)
		return 1
	}
	if len(sessions) == 0 {
		fmt.Printf("No Claude sessions for %s (%s).\n", cfg.Name, cfg.WorkingDir)
		return 0
	}

	if *view {
		turns := *n
		if turns == 0 {
			turns = 20
		}
		latest := sessions[0]
		if *session != "" {
			found := false
			for _, s := range sessions {
				if s.ID == *session {
					latest = s
					found = true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr,
					"polaris: no session %q for %s.\n", *session, cfg.Name)
				return 1
			}
		}
		tr, err := claude.Transcript(latest.Path, turns)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: reading transcript: %v\n", err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			for _, t := range tr {
				_ = enc.Encode(t)
			}
			return 0
		}
		title := latest.Title
		if title == "" {
			title = "(untitled)"
		}
		fmt.Printf("%s - session %s - %q (%d turns shown)\n\n",
			cfg.Name, shortID(latest.ID), title, len(tr))
		for _, t := range tr {
			who := t.Role
			if who == "assistant" {
				who = "claude"
			}
			fmt.Printf("[%s] %s\n", who, t.Text)
		}
		return 0
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(sessions)
		return 0
	}

	limit := len(sessions)
	if *n > 0 && *n < limit {
		limit = *n
	}
	fmt.Printf("Claude sessions for %s (%d total):\n\n", cfg.Name, len(sessions))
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
	fmt.Printf("\nView the latest: polaris sessions %s --view\n", pattern)
	return 0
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
// self-description (see SPEC.md); `polaris add` materializes it into
// the central registry.
func cmdInit(args []string) int {
	flagSet := flag.NewFlagSet("init", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris init [path] [--name NAME] [--force]")
		fmt.Fprintln(flagSet.Output(), "  Writes polaris.toml (default: current dir). See SPEC.md.")
		flagSet.PrintDefaults()
	}
	nameFlag := flagSet.String("name", "", "Project name (default: basename of the target dir).")
	force := flagSet.Bool("force", false, "Overwrite an existing polaris.toml.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	target := "."
	if rest := flagSet.Args(); len(rest) == 1 {
		target = rest[0]
	} else if len(rest) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris init` takes at most one path.")
		return 2
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	manifestPath := registry.ManifestPath(abs)
	if _, err := os.Stat(manifestPath); err == nil && !*force {
		fmt.Fprintf(os.Stderr,
			"polaris: %s already exists (use --force to overwrite).\n", manifestPath)
		return 1
	}
	projName := *nameFlag
	if projName == "" {
		projName = filepath.Base(abs)
	}
	content := fmt.Sprintf(registry.ManifestTemplate, projName, abs)
	if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: write manifest: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: wrote %s\n", manifestPath)
	fmt.Println("polaris: edit it (uncomment a mode), then `polaris add " + target + "`.")
	return 0
}

// cmdAdd reads a project's in-repo polaris.toml, validates it against
// the SPEC contract, and materializes it into the central registry.
// Idempotent - re-run to re-sync after editing the manifest.
func cmdAdd(args []string) int {
	flagSet := flag.NewFlagSet("add", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris add <path>")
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
		fmt.Fprintln(os.Stderr, "polaris: `polaris add` requires a project path.")
		return 2
	}
	abs, err := filepath.Abs(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	cfg, err := registry.LoadManifest(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	out, err := registry.Register(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	mode := "periodic"
	if cfg.IsLongRunning() {
		mode = "long-running"
	}
	fmt.Printf("polaris: registered %q (%s) -> %s\n", cfg.Name, mode, out)
	fmt.Println("polaris: `polaris status` will now include it.")
	return 0
}

// cmdRemove un-tracks a project: deletes its materialized registry
// entry. It deliberately does NOT delete the project's in-repo
// polaris.toml (the source of truth, SPEC §1) - re-add anytime with
// `polaris add <path>`. The pattern resolves against the registry
// like ack/snooze/ask, so a prefix works.
func cmdRemove(args []string) int {
	flagSet := flag.NewFlagSet("remove", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris remove <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Un-tracks the project (deletes its registry entry). The in-repo")
		fmt.Fprintln(flagSet.Output(),
			"  polaris.toml is untouched; re-add with `polaris add <path>`.")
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
		fmt.Fprintln(os.Stderr, "polaris: `polaris remove` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	out, err := registry.Remove(cfg.Name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: removed %q from the registry (%s).\n", cfg.Name, out)
	fmt.Printf("polaris: in-repo polaris.toml untouched; re-add with `polaris add %s`.\n",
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

// resolveConfig resolves a project pattern against polaris's registry,
// mirroring cmdCheck. Returns nil + an exit code on any failure.
func resolveConfig(pattern string) (*registry.ProjectConfig, int) {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return nil, 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"polaris: no projects in polaris registry (%s).\n"+
				"polaris: run `polaris migrate` or `polaris add <path>`.\n",
			registry.Dir())
		return nil, 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return nil, 1
	}
	return cfg, 0
}

// cmdRun starts a project's run_command detached, in its own process
// group so it survives polaris exiting. Output goes to a polaris
// run-log. This is an explicit verb - never daemon-triggered.
func cmdRun(args []string) int {
	flagSet := flag.NewFlagSet("run", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris run <pattern>")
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
		fmt.Fprintln(os.Stderr, "polaris: `polaris run` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.RunCommand) == "" {
		fmt.Fprintf(os.Stderr,
			"polaris: %s has no run_command in its manifest (%s).\n"+
				"polaris: add `run_command = \"...\"` and `polaris add` to re-sync.\n",
			cfg.Name, cfg.ConfigPath)
		return 2
	}

	pid, logPath, err := startDetachedRun(cfg, cfg.RunCommand)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: failed to start %s: %v\n", cfg.Name, err)
		return 1
	}
	fmt.Printf("polaris: started %s (pid %d, detached).\n", cfg.Name, pid)
	fmt.Printf("polaris: output -> %s\n", logPath)
	if cfg.ProcessPattern != "" {
		fmt.Printf("polaris: track with `polaris status`; stop with `polaris stop %s`.\n", rest[0])
	}
	return 0
}

// startDetachedRun launches `command` via /bin/sh -c in the project's
// working_dir, detached in its own process group so it outlives the
// polaris CLI, with stdout+stderr appended to the project's polaris
// run-log. Shared by `polaris run` (run_command) and `polaris next`
// (the dequeued queue_file line). Returns the pid and log path.
func startDetachedRun(cfg *registry.ProjectConfig, command string) (int, string, error) {
	logDir := support.LogDir()
	if logDir == "" {
		return 0, "", errors.New("cannot determine home dir for run-log")
	}
	_ = os.MkdirAll(logDir, 0o755)
	logPath := filepath.Join(logDir, "polaris-run-"+logSlug(cfg.Name)+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, "", fmt.Errorf("cannot open run-log: %w", err)
	}
	defer lf.Close()
	fmt.Fprintf(lf, "\n=== polaris run %s @ %s ===\n%s\n",
		cfg.Name, time.Now().Format(time.RFC3339), command)

	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = cfg.WorkingDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	// Own process group so the job outlives the polaris CLI exiting.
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
// starts it detached (same mechanism as `polaris run`). The dequeue
// is committed (file rewritten atomically) BEFORE the process starts:
// a crash in between loses one queued item rather than risking a
// double-run - the safer failure direction. No cross-process lock
// (single-user CLI); concurrent `polaris next` is last-writer-wins on
// the rewrite, documented not guarded. Explicit verb; never
// daemon-triggered.
func cmdNext(args []string) int {
	flagSet := flag.NewFlagSet("next", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris next <pattern>")
		fmt.Fprintln(flagSet.Output(),
			"  Dequeues the next line from the project's queue_file and")
		fmt.Fprintln(flagSet.Output(),
			"  starts it detached (like `polaris run`). Blank/# lines skipped.")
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
		fmt.Fprintln(os.Stderr, "polaris: `polaris next` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.QueueFile) == "" {
		fmt.Fprintf(os.Stderr,
			"polaris: %s has no queue_file in its manifest (%s).\n",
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
			fmt.Printf("polaris: %s queue is empty (no %s).\n", cfg.Name, qpath)
			return 0
		}
		fmt.Fprintf(os.Stderr, "polaris: cannot read queue_file %s: %v\n", qpath, err)
		return 1
	}
	item, remaining, ok := dequeueQueueLine(string(raw))
	if !ok {
		fmt.Printf("polaris: %s queue is empty (nothing runnable in %s).\n",
			cfg.Name, qpath)
		return 0
	}
	// Commit the dequeue before starting (atomic tmp+rename).
	if err := atomicWrite(qpath, []byte(remaining)); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: failed to update queue_file: %v\n", err)
		return 1
	}
	pid, logPath, err := startDetachedRun(cfg, item)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: dequeued %q but failed to start: %v\n"+
				"polaris: it was removed from the queue; re-add it manually if needed.\n",
			item, err)
		return 1
	}
	fmt.Printf("polaris: started next for %s: %s (pid %d, detached).\n",
		cfg.Name, item, pid)
	fmt.Printf("polaris: output -> %s\n", logPath)
	return 0
}

// cmdStop kills a long-running project's process, identified by its
// manifest process_pattern (the same pattern the longrun source uses
// to detect liveness). Explicit verb; never daemon-triggered.
func cmdStop(args []string) int {
	flagSet := flag.NewFlagSet("stop", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris stop <pattern>")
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
		fmt.Fprintln(os.Stderr, "polaris: `polaris stop` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if strings.TrimSpace(cfg.ProcessPattern) == "" {
		fmt.Fprintf(os.Stderr,
			"polaris: %s has no process_pattern (not a long-running project); nothing to stop.\n",
			cfg.Name)
		return 2
	}

	pgrep := exec.Command("pgrep", "-f", cfg.ProcessPattern)
	out, _ := pgrep.Output()
	pids := strings.Fields(strings.TrimSpace(string(out)))
	if len(pids) == 0 {
		fmt.Printf("polaris: %s is not running (no process matches %q).\n",
			cfg.Name, cfg.ProcessPattern)
		return 0
	}
	kill := append([]string{"-TERM"}, pids...)
	if err := exec.Command("kill", kill...).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: kill failed: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: sent SIGTERM to %s (pid %s).\n",
		cfg.Name, strings.Join(pids, ", "))
	return 0
}

// ----- ask / approve (phase 15b: agent orchestration, dry-run-first) -

// cmdAsk runs a headless Claude agent against a project. Default
// --mode plan is read-only dry-run-first: Claude proposes, changes
// nothing, the plan is stored, and an explicit `polaris approve`
// executes it. Non-plan modes (acceptEdits/dontAsk/bypassPermissions)
// are the user's explicit "approve in advance" path - they execute
// immediately with no approve step. Flags precede positionals
// (stdlib flag): polaris ask --mode plan <pattern> <task...>
func cmdAsk(args []string) int {
	flagSet := flag.NewFlagSet("ask", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris ask [--mode plan|acceptEdits|dontAsk|bypassPermissions] <pattern> <task...>")
		fmt.Fprintln(flagSet.Output(),
			"  Default --mode plan: read-only; stores a plan for `polaris approve`.")
		fmt.Fprintln(flagSet.Output(),
			"  Non-plan modes execute immediately (approve-in-advance / auto).")
		flagSet.PrintDefaults()
	}
	mode := flagSet.String("mode", "plan", "claude permission mode")
	model := flagSet.String("model", "",
		"claude model (sonnet|opus|haiku or a full id; empty = claude default)")
	effort := flagSet.String("effort", "",
		"claude effort level (low|medium|high; empty = default)")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if !agents.ValidModes[*mode] {
		fmt.Fprintf(os.Stderr,
			"polaris: invalid --mode %q (plan|acceptEdits|dontAsk|bypassPermissions|default).\n", *mode)
		return 2
	}
	rest := flagSet.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris ask [--mode M] <pattern> <task...>")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	task := strings.Join(rest[1:], " ")

	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	now := time.Now().UTC()
	st := &agents.State{Project: cfg.Name, Task: task, Model: *model, Effort: *effort, CreatedAt: now}
	// Record Running before the (blocking) subprocess so a concurrent
	// `polaris status` in another terminal sees the agent in flight.
	st.Phase = agents.Running
	_ = store.Set(st)

	if *mode == "plan" {
		fmt.Printf("polaris: planning (read-only) for %s - this consumes Claude quota...\n", cfg.Name)
	} else {
		fmt.Printf("polaris: running agent on %s in --mode %s (autonomous, no approve step)...\n", cfg.Name, *mode)
	}
	// Cancellable: Ctrl-C / SIGTERM aborts the in-flight claude
	// instead of orphaning it (the old context.Background() couldn't).
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	out, runErr := agents.Run(ctx, cfg.WorkingDir, task, *mode, *model, *effort)
	if runErr != nil {
		st.Phase = agents.Failed
		st.Err = runErr.Error()
		_ = store.Set(st)
		fmt.Fprintf(os.Stderr, "polaris: agent failed: %v\n", runErr)
		return 1
	}
	if *mode == "plan" {
		st.Plan = out
		st.Phase = agents.Planned
		_ = store.Set(st)
		fmt.Printf("\n--- proposed plan (%s) ---\n%s\n\n", cfg.Name, out)
		fmt.Printf("polaris: review above, then `polaris approve %s` to execute.\n", rest[0])
		return 0
	}
	st.Plan = out
	st.Phase = agents.Executed
	_ = store.Set(st)
	fmt.Printf("\n--- agent output (%s, --mode %s) ---\n%s\n", cfg.Name, *mode, out)
	return 0
}

// cmdApprove executes the plan a prior `polaris ask` (plan mode)
// stored, this time with write permission (acceptEdits). Requires a
// project whose recorded agent task is still in the Planned phase -
// the dry-run-first gate: nothing executes that wasn't planned and
// explicitly approved.
func cmdApprove(args []string) int {
	flagSet := flag.NewFlagSet("approve", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris approve <pattern> | --run <id> | --all")
		fmt.Fprintln(flagSet.Output(),
			"  Executes a planned task with write permission (acceptEdits).")
		fmt.Fprintln(flagSet.Output(),
			"  <pattern>: a prior `polaris ask`. --run/--all: runner-produced")
		fmt.Fprintln(flagSet.Output(),
			"  awaiting-approval AgentRuns (the aggregated review surface).")
		flagSet.PrintDefaults()
	}
	allRuns := flagSet.Bool("all", false, "execute every awaiting-approval AgentRun")
	runID := flagSet.String("run", "", "execute exactly this AgentRun id")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// AgentRun aggregated-approval path (runner output). The legacy
	// single-pattern State path below is byte-unchanged.
	if *allRuns || *runID != "" {
		return approveRuns(*allRuns, *runID)
	}
	rest := flagSet.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris approve` requires a single project pattern (or --run/--all).")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	st := store.Get(cfg.Name)
	if st == nil {
		fmt.Fprintf(os.Stderr, "polaris: no agent task recorded for %s - run `polaris ask` first.\n", cfg.Name)
		return 1
	}
	if st.Phase != agents.Planned {
		fmt.Fprintf(os.Stderr,
			"polaris: %s agent task is %q, not 'planned' - nothing to approve.\n",
			cfg.Name, st.Phase)
		return 1
	}
	fmt.Printf("polaris: executing approved plan for %s (write permission)...\n", cfg.Name)
	st.Phase = agents.Running
	_ = store.Set(st)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	out, runErr := agents.Execute(ctx, cfg.WorkingDir, st.Task, st.Model, st.Effort)
	if runErr != nil {
		st.Phase = agents.Failed
		st.Err = runErr.Error()
		_ = store.Set(st)
		fmt.Fprintf(os.Stderr, "polaris: execute failed: %v\n", runErr)
		return 1
	}
	st.Phase = agents.Executed
	st.Err = ""
	_ = store.Set(st)
	fmt.Printf("\n--- agent output (%s) ---\n%s\n", cfg.Name, out)
	return 0
}

// ----- ui (phase 13: interactive terminal UI) -----------------------

// cmdUI runs the SSH-friendly interactive TUI. In-process consumer:
// the fetch closure calls fetchSnapshot + rules directly (no stream
// parsing); dispatch shells back to this same binary so the TUI need
// not import internal/actions. Refuses non-TTY stdout so
// `polaris ui | cat` / non-interactive ssh degrades cleanly to a
// message instead of a crash.
func cmdUI(args []string) int {
	flagSet := flag.NewFlagSet("ui", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris ui [--interval 3s]")
		fmt.Fprintln(flagSet.Output(), "  Interactive status + dispatch. Keyboard only (SSH-safe).")
		flagSet.PrintDefaults()
	}
	interval := flagSet.Duration("interval", 3*time.Second, "Live refresh interval.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fi, _ := os.Stdout.Stat(); fi == nil || fi.Mode()&os.ModeCharDevice == 0 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris ui` needs an interactive terminal. Use `polaris status` for non-interactive output.")
		return 1
	}

	fetch := func(ctx context.Context) ([]tui.Row, error) {
		snap, err := fetchSnapshot(ctx)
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
			rows = append(rows, tui.Row{
				Name:    p.Name,
				Bucket:  rules.Bucket(p),
				Summary: projectStateSummary(p),
				Tags:    rules.Tags(p),
				Action:  rules.Suggest(p),
			})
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

	if err := tui.Run(tui.New(fetch, dispatch, *interval)); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: tui: %v\n", err)
		return 1
	}
	return 0
}

// ----- sync (phase 12: one-way export to a sink) --------------------

// cmdSync pushes polaris's current per-project status to a downstream
// sink. STRICTLY ONE-WAY and contractual (SPEC §6): the sink is never
// read back into polaris state. Only target today: notion. Flags
// follow the target (stdlib flag quirk): polaris sync notion --dry-run
func cmdSync(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris sync notion [--dry-run]")
		return 2
	}
	target := args[0]
	if target != "notion" {
		fmt.Fprintf(os.Stderr, "polaris: unknown sync target %q (only: notion)\n", target)
		return 2
	}
	flagSet := flag.NewFlagSet("sync notion", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris sync notion [--dry-run]")
		fmt.Fprintln(flagSet.Output(), "  One-way push of current status to a Notion DB. Notion is a")
		fmt.Fprintln(flagSet.Output(), "  sink, never read back. Config: POLARIS_NOTION_TOKEN +")
		fmt.Fprintln(flagSet.Output(), "  POLARIS_NOTION_DB, or notion.toml in the support dir.")
		flagSet.PrintDefaults()
	}
	dryRun := flagSet.Bool("dry-run", false, "Print intended upserts; make no Notion API calls.")
	if err := flagSet.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	var cfg notionsink.Config
	if !*dryRun {
		c, err := notionsink.LoadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		cfg = c
	}

	ctx := context.Background()
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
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
		fmt.Println("polaris: nothing to sync (no unmuted projects).")
		return 0
	}

	logf := func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, "polaris: notion: "+format+"\n", a...)
	}
	r, err := notionsink.Push(ctx, cfg, rows, *dryRun, logf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *dryRun {
		fmt.Printf("polaris: dry-run - %d project(s) would be upserted to Notion.\n", len(rows))
		return 0
	}
	fmt.Printf("polaris: notion sync done - %d created, %d updated, %d failed.\n",
		r.Created, r.Updated, r.Failed)
	if r.Failed > 0 {
		return 1
	}
	return 0
}
