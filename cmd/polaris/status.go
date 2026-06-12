package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/approvals"
	"github.com/example-org/private-repo/internal/cache"
	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/rules"
	"github.com/example-org/private-repo/internal/sources/claude"
	"github.com/example-org/private-repo/internal/sources/gh"
	"github.com/example-org/private-repo/internal/sources/git"
	polarisSrc "github.com/example-org/private-repo/internal/sources/polaris"
	"github.com/example-org/private-repo/internal/sources/vscode"
	"github.com/example-org/private-repo/internal/stream"
	"github.com/example-org/private-repo/internal/support"
	"github.com/example-org/private-repo/internal/watch"
)

// ghIsOnPath reports whether `gh` is on PATH (cheap LookPath, no
// network). Used by fetchSnapshot for offline detection.
func ghIsOnPath() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// snapshot is the merged cross-source view that drives both status
// rendering and the stream protocol. Populated by fetchSnapshot.
type snapshot struct {
	Projects   []project.Project
	GitData    map[string]project.GitStatus
	GHData     map[string]project.GHStatus
	ClaudeData map[string]project.ClaudeStatus
	VSCodeData map[string]bool
	// Offline is true when network-dependent sources (gh) returned
	// empty results, suggesting the machine has no connectivity.
	// The cache may still have served stale data for those sources.
	Offline bool
}

// fetchSnapshot is the shared pipeline behind cmdStatus and cmdStream.
// The polaris registry is the sole project source (the beacon source
// adapter was retired 2026-05). Augmentation sources (git, gh) fan
// out via errgroup against the project list. Source-level errors
// below the primary are swallowed inside each source's Fetch - they
// never abort the snapshot.
func fetchSnapshot(ctx context.Context) (*snapshot, error) {
	// Cache-first: return a recently-fetched snapshot if available,
	// avoiding the full source fan-out on rapid successive calls
	// (web dashboard refresh, back-to-back CLI commands, MCP). The
	// always-on `polaris stream` path bypasses this via
	// fetchSnapshotFresh so its --interval cadence isn't silently capped
	// at the 5s cache TTL.
	if cached := cache.Read(5 * time.Second); cached != nil {
		// The cache stores only merged Projects; reconstruct the git/gh
		// maps the --json / MCP output need from those merged pointers
		// (claude/vscode maps aren't read off the cache path).
		gitData, ghData := sourceMapsFromProjects(cached.Projects)
		return &snapshot{
			Projects: cached.Projects,
			GitData:  gitData,
			GHData:   ghData,
		}, nil
	}
	return fetchSnapshotFresh(ctx)
}

// sourceMapsFromProjects rebuilds the working_dir-keyed git/gh maps from
// the merged project pointers -- the cache stores Projects once, so these
// are derived on read rather than serialized a second time.
func sourceMapsFromProjects(projects []project.Project) (map[string]project.GitStatus, map[string]project.GHStatus) {
	gitData := make(map[string]project.GitStatus, len(projects))
	ghData := make(map[string]project.GHStatus, len(projects))
	for _, p := range projects {
		if p.Git != nil {
			gitData[p.WorkingDir] = *p.Git
		}
		if p.GH != nil {
			ghData[p.WorkingDir] = *p.GH
		}
	}
	return gitData, ghData
}

