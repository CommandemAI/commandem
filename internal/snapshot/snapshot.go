// Package snapshot is the merged cross-source view pipeline: it fans out
// across the registry + augmentation sources (git, gh, claude, vscode),
// merges them onto the project list, applies offline fallback, folds in
// monitor state, and caches the result. It is the shared data layer
// behind every verb that needs "the current state of all projects"
// (status, stream, web, mcp, notify, slack, linear, auto-triage,
// brief-me). The ack/snooze suppression, attention bucketing, and output
// formatting stay in cmd/commandem -- this package owns fetch + merge +
// cache only, not policy or rendering.
package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/codescan"
	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/links"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/smartgroup"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/gh"
	"github.com/CommandemAI/commandem/internal/sources/git"
	registrySrc "github.com/CommandemAI/commandem/internal/sources/registrysrc"
	"github.com/CommandemAI/commandem/internal/sources/vscode"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
	"github.com/CommandemAI/commandem/internal/vulnscan"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// scopeToWorkspace narrows the project list to the ACTIVE workspace's members
// (explicit names + an optional smartgroup expression), or returns it unchanged
// when no workspace is active / the --all-workspaces bypass is set. Applied at
// EVERY Fetch return so the whole view surface (status, sidebar, stream,
// menubar, web) is scoped from one seam and can't leak an out-of-workspace
// project. The cache still stores the FULL set; scoping happens on read, so
// switching workspaces takes effect without a cache bust.
func scopeToWorkspace(projects []project.Project) []project.Project {
	return workspace.FilterProjects(projects, func(expr string, p project.Project) bool {
		f := smartgroup.Facts{Bucket: rules.Bucket(p), Reason: string(rules.AttentionReason(p))}
		ok, _ := smartgroup.Eval(expr, &p, f)
		return ok
	})
}

// Options tunes an individual Fetch/FetchFresh call away from the default
// view every caller gets with the zero value.
type Options struct {
	// IncludeWorkbenches includes agent-workbench lanes (`commandem
	// workbench new`) in both the returned project list AND the main
	// git/gh/claude/vscode source fan-out. Default false: a lane is a
	// throwaway per-task/per-agent worktree that adds no attention value of
	// its own (Mission 800, 2026-10-14 -- 191 of 264 registered projects on
	// the owner's real registry were lanes, swamping every default listing
	// and, worse, every one of them paid a full git+gh+claude+vscode fetch
	// on every status/stream tick). The one signal a lane carries that IS
	// worth the user's attention -- unlanded commits -- is folded onto its
	// BASE project regardless of this flag (mergeWorkbenchState runs on the
	// full registry list unconditionally, before filtering); so does the
	// per-base WorkbenchCount tally, so a UI can still show "N workbenches"
	// with their own rows hidden.
	IncludeWorkbenches bool
}