// fetchSnapshotFresh runs the full source fan-out with NO cache read and
// warms the cache for other consumers. The stream loop uses it so every
// tick reflects fresh source state at the requested interval; the
// cache-first fetchSnapshot otherwise capped effective stream freshness
// at the cache TTL. CLI/web/MCP keep cache-first fetchSnapshot.
func fetchSnapshotFresh(ctx context.Context) (*snapshot, error) {
	log.Debugf("fetchSnapshotFresh: full source fan-out")

	// Beacon-source retirement (steps 2-4): the polaris registry is
	// the sole project source. Beacon the app / its history / the
	// `polaris migrate` on-ramp are unaffected - only the
	// `beacon status --json` project adapter is gone.
	var projects []project.Project
	var configs []registry.ProjectConfig
	if polarisSrc.Available() {
		ps, cfgs, err := polarisSrc.FetchWithConfigs(ctx)
		if err != nil {
			return nil, err
		}
		projects = ps
		configs = cfgs // reused for mergeMonitorState below (no second registry parse)
	} else {
		return nil, errors.New(
			"no project source available - populate polaris's registry " +
				"(`polaris add <path>` or `polaris migrate`)")
	}

	log.Debugf("fetchSnapshot: %d projects from registry", len(projects))

	snap := &snapshot{Projects: projects}
	if len(projects) == 0 {
		return snap, nil
	}

	workingDirs := make([]string, 0, len(projects))
	for _, p := range projects {
		workingDirs = append(workingDirs, p.WorkingDir)
	}

	// ghOnPath tracks whether gh is on PATH before the fan-out,
	// so we can distinguish "gh not installed" from "gh failed
	// (likely offline)" after the fan-out completes. Uses a cheap
	// LookPath (no network) instead of gh.Available which runs
	// `gh auth status` (network).
	ghOnPath := ghIsOnPath()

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

	// Offline detection: if gh is installed but returned zero
	// results for a non-trivial project set, we are likely offline.
	// The gh source already serves cached data when fresh; an empty
	// result means the cache expired AND the network call failed.
	if ghOnPath && len(workingDirs) > 0 && len(snap.GHData) == 0 {
		snap.Offline = true
		log.Infof("offline: gh source unavailable (returned empty for %d projects)", len(workingDirs))
		// Attempt to serve stale cache data for gh even past TTL
		// (reconstructed from the cached merged projects).
		if stale := cache.Read(24 * time.Hour); stale != nil {
			if _, staleGH := sourceMapsFromProjects(stale.Projects); len(staleGH) > 0 {
				snap.GHData = staleGH
				log.Debugf("offline: serving stale gh cache (%d entries)", len(staleGH))
			}
		}
	}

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

	// Merge monitor state from the persisted monitor.json. The
	// health_url comes from the registry config, the current status from
	// the monitor state file. This is a cheap read (no HTTP); actual
	// checks happen via `polaris monitor`. Reuse the configs
	// FetchWithConfigs already parsed -- no second registry.Load() per
	// snapshot.
	if configs != nil {
		mergeMonitorState(snap.Projects, configs)
	}

	// Warm the cache so subsequent callers within the TTL skip the
	// full fan-out. Only the merged Projects are stored; the per-source
	// maps are reconstructible from them (sourceMapsFromProjects). Write
	// errors are non-fatal.
	_ = cache.Write(&cache.Entry{Projects: snap.Projects})

	return snap, nil
}

// mergeMonitorState populates project.MonitorInfo on each project that
// has a health_url and existing monitor state. Configs are passed in by
// the caller to avoid a redundant registry.Load().
func mergeMonitorState(projects []project.Project, configs []registry.ProjectConfig) {
	// Build a name -> health_url map.
	healthURLs := make(map[string]string, len(configs))
	for _, c := range configs {
		if c.HealthURL != "" {
			healthURLs[c.Name] = c.HealthURL
		}
	}
	if len(healthURLs) == 0 {
		return
	}

	ms := monitor.LoadState()
	for i := range projects {
		url, ok := healthURLs[projects[i].Name]
		if !ok {
			continue
		}
		ps, has := ms.Projects[projects[i].Name]
		if !has {
			// health_url configured but no check run yet.
			projects[i].Monitor = &project.MonitorInfo{
				URL:    url,
				Status: "unknown",
			}
			continue
		}
		mi := &project.MonitorInfo{
			URL:             url,
			Status:          string(ps.CurrentStatus),
			Latency:         latencyFromHistory(ps),
			ConsecutiveDown: ps.ConsecutiveDown,
		}
		if !ps.LastChecked.IsZero() {
			mi.LastChecked = ps.LastChecked.Format(time.RFC3339)
		}
		projects[i].Monitor = mi
	}
}