// filterSnapshotProjects applies the two "narrow what a read returns" seams:
// workspace scoping (always) and workbench-lane exclusion (opt-out via
// opts.IncludeWorkbenches). Applied on READ, after every merge pass has run
// on the full list, so a single cached/persisted full set can serve both a
// filtered default caller and an explicit --include-workbenches caller
// without two cache entries.
func filterSnapshotProjects(projects []project.Project, opts Options) []project.Project {
	projects = scopeToWorkspace(projects)
	if opts.IncludeWorkbenches {
		return projects
	}
	out := make([]project.Project, 0, len(projects))
	for _, p := range projects {
		if workbench.IsLaneProject(p.Tags, p.WorkingDir) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// fanoutWorkingDirs returns the working directories the EXPENSIVE main
// source fan-out (git/claude/vscode/gh, one-plus subprocess per project)
// should run over. Lanes are skipped by default -- this is the actual perf
// win (measured on the owner's registry: ~26s -> see the matching roadmap
// Mission for before/after numbers), not merely a display filter. Still
// returns every working dir when a caller explicitly asked to include
// workbenches, matching what filterSnapshotProjects will later return.
func fanoutWorkingDirs(projects []project.Project, opts Options) []string {
	dirs := make([]string, 0, len(projects))
	for _, p := range projects {
		if !opts.IncludeWorkbenches && workbench.IsLaneProject(p.Tags, p.WorkingDir) {
			continue
		}
		dirs = append(dirs, p.WorkingDir)
	}
	return dirs
}

// ghIsOnPath reports whether `gh` is on PATH (cheap LookPath, no
// network). Used by FetchFresh for offline detection.
func ghIsOnPath() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// Snapshot is the merged cross-source view that drives both status
// rendering and the stream protocol. Populated by Fetch.
type Snapshot struct {
	SourceAvailability *contract.SourceAvailability `json:"source_availability,omitempty"`
	Projects           []project.Project
	GitData            map[string]project.GitStatus
	GHData             map[string]project.GHStatus
	ClaudeData         map[string]project.ClaudeStatus
	VSCodeData         map[string]bool
	// Offline is true when network-dependent sources (gh) returned
	// empty results, suggesting the machine has no connectivity.
	// The cache may still have served stale data for those sources.
	Offline bool
}

// FreshTTL is the cache-first window Fetch/FetchWithOptions reads against.
// Exported so a caller that needs to know up front whether a call would
// block on the full fan-out (the web server's stale-while-revalidate path,
// cmd/commandem/web.go) can probe the same window without duplicating the
// literal.
const FreshTTL = 5 * time.Second

// Fetch is the shared pipeline behind cmdStatus and cmdStream, with the
// default view (workbench lanes excluded; see Options). The commandem
// registry is the sole project source (the beacon source adapter was
// retired 2026-05). Augmentation sources (git, gh) fan out via errgroup
// against the project list. Source-level errors below the primary are
// swallowed inside each source's Fetch - they never abort the snapshot.
func Fetch(ctx context.Context) (*Snapshot, error) {
	return FetchWithOptions(ctx, Options{})
}

// FetchWithOptions is Fetch with an explicit Options override (currently:
// IncludeWorkbenches, for `--include-workbenches` / a workbenches view).
func FetchWithOptions(ctx context.Context, opts Options) (*Snapshot, error) {
	// Cache-first: return a recently-fetched snapshot if available,
	// avoiding the full source fan-out on rapid successive calls (web
	// dashboard refresh, back-to-back CLI commands, MCP). The always-on
	// `commandem stream` path bypasses this via FetchFresh so its
	// --interval cadence isn't silently capped at the cache TTL.
	if cached := cache.Read(FreshTTL); cached != nil {
		// The cache stores only merged Projects; reconstruct the git/gh
		// maps the --json / MCP output need from those merged pointers
		// (claude/vscode maps aren't read off the cache path). Filter on
		// READ (workspace scope + workbench exclusion) so switching
		// workspaces, or passing --include-workbenches, takes effect
		// without busting the (full-set) cache.
		projs := filterSnapshotProjects(cached.Projects, opts)
		gitData, ghData := sourceMapsFromProjects(projs)
		return &Snapshot{
			Projects: projs,
			GitData:  gitData,
			GHData:   ghData,
		}, nil
	}
	return FetchFreshWithOptions(ctx, opts)
}

// LastPersisted returns the most recently PERSISTED snapshot regardless of
// age (cache.ReadLast ignores the normal 5s TTL), for a stale-but-honest
// first paint on a cold `commandem stream` connect -- see
// cache.ReadLast's doc comment for why this exists. ok is false when no
// snapshot has ever been written, or the file was corrupt/oversized (both
// quarantined by cache.ReadLast, never silently discarded). Filtered like
// every other default read path (active workspace + workbench lanes
// excluded), so a stale paint can't leak an out-of-workspace project, or a
// wall of lane rows, either.
func LastPersisted() (projects []project.Project, asOf time.Time, ok bool) {
	return LastPersistedWithOptions(Options{})
}

// LastPersistedWithOptions is LastPersisted with an explicit Options
// override (currently: IncludeWorkbenches), so a caller rendering with
// --include-workbenches gets lanes in its stale-first-paint too.
func LastPersistedWithOptions(opts Options) (projects []project.Project, asOf time.Time, ok bool) {
	e, ok := cache.ReadLast()
	if !ok {
		return nil, time.Time{}, false
	}
	return filterSnapshotProjects(e.Projects, opts), e.Timestamp, true
}

// CachedOnly returns the last persisted snapshot with its git/gh maps and
// capture time, and NEVER runs the source fan-out (no git, gh, claude or
// editor subprocess). ok is false when nothing has ever been persisted. It is
// the read path for callers that must not spend the owner's machine on a
// remote caller's behalf (the remote MCP endpoint).
func CachedOnly() (projects []project.Project, gitData map[string]project.GitStatus, ghData map[string]project.GHStatus, asOf time.Time, ok bool) {
	projects, asOf, ok = LastPersisted()
	if !ok {
		return nil, nil, nil, time.Time{}, false
	}
	gitData, ghData = sourceMapsFromProjects(projects)
	return projects, gitData, ghData, asOf, true
}

// mergeSourceData folds the working_dir-keyed per-source maps onto each
// project (git/gh/claude as pointers, vscode as a bool). A project with
// no data from a source keeps that field nil/false -- degraded, never a
// crash. The merge is keyed strictly by working_dir, so a project never
// picks up another's data. Extracted so the fan-out merge is unit-tested
// without spawning the real sources.
func (s *Snapshot) mergeSourceData() {
	for i := range s.Projects {
		wd := s.Projects[i].WorkingDir
		if gs, ok := s.GitData[wd]; ok {
			gs := gs
			s.Projects[i].Git = &gs
		}
		if hs, ok := s.GHData[wd]; ok {
			hs := hs
			s.Projects[i].GH = &hs
		}
		if cs, ok := s.ClaudeData[wd]; ok {
			cs := cs
			s.Projects[i].Claude = &cs
		}
		if s.VSCodeData[wd] {
			s.Projects[i].VSCodeOpen = true
		}
	}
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

// FetchFresh runs the full source fan-out with NO cache read and warms
// the cache for other consumers. The stream loop uses it so every tick
// reflects fresh source state at the requested interval; the cache-first
// Fetch otherwise capped effective stream freshness at the cache TTL.
// CLI/web/MCP keep cache-first Fetch.
// defaultFanoutTimeout bounds the whole source fan-out. Generous enough for a
// cold gh cache across many repos (~10s/call at concurrency 8, so ~70s for ~50
// repos), but finite so a wedged source can't stall a stream tick forever.
// Override with COMMANDEM_SNAPSHOT_TIMEOUT (a Go duration).
const defaultFanoutTimeout = 90 * time.Second

func fanoutTimeout() time.Duration {
	if v := os.Getenv("COMMANDEM_SNAPSHOT_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultFanoutTimeout
}

// snapshotTimingEnabled gates the FetchFresh per-source/per-merge timing
// diagnostic below, mirroring POLARIS_CHAT_TIMING. Added while diagnosing
// the 2026-10-13 "startup time was hella slow" trigger (CLAUDE.md's "How
// commandem status works"; see the matching roadmap Mission): a cold
// `commandem stream` connect ran the full ~80-project fan-out with no
// per-phase visibility, so "which source dominates" had to be guessed.
// Cheap when off (one env lookup per FetchFresh call).
func snapshotTimingEnabled() bool {
	return os.Getenv("COMMANDEM_SNAPSHOT_TIMING") == "1"
}

// snapshotTiming prints one `commandem-snapshot-timing: <ms> <phase>` line
// to stderr when the diagnostic is armed. Pure side-effecting helper so
// every phase below reads the same one-liner.
func snapshotTiming(phase string, start time.Time) {
	if !snapshotTimingEnabled() {
		return
	}
	fmt.Fprintf(os.Stderr, "commandem-snapshot-timing: %dms %s\n", time.Since(start).Milliseconds(), phase)
}

// FetchFresh runs the full source fan-out with Options{} (workbench lanes
// excluded from both the fan-out and the returned list).
func FetchFresh(ctx context.Context) (*Snapshot, error) {
	return FetchFreshWithOptions(ctx, Options{})
}

func FetchFreshWithOptions(ctx context.Context, opts Options) (*Snapshot, error) {
	log.Debugf("FetchFresh: full source fan-out")
	fetchStart := time.Now()
	defer snapshotTiming("fetchfresh-total", fetchStart)

	// Beacon-source retirement (steps 2-4): the commandem registry is the
	// sole project source. Beacon the app / its history / the `commandem
	// migrate` on-ramp are unaffected - only the `beacon status --json`
	// project adapter is gone.
	var projects []project.Project
	var configs []registry.ProjectConfig
	if registrySrc.Available() {
		t := time.Now()
		ps, cfgs, err := registrySrc.FetchWithConfigs(ctx)
		snapshotTiming("registry-load", t)
		if err != nil {
			return nil, err
		}
		projects = ps
		configs = cfgs // reused for mergeMonitorState below (no second registry parse)
	} else {
		return nil, errors.New(
			"no project source available - run `commandem scan` to register repos in ~/Code " +
				"(or `commandem import` if you've used claude in them)")
	}

	log.Debugf("FetchFresh: %d projects from registry", len(projects))

	snap := &Snapshot{Projects: projects}
	if len(projects) == 0 {
		return snap, nil
	}

	// Lanes are excluded from the EXPENSIVE main fan-out by default (the
	// actual perf win -- see fanoutWorkingDirs); mergeWorkbenchState below
	// still sees every lane via the untouched `projects`/`snap.Projects`
	// list, so the one signal worth keeping (unlanded commits) is unaffected.
	workingDirs := fanoutWorkingDirs(projects, opts)

	// ghOnPath tracks whether gh is on PATH before the fan-out, so we
	// can distinguish "gh not installed" from "gh failed (likely
	// offline)" after the fan-out completes. Uses a cheap LookPath (no
	// network) instead of gh.Available which runs `gh auth status`
	// (network).
	ghOnPath := ghIsOnPath()

	// Bound the whole fan-out so a wedged source (a hung gh/git) degrades to
	// "skipped this tick" rather than stalling status/stream indefinitely. Each
	// source already has its own shorter per-call timeout; this is the aggregate
	// backstop. Interrupted results stay visible with an existing project error
	// and must not replace the last-good cache as a fresh, quiet snapshot.
	fctx, fcancel := context.WithTimeout(ctx, fanoutTimeout())
	defer fcancel()
	fanoutStart := time.Now()
	var ghFailures map[string]string
	g, gctx := errgroup.WithContext(fctx)
	g.Go(func() error {
		t := time.Now()
		snap.GitData = git.Fetch(gctx, workingDirs)
		snapshotTiming("source-git", t)
		return nil
	})
	g.Go(func() error {
		t := time.Now()
		snap.ClaudeData = claude.Fetch(gctx, workingDirs)
		snapshotTiming("source-claude", t)
		return nil
	})
	g.Go(func() error {
		t := time.Now()
		snap.VSCodeData = vscode.Fetch(gctx, workingDirs)
		snapshotTiming("source-vscode", t)
		return nil
	})
	g.Go(func() error {
		// Snapshot is cache-first and cheap when gh is absent (fast
		// LookPath, no network), so it joins the fan-out
		// unconditionally; checked failures retain their cause through cache hits.
		t := time.Now()
		snap.GHData, ghFailures = gh.SnapshotChecked(gctx, workingDirs)
		snapshotTiming("source-gh", t)
		return nil
	})
	_ = g.Wait()
	snapshotTiming("fanout-join", fanoutStart)
	for i := range snap.Projects {
		if cause := ghFailures[snap.Projects[i].WorkingDir]; cause != "" {
			if snap.Projects[i].Error != "" {
				snap.Projects[i].Error += "; "
			}
			snap.Projects[i].Error += cause
		}
	}
	fanoutErr := fctx.Err()
	if fanoutErr != nil {
		reason := contract.SourceAvailabilityFanoutDeadline
		if errors.Is(fanoutErr, context.Canceled) {
			reason = contract.SourceAvailabilityFanoutCancelled
		}
		snap.SourceAvailability = &contract.SourceAvailability{
			Source: contract.SourceAvailabilityPolaris, State: contract.SourceAvailabilityIncomplete, Reason: reason,
		}
		cause := fmt.Sprintf("source snapshot incomplete: fan-out interrupted (%v); incomplete results were not cached", fanoutErr)
		for i := range snap.Projects {
			if snap.Projects[i].Error != "" {
				snap.Projects[i].Error += "; "
			}
			snap.Projects[i].Error += cause
		}
	}

	// Offline detection: if gh is installed but returned zero results
	// for a non-trivial project set, we are likely offline. The gh
	// source already serves cached data when fresh; an empty result
	// means the cache expired AND the network call failed.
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

	t := time.Now()
	snap.mergeSourceData()
	snapshotTiming("merge-source-data", t)

	// Merge monitor state from the persisted monitor.json. The
	// health_url comes from the registry config, the current status from
	// the monitor state file. This is a cheap read (no HTTP); actual
	// checks happen via `commandem monitor`. Reuse the configs
	// FetchWithConfigs already parsed -- no second registry.Load() per
	// snapshot.
	if configs != nil {
		t = time.Now()
		mergeMonitorState(snap.Projects, configs)
		mergeLinksState(snap.Projects, configs)
		mergeInstructionAlerts(snap.Projects)
		snapshotTiming("merge-monitor-links", t)
	}
	// Merge dependency-vulnerability scan state from vulnscan.json. Unlike
	// monitor/links there is no config gate -- any project that has been
	// scanned (`commandem vulns`) has state; one never scanned stays nil (no
	// attention). Cheap read (no scanner spawn); a critical/high finding
	// elevates to attention via rules.vulnCritical.
	t = time.Now()
	mergeVulnState(snap.Projects)
	snapshotTiming("merge-vuln", t)
	// Merge code-content security pattern scan state from codescan.json.
	// Same no-config-gate posture as mergeVulnState: a project never scanned
	// (`commandem codescan`) stays nil (no attention); a critical/high
	// finding elevates via rules.codeScanHighSeverity.
	t = time.Now()
	mergeCodeScanState(snap.Projects)
	snapshotTiming("merge-codescan", t)
	// Merge pending interactive tool-approvals (chat/agent Allow/Deny gates)
	// from the approvals registry. A positive count elevates a project to
	// attention (rules.Bucket): the gate blocks the turn until you answer.
	// Cheap dir scan; approvals.List prunes gates whose owning proxy has died.
	t = time.Now()
	mergeApprovalCounts(snap.Projects)
	snapshotTiming("merge-approvals", t)

	// Stamp each project's unread cross-project board count (sidebar badge).
	// Board awareness is NOT an attention trigger -- a note never blocks work --
	// so unlike approvals this only decorates; a read error stays zero.
	t = time.Now()
	mergeBoardCounts(snap.Projects)
	snapshotTiming("merge-board", t)
	t = time.Now()
	mergeWorkbenchState(snap.Projects)
	snapshotTiming("merge-workbench", t)

	// Stamp stall-detection inputs (owned-wait timing + a recently-quiet
	// session's parsed last turn). POST-merge for the same reason as
	// mergeApprovalCounts: mergeSourceData replaces the Claude pointer
	// wholesale, so an upstream stamp would be clobbered.
	t = time.Now()
	mergeStallInputs(snap.Projects)
	snapshotTiming("merge-stall-inputs", t)

	// Stamp AgentActivity: the freshest codex/Gemini session write matching
	// this project, independent of git/claude -- see project.AgentActivity.
	mergeAgentActivity(snap.Projects)

	// Stamp the "last performed action" (commit / finished agent run) for the
	// sidebar status line + Activity sort. POST-merge (needs the merged Git).
	t = time.Now()
	mergeLastAction(snap.Projects)
	snapshotTiming("merge-last-action", t)

	// Token budgets are opt-in. The expensive transcript fold runs only when a
	// project configured a ceiling, and a durable five-minute cache keeps the
	// stream tick from rescanning archives. The attached scope remains explicit:
	// Claude transcripts plus token-reporting non-Claude run receipts.
	t = time.Now()
	mergeTokenBudgets(snap.Projects, configs, time.Now())
	snapshotTiming("merge-token-budgets", t)

	// Warm the cache so subsequent callers within the TTL skip the full
	// fan-out. Only the merged Projects are stored; the per-source maps
	// are reconstructible from them (sourceMapsFromProjects). Write
	// errors are non-fatal.
	t = time.Now()
	if fanoutErr == nil {
		_ = cache.Write(&cache.Entry{Projects: snap.Projects})
	}
	snapshotTiming("cache-write", t)

	// Cache holds the FULL set (above, every lane included); filter the
	// returned view (workspace scope + workbench exclusion) so every Fetch
	// consumer inherits both from this one seam.
	snap.Projects = filterSnapshotProjects(snap.Projects, opts)
	return snap, nil
}

const tokenBudgetCacheTTL = 5 * time.Minute

type tokenBudgetObservation struct {
	Used           int64 `json:"used"`
	UnreportedRuns int   `json:"unreported_runs,omitempty"`
}

type tokenBudgetCache struct {
	Fingerprint string                            `json:"fingerprint"`
	MeasuredAt  time.Time                         `json:"measured_at"`
	Projects    map[string]tokenBudgetObservation `json:"projects"`
}

func tokenBudgetFingerprint(configs []registry.ProjectConfig) string {
	rows := make([]string, 0, len(configs))
	for _, cfg := range configs {
		if cfg.BudgetTokensWeek > 0 {
			rows = append(rows, cfg.Name+"\x00"+cfg.WorkingDir+"\x00"+
				fmt.Sprint(cfg.BudgetTokensWeek))
		}
	}
	sort.Strings(rows)
	sum := sha256.Sum256([]byte(strings.Join(rows, "\n")))
	return hex.EncodeToString(sum[:])
}

// tokenBudgetObservations joins two non-overlapping sources. Claude receipts
// are skipped because their session transcripts are already in tokens.Report;
// counting both would double every unattended Claude run. Other providers
// contribute only when their receipt reported token counts. Missing reports
// stay visible instead of being guessed as zero.
func tokenBudgetObservations(report tokens.Report, receipts []agents.Receipt,
	since time.Time,
) map[string]tokenBudgetObservation {
	out := make(map[string]tokenBudgetObservation, len(report.ByProject))
	for _, row := range report.ByProject {
		out[row.Project] = tokenBudgetObservation{Used: row.Usage.Total()}
	}
	for _, receipt := range receipts {
		if receipt.FinishedAt.Before(since) || strings.EqualFold(receipt.Agent, "claude") || receipt.Agent == "" {
			continue
		}
		obs := out[receipt.Project]
		if reported := receipt.InTokens + receipt.OutTokens; reported > 0 {
			obs.Used += reported
		} else {
			obs.UnreportedRuns++
		}
		out[receipt.Project] = obs
	}
	return out
}

func readTokenBudgetCache(fingerprint string, now time.Time) (tokenBudgetCache, bool) {
	var cached tokenBudgetCache
	raw, err := os.ReadFile(support.Path("token_budget_week.json"))
	if err != nil || json.Unmarshal(raw, &cached) != nil || cached.Fingerprint != fingerprint ||
		cached.MeasuredAt.IsZero() || now.Sub(cached.MeasuredAt) < 0 || now.Sub(cached.MeasuredAt) > tokenBudgetCacheTTL {
		return tokenBudgetCache{}, false
	}
	return cached, true
}

func measureTokenBudgets(configs []registry.ProjectConfig, fingerprint string,
	now time.Time,
) tokenBudgetCache {
	projects := make([]tokens.Project, 0, len(configs))
	for _, cfg := range configs {
		if cfg.BudgetTokensWeek > 0 {
			projects = append(projects, tokens.Project{Name: cfg.Name, WorkingDir: cfg.WorkingDir})
		}
	}
	since := now.Add(-7 * 24 * time.Hour)
	report := tokens.Build(projects, since)
	receipts, _ := agents.RecentReceipts(500)
	cached := tokenBudgetCache{
		Fingerprint: fingerprint, MeasuredAt: now.UTC(),
		Projects: tokenBudgetObservations(report, receipts, since),
	}
	if raw, err := json.Marshal(cached); err == nil {
		_ = store.WriteAtomic(support.Path("token_budget_week.json"), raw, 0o600)
	}
	return cached
}

func mergeTokenBudgets(projects []project.Project, configs []registry.ProjectConfig, now time.Time) {
	fingerprint := tokenBudgetFingerprint(configs)
	configured := false
	limits := make(map[string]int64)
	for _, cfg := range configs {
		if cfg.BudgetTokensWeek > 0 {
			configured = true
			limits[cfg.Name] = cfg.BudgetTokensWeek
		}
	}
	if !configured {
		return
	}
	cached, ok := readTokenBudgetCache(fingerprint, now)
	if !ok {
		cached = measureTokenBudgets(configs, fingerprint, now)
	}
	for i := range projects {
		limit := limits[projects[i].Name]
		if limit <= 0 {
			continue
		}
		obs := cached.Projects[projects[i].Name]
		percent := int(math.Round(float64(obs.Used) * 100 / float64(limit)))
		projects[i].TokenBudget = &project.TokenBudgetStatus{
			Limit: limit, Used: obs.Used, Percent: percent, Window: "7d",
			Scope:   "claude transcripts + token-reporting agent runs",
			Partial: true, UnreportedRuns: obs.UnreportedRuns,
			MeasuredAt: cached.MeasuredAt,
		}
	}
}

// mergeApprovalCounts sets project.PendingApprovals from the approvals
// registry (keyed by project name -- the canonical cfg.Name the chat proxy
// records). A read/parse error is non-fatal: counts stay zero, so a broken
// approvals dir never blanks the whole snapshot.
func mergeApprovalCounts(projects []project.Project) {
	items, err := approvals.List()
	if err != nil || len(items) == 0 {
		return
	}
	counts := make(map[string]int, len(items))
	for _, a := range items {
		counts[a.Project]++
	}
	for i := range projects {
		if n := counts[projects[i].Name]; n > 0 {
			projects[i].PendingApprovals = n
		}
	}
}

// mergeBoardCounts sets project.BoardUnread from the cross-project message
// board in one pass (a broadcast expands across the passed project list). A
// missing/empty/corrupt board is non-fatal: counts stay zero, so the board
// never blanks or blocks the snapshot.
func mergeBoardCounts(projects []project.Project) {
	if len(projects) == 0 {
		return
	}
	s, err := board.Open()
	if err != nil {
		return
	}
	names := make([]string, len(projects))
	for i := range projects {
		names[i] = projects[i].Name
	}
	counts, err := s.UnreadCountsFor(names)
	if err != nil || len(counts) == 0 {
		return
	}
	for i := range projects {
		if n := counts[projects[i].Name]; n > 0 {
			projects[i].BoardUnread = n
		}
	}
}

// Stall-parse gate: mergeStallInputs opens a transcript tail only for a project
// that went quiet in this band -- idle at least the parse floor (skip a session
// being actively written) and at most stallParseMaxAge (a long-abandoned
// session is not "stuck needing a nudge now"). Bounds the parse to today's
// recently-quiet projects; the precise, model-aware actionable threshold is
// applied later by rules.stalledSession. The band MUST be a SUPERSET of the
// flagged band -- see stallParseFloorDur.
const (
	stallParseFloorCap = 2 * time.Minute // default floor (cost control at default windows)
	stallParseMaxAge   = 12 * time.Hour  // matches rules.stallMaxAge (superset of the flagged band)
)

// stallParseFloorDur is the idle floor below which a project's transcript is not
// parsed. It is min(stallParseFloorCap, rules.MinStallWindow) so a small
// COMMANDEM_STALL_WINDOW override (which lowers the effective flag window) still
// gets its candidates parsed -- otherwise the flag band would sit below the
// parse floor and stalls would silently under-report until 2m. At the default
// window this is the full 2m (cost control preserved).
func stallParseFloorDur() time.Duration {
	if m := rules.MinStallWindow(); m < stallParseFloorCap {
		return m
	}
	return stallParseFloorCap
}

// mergeStallInputs stamps stall-detection fields onto each project's Claude
// status POST-merge (mergeSourceData replaces the Claude pointer wholesale, so
// an upstream stamp would be clobbered). Two cases: an owned chat proxy waiting
// on you (WaitingInput re-affirmed + WaitingSince, from the agent store) and a
// recently-quiet session possibly abandoned mid-turn (the parsed last-turn role
// + model, the inputs to the model-aware stall window in internal/rules). Keeps
// the transcript parse off the stat-only claude.Fetch and bounded to the stall
// band. All reads are non-fatal: a missing store or unreadable transcript just
// leaves the stall fields zero (the project is simply not flagged stalled).
func mergeStallInputs(projects []project.Project) {
	as, _ := agents.LoadStore() // nil store just skips ownership + owned-wait
	now := time.Now()
	for i := range projects {
		p := &projects[i]
		if p.Claude == nil || p.Claude.LastActivity.IsZero() {
			continue
		}
		// Owned wait: a commandem chat finished Claude's turn and is waiting for
		// you. Re-affirm WaitingInput on the final (post-merge) pointer and
		// record the exact wait-start instant -- agent-store UpdatedAt, not file
		// mtime, so an unrelated transcript write can't reset the wait clock.
		var lastChat string
		if as != nil {
			if st := as.Get(p.Name); st != nil {
				lastChat = st.LastChatSession
				if st.WaitingInput {
					p.Claude.WaitingInput = true
					p.Claude.WaitingSince = st.UpdatedAt
				}
			}
		}
		// Newest transcript (one stat-only readdir), used for both the ownership
		// check and the last-turn parse.
		path, _, ok := claude.NewestSessionFile(p.WorkingDir)
		if !ok {
			continue
		}
		// Ownership of the CURRENT (newest) session: commandem can nudge it only if
		// the last chat it ran IS this session (the shared ownership rule the
		// `nudge` verb also uses). Reuse the path just scanned -- no second scan.
		p.Claude.OwnedSession = claude.OwnedSessionIDForPath(path, lastChat)
		// Owned-wait already has its timing; the last-turn parse is only for the
		// abandoned mid-turn case.
		if p.Claude.WaitingInput {
			continue
		}
		// Abandoned mid-turn candidate: quiet within the stall band. Parse the
		// last turn to learn who spoke last + which model was responding.
		idle := now.Sub(p.Claude.LastActivity)
		if idle < stallParseFloorDur() || idle > stallParseMaxAge {
			continue
		}
		if role, ts, model, ok := claude.LastTurnFrom(path); ok {
			p.Claude.LastRole = role
			p.Claude.LastTurnAt = ts
			p.Claude.LastModel = model
			// idle_after_reply (rules.SessionState) needs the agent's parting
			// WORDS, which no stat-only source carries. Stamp them only when
			// the agent spoke last AND the session is idle past the smallest
			// window anything can be flagged at -- so the extra bounded
			// seek-read is paid for the handful of candidates that could
			// actually change state, never on the hot path.
			if role == "assistant" && idle >= rules.MinStallWindow() {
				p.Claude.StandingGoal, p.Claude.LastAssistantTail = tailInputs(path)
				p.Claude.EndedEarly = claude.LastTurnEndedEarly(path)
			}
		}
	}
}

// tailInputs reads the standing goal (the last REAL human message) and the
// clipped tail of the agent's newest reply from a transcript. Bounded by
// claude.TailTurns' seek-read (sessions run 100MB+) and by continuation.Tail's
// classifier window, so nothing here scales with session size.
//
// "Real human message" excludes two impostors the live preview once surfaced
// as the standing request: tool results, which transcripts carry as user-role
// turns rendered "[tool_result]", and auto-continue markers, which start "⟳".
// Same rule as `commandem nudge`'s composer.
func tailInputs(path string) (goal, tail string) {
	turns := claude.TailTurns(path, 40)
	for i := len(turns) - 1; i >= 0; i-- {
		tn := turns[i]
		if goal == "" && tn.Role == "user" && !strings.HasPrefix(tn.Text, "⟳") &&
			!(strings.HasPrefix(tn.Text, "[") && strings.HasSuffix(strings.TrimSpace(tn.Text), "]")) {
			goal = tn.Text
		}
		if tail == "" && tn.Role == "assistant" {
			tail = continuation.Tail(tn.Text)
		}
		if goal != "" && tail != "" {
			break
		}
	}
	return goal, tail
}

// mergeMonitorState populates project.MonitorInfo on each project that has
// EITHER a legacy top-level health_url/[[check]] OR at least one declared
// [[environment]] with its own checks, from the persisted monitor.json
// state. Configs are passed in by the caller to avoid a redundant
// registry.Load().
func mergeMonitorState(projects []project.Project, configs []registry.ProjectConfig) {
	// Build a name -> config map, scoped to projects with SOME monitoring
	// configured (legacy health_url, or a declared environment with checks).
	byName := make(map[string]registry.ProjectConfig, len(configs))
	for _, c := range configs {
		if c.HealthURL != "" || len(c.Checks) > 0 || environmentsHaveChecks(c.Environments) {
			byName[c.Name] = c
		}
	}
	if len(byName) == 0 {
		return
	}

	ms := monitor.LoadState()
	for i := range projects {
		cfg, ok := byName[projects[i].Name]
		if !ok {
			continue
		}
		if len(cfg.Environments) > 0 {
			// A project that declared [[environment]] blocks is checked
			// PER ENVIRONMENT (monitor.StateKey-namespaced state); surface
			// the worst across them -- see environmentMonitorInfo.
			projects[i].Monitor = environmentMonitorInfo(cfg, ms)
			continue
		}
		ps, has := ms.Projects[projects[i].Name]
		if !has {
			// health_url configured but no check run yet.
			projects[i].Monitor = &project.MonitorInfo{
				URL:    cfg.HealthURL,
				Status: "unknown",
			}
			continue
		}
		mi := &project.MonitorInfo{
			URL:             cfg.HealthURL,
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

// environmentsHaveChecks reports whether ANY of envs declares a check
// (health_url or [[environment.check]]) -- the per-environment analog of
// the legacy "c.HealthURL != \"\" || len(c.Checks) > 0" gate.
func environmentsHaveChecks(envs []registry.Environment) bool {
	for _, e := range envs {
		if e.HealthURL != "" || len(e.Checks) > 0 {
			return true
		}
	}
	return false
}

// environmentMonitorInfo computes ONE project.MonitorInfo representing the
// WORST of cfg's declared environments -- "attention names the
// environment" (CLAUDE.md phase 4), the per-environment analog of
// monitor.CheckProject's own "first failing check wins" aggregation one
// level up. The first DOWN environment (in manifest declaration order)
// always wins and names itself via MonitorInfo.Environment; absent any
// down environment, the FIRST environment with checks configured names
// itself (whatever its status -- up or never-yet-checked).
func environmentMonitorInfo(cfg registry.ProjectConfig, ms monitor.MonitorState) *project.MonitorInfo {
	var best *project.MonitorInfo
	for _, e := range cfg.Environments {
		if e.HealthURL == "" && len(e.Checks) == 0 {
			continue
		}
		var mi *project.MonitorInfo
		if ps, has := ms.Projects[monitor.StateKey(cfg.Name, e.Name)]; has {
			mi = &project.MonitorInfo{
				URL: environmentMonitorURL(e), Status: string(ps.CurrentStatus),
				Latency: latencyFromHistory(ps), ConsecutiveDown: ps.ConsecutiveDown,
				Environment: e.Name,
			}
			if !ps.LastChecked.IsZero() {
				mi.LastChecked = ps.LastChecked.Format(time.RFC3339)
			}
		} else {
			mi = &project.MonitorInfo{URL: environmentMonitorURL(e), Status: "unknown", Environment: e.Name}
		}
		switch {
		case best == nil:
			best = mi
		case mi.Status == string(monitor.StatusDown) && best.Status != string(monitor.StatusDown):
			best = mi
		}
	}
	return best
}

// environmentMonitorURL is the display URL for one environment's
// MonitorInfo: its own health_url, else its first [[environment.check]]'s
// URL (mirroring ProjectMonitor.specs()'s own ordering), else "".
func environmentMonitorURL(e registry.Environment) string {
	if e.HealthURL != "" {
		return e.HealthURL
	}
	if len(e.Checks) > 0 {
		return e.Checks[0].URL
	}
	return ""
}

// mergeLinksState populates project.LinksInfo on each project that has a
// links_check_command and a recorded link-check result. A configured but
// never-run project is treated as clean (OK) so it doesn't false-alarm
// before its first run. Mirrors mergeMonitorState; configs are passed in
// to avoid a second registry.Load().
func mergeLinksState(projects []project.Project, configs []registry.ProjectConfig) {
	hasLinks := make(map[string]bool, len(configs))
	for _, c := range configs {
		if c.LinksCheckCommand != "" {
			hasLinks[c.Name] = true
		}
	}
	if len(hasLinks) == 0 {
		return
	}
	ls := links.LoadState()
	for i := range projects {
		if !hasLinks[projects[i].Name] {
			continue
		}
		ps, ok := ls.Projects[projects[i].Name]
		if !ok {
			// Configured, not yet run: clean until proven otherwise.
			projects[i].Links = &project.LinksInfo{OK: true}
			continue
		}
		if ps.Errored && !ps.OK && (ps.HasResult || ps.BrokenCount > 0) {
			cause := "link check unavailable; the last known link check failed"
			if ps.BrokenCount > 0 {
				cause = fmt.Sprintf("link check unavailable; the last known result reports %d broken links", ps.BrokenCount)
			}
			if projects[i].Error != "" {
				projects[i].Error += "; "
			}
			projects[i].Error += cause
		}
		li := &project.LinksInfo{
			OK:          ps.OK,
			BrokenCount: ps.BrokenCount,
			Errored:     ps.Errored,
		}
		if !ps.LastChecked.IsZero() {
			li.LastChecked = ps.LastChecked.Format(time.RFC3339)
		}
		projects[i].Links = li
	}
}

// mergeVulnState populates project.VulnInfo on each project that has a
// recorded scan in vulnscan.json. No config gate (unlike monitor/links): a
// project is scannable if it has lockfiles, and one never scanned simply has
// no state (nil VulnInfo, no attention). Counts reflect ACTIVE findings only.
func mergeVulnState(projects []project.Project) {
	vs := vulnscan.LoadState()
	if len(vs.Projects) == 0 {
		return
	}
	for i := range projects {
		pv, ok := vs.Projects[projects[i].Name]
		if !ok {
			continue
		}
		vi := &project.VulnInfo{
			Critical:   pv.Counts.Critical,
			High:       pv.Counts.High,
			Medium:     pv.Counts.Medium,
			Low:        pv.Counts.Low,
			Unknown:    pv.Counts.Unknown,
			Total:      pv.Counts.Total,
			Skipped:    pv.Skipped,
			SkipReason: pv.SkipReason,
		}
		if !pv.ScannedAt.IsZero() {
			vi.ScannedAt = pv.ScannedAt.Format(time.RFC3339)
		}
		projects[i].Vuln = vi
	}
}

// mergeCodeScanState populates project.CodeScanInfo on each project that has
// a recorded scan in codescan.json. No config gate (same as mergeVulnState):
// a project is scannable if it's a git repo; one never scanned
// (`commandem codescan`) simply has no state (nil CodeScan, no attention).
func mergeCodeScanState(projects []project.Project) {
	cs := codescan.LoadState()
	if len(cs.Projects) == 0 {
		return
	}
	for i := range projects {
		ps, ok := cs.Projects[projects[i].Name]
		if !ok {
			continue
		}
		ci := &project.CodeScanInfo{
			Critical:   ps.Counts.Critical,
			High:       ps.Counts.High,
			Medium:     ps.Counts.Medium,
			Low:        ps.Counts.Low,
			Total:      ps.Counts.Total,
			Skipped:    ps.Skipped,
			SkipReason: ps.SkipReason,
		}
		if !ps.ScannedAt.IsZero() {
			ci.ScannedAt = ps.ScannedAt.Format(time.RFC3339)
		}
		projects[i].CodeScan = ci
	}
}

// MergeMonitorStateForProject populates Monitor on a single project.
// Used by cmdAck to enrich before hashing without loading the full
// project list.
func MergeMonitorStateForProject(p *project.Project) {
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

// mergeWorkbenchState flags a BASE project when an agent workbench for it holds
// commits that are not on trunk -- the one workbench state worth the user's
// attention (rules.workbenchNeedsLand) -- and tallies WorkbenchCount, the
// per-base count a UI shows once lane rows are hidden. A workbench is a
// registered project tagged "agent-worktree" named "<base>-<agent>" (or, by
// workbench.IsLaneProject's path fallback, one whose working_dir sits under a
// `worktrees/` sibling dir); its own row is excluded from default listings
// (filterSnapshotProjects), so both signals are attributed to the base
// project instead. This pass itself runs UNCONDITIONALLY on the full project
// list, before that exclusion -- so it sees every lane even when the caller
// asked to exclude them from the returned view. Best-effort and
// offline-tolerant: any git error skips that workbench silently, and the
// whole pass is a cheap no-op when no workbenches are registered (the common
// case) because it only spawns git for tagged worktree projects.
//
// Bounded fan-out (phase: 2026-10-13 cold-start timing investigation,
// CLAUDE.md "How commandem status works"): this pass spawns two `git`
// subprocesses per workbench (now Ahead: rev-list only; was Observe: status + rev-list) plus two more per
// DISTINCT base repo (PrimaryDir + TrunkBranch, cached once per base). Every
// other source in the fan-out above (git/gh/vscode) already bounds its
// per-project subprocess spawning at sources.FanoutLimit; this one ran fully
// SERIAL -- measured dominating FetchFresh on a machine with 281
// workbench-tagged projects (12.6-17.7s of a ~26-31s total, matching or
// exceeding the parallel git+gh fan-out itself; see the matching roadmap
// Mission). Parallelized to the SAME bound so it can never spike past the
// other sources' cost; a run with the common case (zero or few workbenches)
// is unaffected (still a near-instant no-op). No context.Context is
// threaded through: internal/workbench's git helpers predate any ctx-aware
// exec.CommandContext plumbing, so there is nothing for a context to
// cancel yet; errgroup.Group is used purely for the bounded concurrency.
func mergeWorkbenchState(projects []project.Project) {
	isWB := func(p project.Project) bool {
		return workbench.IsLaneProject(p.Tags, p.WorkingDir)
	}
	// Base projects (non-workbench) by name, for longest-prefix parent lookup.
	bases := make(map[string]int)
	haveWB := false
	for i := range projects {
		if isWB(projects[i]) {
			haveWB = true
		} else {
			bases[projects[i].Name] = i
		}
	}
	if !haveWB || len(bases) == 0 {
		return
	}
	baseNames := make([]string, 0, len(bases))
	for name := range bases {
		baseNames = append(baseNames, name)
	}

	// Pass 1 (pure, no I/O): resolve each workbench's parent + agent by the
	// longest dash-prefix match -- workbench.BaseOf, the one Go-side source
	// of that rule (also used by `commandem workbench` itself), rather than
	// a third hand-rolled copy of it. Kept serial -- it's string comparison
	// only, cheap even at hundreds of projects.
	//
	// WorkbenchOf is stamped here for EVERY tagged lane with a resolvable
	// base, independent of WorkingDir/git observability below: it is a pure
	// naming relationship (phase: mobile workbench-clutter report, 2026-10-13
	// -- "why are workspaces included with chats on the mobile app"). The Mac
	// sidebar already folds a lane under its base by hand-applying this same
	// rule in SidebarTree.swift; this additive field lets the iOS app (and
	// any other JSON consumer) do the same WITHOUT re-implementing the
	// matching rule client-side -- the shell renders, Go decides.
	type candidate struct {
		parentIdx int
		baseDir   string
		agent     string
		workDir   string
	}
	var candidates []candidate
	baseDirIndex := make(map[string]int) // baseDir -> index into distinct-base slices below
	var baseDirs []string
	for i := range projects {
		w := projects[i]
		if !isWB(w) {
			continue
		}
		parent := workbench.BaseOf(w.Name, w.Tags, baseNames)
		if parent == "" {
			continue
		}
		projects[i].WorkbenchOf = parent
		if w.WorkingDir == "" {
			continue
		}
		parentIdx := bases[parent]
		agent := w.Name[len(parent)+1:]
		if agent == "" {
			continue
		}
		// Tally regardless of ahead/behind -- WorkbenchCount is "how many
		// lanes does this base have", a cheap string-match fact, not the
		// git-derived unlanded-commit signal below. Lets a UI show "N
		// workbenches" for the base even though their own rows are hidden.
		projects[parentIdx].WorkbenchCount++
		baseDir := projects[parentIdx].WorkingDir
		if _, ok := baseDirIndex[baseDir]; !ok {
			baseDirIndex[baseDir] = len(baseDirs)
			baseDirs = append(baseDirs, baseDir)
		}
		candidates = append(candidates, candidate{parentIdx: parentIdx, baseDir: baseDir, agent: agent, workDir: w.WorkingDir})
	}
	if len(candidates) == 0 {
		return
	}

	// Pass 2: resolve trunk branch per DISTINCT base repo, bounded and
	// concurrent (each goroutine owns its own slice slot, so no lock is
	// needed). A resolution error negative-caches "" for that base, matching
	// the prior cache's behavior of never retrying it within this pass.
	trunks := make([]string, len(baseDirs))
	{
		var g errgroup.Group
		g.SetLimit(sources.FanoutLimit)
		for i, dir := range baseDirs {
			i, dir := i, dir
			g.Go(func() error {
				primary, err := workbench.PrimaryDir(dir)
				if err != nil {
					return nil // trunks[i] stays "" (negative cache)
				}
				t, err := workbench.TrunkBranch(primary)
				if err != nil {
					return nil
				}
				trunks[i] = t
				return nil
			})
		}
		_ = g.Wait()
	}

	// Pass 3: Observe each candidate workbench, bounded and concurrent. Each
	// goroutine writes its own result slot (index-aligned with candidates),
	// so applying UnlandedWorkbenches afterward stays single-threaded and
	// preserves the original projects-order iteration.
	unlanded := make([]bool, len(candidates))
	{
		var g errgroup.Group
		g.SetLimit(sources.FanoutLimit)
		for i, c := range candidates {
			i, c := i, c
			trunk := trunks[baseDirIndex[c.baseDir]]
			if trunk == "" {
				continue
			}
			g.Go(func() error {
				// Ahead only: this sweep runs every stream tick across every
				// lane and never reads Dirty, so skip the per-lane
				// `git status` (load, and an index refresh against the
				// agent's own commits).
				ahead, err := workbench.Ahead(c.workDir, workbench.BranchFor(c.agent), trunk)
				if err == nil && ahead > 0 {
					unlanded[i] = true
				}
				return nil
			})
		}
		_ = g.Wait()
	}

	for i, c := range candidates {
		if unlanded[i] {
			projects[c.parentIdx].UnlandedWorkbenches = append(projects[c.parentIdx].UnlandedWorkbenches, c.agent)
		}
	}
}

// mergeInstructionAlerts sets InstructionAlerts from the unaccepted alert
// events recorded in instruction_changes.jsonl (agent run, dependency install
// or third-party clone writers only). One file read for all projects.
func mergeInstructionAlerts(projects []project.Project) {
	counts := map[string]int{}
	for _, e := range instructions.Pending(instructions.DefaultPaths()) {
		counts[e.Project]++
	}
	if len(counts) == 0 {
		return
	}
	for i := range projects {
		projects[i].InstructionAlerts = counts[projects[i].Name]
	}
}