// mergeMonitorStateForProject populates Monitor on a single project.
// Used by cmdAck to enrich before hashing without loading the full
// project list.
func mergeMonitorStateForProject(p *project.Project) {
	configs, err := registry.Load()
	if err != nil {
		return
	}
	var healthURL string
	for _, c := range configs {
		if c.Name == p.Name && c.HealthURL != "" {
			healthURL = c.HealthURL
			break
		}
	}
	if healthURL == "" {
		return
	}
	ms := monitor.LoadState()
	ps, has := ms.Projects[p.Name]
	if !has {
		p.Monitor = &project.MonitorInfo{
			URL:    healthURL,
			Status: "unknown",
		}
		return
	}
	mi := &project.MonitorInfo{
		URL:             healthURL,
		Status:          string(ps.CurrentStatus),
		Latency:         latencyFromHistory(ps),
		ConsecutiveDown: ps.ConsecutiveDown,
	}
	if !ps.LastChecked.IsZero() {
		mi.LastChecked = ps.LastChecked.Format(time.RFC3339)
	}
	p.Monitor = mi
}

// latencyFromHistory returns the most recent latency from the project's
// history, or 0 if no history is available.
func latencyFromHistory(ps monitor.ProjectState) int64 {
	if len(ps.History) == 0 {
		return 0
	}
	return ps.History[len(ps.History)-1].Latency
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
		fmt.Fprintln(flagSet.Output(), "Usage: polaris status [--json] [--tag TAG] [--group GROUP]")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "Emit machine-readable JSON instead of a human summary.")
	tag := flagSet.String("tag", "", "Filter to projects with this tag.")
	group := flagSet.String("group", "", "Filter to projects in this group.")
	byGroup := flagSet.Bool("by-group", false, "Section the output by project group instead of by attention bucket.")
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

	projects := filterByGroup(filterByTag(snap.Projects, *tag), *group)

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

	if *byGroup {
		return printByGroup(projects, state)
	}

	attention, active, quiet, mutedAcked, mutedSnoozed := bucket(projects, state, time.Now())

	fmt.Printf("Needs attention (%d):\n", len(attention))
	if len(attention) > 0 {
		for _, p := range attention {
			fmt.Printf("  %-28s  %s%s%s\n",
				p.Name, projectStateSummary(p), rules.Tags(p), groupTag(p))
			fmt.Printf("  %-28s  -> %s\n", "", rules.Suggest(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	fmt.Println()
	fmt.Printf("Active (%d):\n", len(active))
	if len(active) > 0 {
		for _, p := range active {
			fmt.Printf("  %-28s  %s%s%s\n",
				p.Name, projectStateSummary(p), rules.Tags(p), groupTag(p))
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
	if snap.Offline {
		fmt.Println()
		fmt.Println("(offline: gh data unavailable, showing cached data where possible)")
	}
	return 0
}

// groupTag is the per-row group annotation in the default (bucketed)
// status view: " ·<group>" when the project belongs to a group, else
// "". Distinct prefix so it reads apart from rules.Tags' "[...]".
func groupTag(p project.Project) string {
	if p.Group == "" {
		return ""
	}
	return " ·" + p.Group
}

// printByGroup renders status sectioned by project group instead of by
// attention bucket (`polaris status --by-group`). Groups appear in
// registry order (sorted by name) with their emoji; ungrouped projects
// trail in an "Ungrouped" section. Attention rows still get their
// one-line suggestion so the grouped view stays actionable.
func printByGroup(projects []project.Project, state *State) int {
	now := time.Now()
	attention, _, _, mutedAcked, mutedSnoozed := bucket(projects, state, now)
	attn := make(map[string]bool, len(attention))
	for _, p := range attention {
		attn[p.Name] = true
	}

	groups, _ := registry.LoadGroups()
	emoji := make(map[string]string, len(groups))
	order := make([]string, 0, len(groups))
	for _, g := range groups {
		emoji[g.Name] = g.Emoji
		order = append(order, g.Name)
	}

	byGroup := make(map[string][]project.Project)
	for _, p := range projects {
		byGroup[p.Group] = append(byGroup[p.Group], p)
	}

	printSection := func(name string, ps []project.Project) {
		if len(ps) == 0 {
			return
		}
		head := name
		if e := emoji[name]; e != "" {
			head = e + " " + name
		}
		fmt.Printf("%s (%d):\n", head, len(ps))
		for _, p := range ps {
			fmt.Printf("  %-28s  %s%s\n", p.Name, projectStateSummary(p), rules.Tags(p))
			if attn[p.Name] {
				fmt.Printf("  %-28s  -> %s\n", "", rules.Suggest(p))
			}
		}
		fmt.Println()
	}

	for _, name := range order {
		printSection(name, byGroup[name])
	}
	printSection("Ungrouped", byGroup[""])

	if mutedAcked > 0 || mutedSnoozed > 0 {
		var parts []string
		if mutedAcked > 0 {
			parts = append(parts, fmt.Sprintf("%d acked", mutedAcked))
		}
		if mutedSnoozed > 0 {
			parts = append(parts, fmt.Sprintf("%d snoozed", mutedSnoozed))
		}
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
// attentionDecayHours returns the configured attention decay threshold
// in hours. Default is 24. A value of 0 means disabled.
func attentionDecayHours() int {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return 24
	}
	if prefs.AttentionDecayHours < 0 {
		return 0
	}
	if prefs.AttentionDecayHours == 0 {
		return 24 // default
	}
	return prefs.AttentionDecayHours
}

func bucket(projects []project.Project, state *State, now time.Time) (
	attention, active, quiet []project.Project, mutedAcked, mutedSnoozed int,
) {
	decayHours := attentionDecayHours()
	stateChanged := false

	for _, p := range projects {
		if muted, reason := isMuted(p, state, now); muted {
			switch reason {
			case "acked":
				mutedAcked++
			case "snoozed":
				mutedSnoozed++
			}
			// Project is muted; clear its attention timestamp.
			if _, tracked := state.AttentionTimestamps[p.Name]; tracked {
				delete(state.AttentionTimestamps, p.Name)
				stateChanged = true
			}
			continue
		}
		b := rules.Bucket(p)
		if b == "attention" {
			hash := rules.Hash(p)
			// Track attention entry time.
			entry, tracked := state.AttentionTimestamps[p.Name]
			if !tracked {
				// First time in attention; record the timestamp.
				state.AttentionTimestamps[p.Name] = AttentionEntry{
					EnteredAt: now,
					Hash:      hash,
				}
				stateChanged = true
			} else if entry.Hash != hash {
				// State changed while in attention; reset the timer.
				state.AttentionTimestamps[p.Name] = AttentionEntry{
					EnteredAt: now,
					Hash:      hash,
				}
				stateChanged = true
			} else if decayHours > 0 && now.Sub(entry.EnteredAt) > time.Duration(decayHours)*time.Hour {
				// Stale attention: auto-snooze for 24h.
				state.Snoozed[p.Name] = SnoozeEntry{
					Until:  now.Add(24 * time.Hour),
					Reason: "stale attention (auto-snoozed)",
				}
				delete(state.AttentionTimestamps, p.Name)
				stateChanged = true
				mutedSnoozed++
				continue
			}
			attention = append(attention, p)
		} else {
			// Project left attention; clear its timestamp.
			if _, tracked := state.AttentionTimestamps[p.Name]; tracked {
				delete(state.AttentionTimestamps, p.Name)
				stateChanged = true
			}
			switch b {
			case "active":
				active = append(active, p)
			default:
				quiet = append(quiet, p)
			}
		}
	}

	// Persist state changes (attention timestamps, auto-snooze) if any.
	if stateChanged {
		_ = saveState(state)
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

// ----- stream -------------------------------------------------------

// cmdStream emits a long-lived NDJSON stream over stdout, suitable for
// always-on consumers (menubar shells, watch loops, jq pipelines).
// The wire format (schema version, envelope, typed events) lives in
// internal/stream so a future per-source `change` delta or any other
// event lands in one place and a SchemaVersion bump is one-line.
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

	// Parent-PID watchdog. The menubar / desktop window spawn this
	// subprocess and expect to terminate it on exit; in practice the
	// GUI gets killed abruptly (crash, kill -9, OS sleep) often
	// enough that orphan `polaris stream` instances accumulate. Poll
	// every 2 s for the original parent's exit (getppid() != ppid0
	// means we were reparented to launchd or init); when that
	// happens, cancel and exit. Cheap: one syscall per tick.
	ppid0 := os.Getppid()
	if ppid0 > 1 {
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if os.Getppid() != ppid0 {
						fmt.Fprintln(os.Stderr,
							"polaris: parent process exited; self-terminating.")
						cancel()
						return
					}
				}
			}
		}()
	}

	if *listen == "" {
		_ = streamConn(ctx, os.Stdout, *interval)
		return 0
	}

	if !stream.IsLoopback(*listen) {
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
// instead of spinning. Shared by the stdout and --listen paths. The
// protocol/encoder lives in internal/stream; this function owns only
// the polaris-internal polling glue (fetchSnapshot, ack/snooze state,
// attention diffing).
//
// Filesystem watching: after the initial snapshot, a watcher monitors
// .git/index mtimes for all project working dirs. When a git change
// is detected, the cache is invalidated and an immediate fetch is
// triggered (bypassing the poll interval). This means git commits,
// checkouts, and index updates surface within ~1s instead of waiting
// for the next poll tick.
func streamConn(ctx context.Context, w io.Writer, interval time.Duration) error {
	enc := stream.NewEncoder(w)
	enc.Hello()

	// Initial snapshot: cache-first is fine here (fast first byte on
	// connect); subsequent ticks fetch fresh via streamTick.
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		enc.Error(err.Error())
		return enc.Err()
	}
	var st streamState
	initBytes := marshalProjectsWithBucket(snap.Projects)
	st.snapSig = snapshotSig(initBytes, snap.Offline)
	enc.SnapshotOffline(json.RawMessage(initBytes), snap.Offline)
	st.snapAt = time.Now()
	if err := enc.Err(); err != nil {
		return err
	}

	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	st.attention = attentionSet(snap.Projects, state, time.Now())
	st.apprSig = emitApprovals(enc, "") // initial inbox snapshot

	// Start filesystem watcher on all project .git/index files. When
	// any mtime changes, invalidate the cache and signal watchCh so
	// the select loop does an immediate fetch instead of waiting for
	// the next ticker.
	workingDirs := make([]string, 0, len(snap.Projects))
	for _, p := range snap.Projects {
		workingDirs = append(workingDirs, p.WorkingDir)
	}
	watchCh := make(chan struct{}, 1) // buffered: at most one pending signal
	watcher := watch.StartWatcher(ctx, workingDirs, time.Second, func() {
		cache.Invalidate()
		log.Debugf("watch: git change detected, cache invalidated")
		// Non-blocking send: if a signal is already pending, skip.
		select {
		case watchCh <- struct{}{}:
		default:
		}
	})
	defer watcher.Close()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-watchCh:
			// Filesystem change detected -- fetch immediately.
			st, err = streamTick(ctx, enc, st)
			if err != nil {
				return err
			}
			// Reset the ticker so the next poll is a full interval from
			// now (avoids a redundant fetch if the ticker fires soon
			// after the watch-triggered one).
			ticker.Reset(interval)
		case <-ticker.C:
			st, err = streamTick(ctx, enc, st)
			if err != nil {
				return err
			}
		}
	}
}

// snapshotKeepalive is the longest the stream goes without emitting a
// `snapshot` across unchanged (idle) ticks. Well under the menubar
// watchdog's 20s silence threshold (PolarisStream.staleThreshold), so
// dedup'd idle ticks never trip a spurious reconnect.
const snapshotKeepalive = 15 * time.Second

// streamState is the per-connection state threaded between ticks: the
// last attention set and the approvals/snapshot dedup signatures plus
// the time of the last snapshot emit (for the keepalive floor).
type streamState struct {
	attention map[string]struct{}
	apprSig   string
	snapSig   string
	snapAt    time.Time
}

// fetchedAtRE matches the per-fetch `fetched_at` timestamp the git/gh
// sources stamp on every fetch. It's fetch metadata, not project state,
// and (since the stream now fetches fresh per tick) it changes every
// tick -- including it in the dedup signature would defeat the dedup.
var fetchedAtRE = regexp.MustCompile(`"fetched_at":"[^"]*"`)

// snapshotSig is the dedup signature for a snapshot: the marshaled
// projects with the volatile fetched_at timestamps normalized out, plus
// the offline flag. The wire still carries the real fetched_at; only the
// signature ignores it so an unchanged project doesn't churn the stream.
// projectWithBucket is the wire shape of a project in the stream
// `snapshot` event: the merged project fields plus the attention
// `bucket` (rules.Bucket) computed Go-side. The menubar renders the
// same attention/active/idle grouping as `polaris status` by reading
// this field instead of re-implementing rules.Bucket in Swift. The
// field is additive -- consumers that ignore unknown keys (the stream
// contract) are unaffected, so no stream SchemaVersion bump is needed.
type projectWithBucket struct {
	project.Project
	Bucket string `json:"bucket"`
}

// marshalProjectsWithBucket marshals the snapshot project list with each
// project's attention bucket attached. Used by both the initial stream
// snapshot and every change tick so the wire bytes (and the dedup
// signature derived from them) carry the bucket consistently.
func marshalProjectsWithBucket(projects []project.Project) []byte {
	wrapped := make([]projectWithBucket, len(projects))
	for i, p := range projects {
		wrapped[i] = projectWithBucket{Project: p, Bucket: rules.Bucket(p)}
	}
	b, _ := json.Marshal(wrapped)
	return b
}

func snapshotSig(projBytes []byte, offline bool) string {
	sig := string(fetchedAtRE.ReplaceAll(projBytes, []byte(`"fetched_at":""`)))
	if offline {
		return sig + "\x00offline"
	}
	return sig
}

// shouldEmitSnapshot is the per-tick dedup decision: emit when the
// snapshot changed, or when the keepalive floor has elapsed since the
// last emit (so an idle stream still sends a line inside the watchdog
// window). Pure for testability.
func shouldEmitSnapshot(sig string, st streamState, now time.Time) bool {
	return sig != st.snapSig || now.Sub(st.snapAt) >= snapshotKeepalive
}

// streamTick does one fetch-snapshot-and-emit cycle for streamConn. It
// fetches FRESH (no cache read) so the stream reflects real source state
// at its --interval, and emits a `snapshot` only when the projects
// changed or the keepalive floor elapsed -- an idle stream stops
// re-sending an identical snapshot the menubar would decode + re-render
// for nothing. Returns the updated state, or a non-nil error if the
// encoder's writer failed (dropped client).
func streamTick(ctx context.Context, enc *stream.Encoder, st streamState) (streamState, error) {
	next, ferr := fetchSnapshotFresh(ctx)
	if ferr != nil {
		if ctx.Err() != nil {
			return st, nil
		}
		enc.Error(ferr.Error())
		if err := enc.Err(); err != nil {
			return st, err
		}
		return st, nil
	}
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	// Marshal projects once; reuse the bytes for the dedup signature AND
	// the wire (RawMessage) so a change tick doesn't double-marshal.
	projBytes := marshalProjectsWithBucket(next.Projects)
	if sig := snapshotSig(projBytes, next.Offline); shouldEmitSnapshot(sig, st, time.Now()) {
		enc.SnapshotOffline(json.RawMessage(projBytes), next.Offline)
		st.snapSig = sig
		st.snapAt = time.Now()
	}
	cur := attentionSet(next.Projects, state, time.Now())
	enters, leaves := stream.Diff(st.attention, cur)
	for _, name := range enters {
		enc.AttentionEnter(name)
	}
	for _, name := range leaves {
		enc.AttentionLeave(name)
	}
	st.attention = cur
	st.apprSig = emitApprovals(enc, st.apprSig)
	if err := enc.Err(); err != nil {
		return st, err
	}
	return st, nil
}

// emitApprovals emits the `approvals` event iff the pending set changed
// since lastSig (the JSON of the prior list), returning the new
// signature. Any add/remove/preview change re-emits; an unchanged set
// stays silent so the wire isn't chatty.
func emitApprovals(enc *stream.Encoder, lastSig string) string {
	items, err := approvals.List()
	if err != nil {
		return lastSig
	}
	b, _ := json.Marshal(items)
	sig := string(b)
	if sig == lastSig {
		return lastSig
	}
	if items == nil {
		items = []approvals.Entry{} // emit [] rather than null
	}
	enc.Approvals(items)
	return sig
}
