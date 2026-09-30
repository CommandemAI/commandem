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
	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/links"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/smartgroup"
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

// ghIsOnPath reports whether `gh` is on PATH (cheap LookPath, no
// network). Used by FetchFresh for offline detection.
func ghIsOnPath() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// Snapshot is the merged cross-source view that drives both status
// rendering and the stream protocol. Populated by Fetch.
type Snapshot struct {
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

// Fetch is the shared pipeline behind cmdStatus and cmdStream. The
// commandem registry is the sole project source (the beacon source
// adapter was retired 2026-05). Augmentation sources (git, gh) fan out
// via errgroup against the project list. Source-level errors below the
// primary are swallowed inside each source's Fetch - they never abort
// the snapshot.
func Fetch(ctx context.Context) (*Snapshot, error) {
	// Cache-first: return a recently-fetched snapshot if available,
	// avoiding the full source fan-out on rapid successive calls (web
	// dashboard refresh, back-to-back CLI commands, MCP). The always-on
	// `commandem stream` path bypasses this via FetchFresh so its
	// --interval cadence isn't silently capped at the 5s cache TTL.
	if cached := cache.Read(5 * time.Second); cached != nil {
		// The cache stores only merged Projects; reconstruct the git/gh
		// maps the --json / MCP output need from those merged pointers
		// (claude/vscode maps aren't read off the cache path). Scope to the
		// active workspace on READ so switching workspaces takes effect
		// without busting the (full-set) cache.
		projs := scopeToWorkspace(cached.Projects)
		gitData, ghData := sourceMapsFromProjects(projs)
		return &Snapshot{
			Projects: projs,
			GitData:  gitData,
			GHData:   ghData,
		}, nil
	}
	return FetchFresh(ctx)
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

func FetchFresh(ctx context.Context) (*Snapshot, error) {
	log.Debugf("FetchFresh: full source fan-out")

	// Beacon-source retirement (steps 2-4): the commandem registry is the
	// sole project source. Beacon the app / its history / the `commandem
	// migrate` on-ramp are unaffected - only the `beacon status --json`
	// project adapter is gone.
	var projects []project.Project
	var configs []registry.ProjectConfig
	if registrySrc.Available() {
		ps, cfgs, err := registrySrc.FetchWithConfigs(ctx)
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

	workingDirs := make([]string, 0, len(projects))
	for _, p := range projects {
		workingDirs = append(workingDirs, p.WorkingDir)
	}

	// ghOnPath tracks whether gh is on PATH before the fan-out, so we
	// can distinguish "gh not installed" from "gh failed (likely
	// offline)" after the fan-out completes. Uses a cheap LookPath (no
	// network) instead of gh.Available which runs `gh auth status`
	// (network).
	ghOnPath := ghIsOnPath()

	// Bound the whole fan-out so a wedged source (a hung gh/git) degrades to
	// "skipped this tick" rather than stalling status/stream indefinitely. Each
	// source already has its own shorter per-call timeout; this is the aggregate
	// backstop. g.Wait's error is ignored below, so a source cancelled by this
	// deadline simply merges as empty data.
	fctx, fcancel := context.WithTimeout(ctx, fanoutTimeout())
	defer fcancel()
	g, gctx := errgroup.WithContext(fctx)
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
		// Snapshot is cache-first and cheap when gh is absent (fast
		// LookPath, no network), so it joins the fan-out
		// unconditionally; an empty map merges as "no gh data".
		snap.GHData = gh.Snapshot(gctx, workingDirs)
		return nil
	})
	_ = g.Wait()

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

	snap.mergeSourceData()

	// Merge monitor state from the persisted monitor.json. The
	// health_url comes from the registry config, the current status from
	// the monitor state file. This is a cheap read (no HTTP); actual
	// checks happen via `commandem monitor`. Reuse the configs
	// FetchWithConfigs already parsed -- no second registry.Load() per
	// snapshot.
	if configs != nil {
		mergeMonitorState(snap.Projects, configs)
		mergeLinksState(snap.Projects, configs)
	}
	// Merge dependency-vulnerability scan state from vulnscan.json. Unlike
	// monitor/links there is no config gate -- any project that has been
	// scanned (`commandem vulns`) has state; one never scanned stays nil (no
	// attention). Cheap read (no scanner spawn); a critical/high finding
	// elevates to attention via rules.vulnCritical.
	mergeVulnState(snap.Projects)
	// Merge pending interactive tool-approvals (chat/agent Allow/Deny gates)
	// from the approvals registry. A positive count elevates a project to
	// attention (rules.Bucket): the gate blocks the turn until you answer.
	// Cheap dir scan; approvals.List prunes gates whose owning proxy has died.
	mergeApprovalCounts(snap.Projects)

	// Stamp each project's unread cross-project board count (sidebar badge).
	// Board awareness is NOT an attention trigger -- a note never blocks work --
	// so unlike approvals this only decorates; a read error stays zero.
	mergeBoardCounts(snap.Projects)
	mergeWorkbenchState(snap.Projects)

	// Stamp stall-detection inputs (owned-wait timing + a recently-quiet
	// session's parsed last turn). POST-merge for the same reason as
	// mergeApprovalCounts: mergeSourceData replaces the Claude pointer
	// wholesale, so an upstream stamp would be clobbered.
	mergeStallInputs(snap.Projects)

	// Stamp the "last performed action" (commit / finished agent run) for the
	// sidebar status line + Activity sort. POST-merge (needs the merged Git).
	mergeLastAction(snap.Projects)

	// Token budgets are opt-in. The expensive transcript fold runs only when a
	// project configured a ceiling, and a durable five-minute cache keeps the
	// stream tick from rescanning archives. The attached scope remains explicit:
	// Claude transcripts plus token-reporting non-Claude run receipts.
	mergeTokenBudgets(snap.Projects, configs, time.Now())

	// Warm the cache so subsequent callers within the TTL skip the full
	// fan-out. Only the merged Projects are stored; the per-source maps
	// are reconstructible from them (sourceMapsFromProjects). Write
	// errors are non-fatal.
	_ = cache.Write(&cache.Entry{Projects: snap.Projects})

	// Cache holds the FULL set (above); scope the returned view to the active
	// workspace so every Fetch consumer inherits the filter from this one seam.
	snap.Projects = scopeToWorkspace(snap.Projects)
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
// attention (rules.workbenchNeedsLand). A workbench is a registered project
// tagged "agent-worktree" named "<base>-<agent>"; its own sidebar row is
// hidden, so the signal is attributed to the base project instead. Best-effort
// and offline-tolerant: any git error skips that workbench silently, and the
// whole pass is a cheap no-op when no workbenches are registered (the common
// case) because it only spawns git for tagged worktree projects.
func mergeWorkbenchState(projects []project.Project) {
	isWB := func(p project.Project) bool {
		for _, t := range p.Tags {
			if t == workbench.Tag {
				return true
			}
		}
		return false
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
	trunkCache := make(map[string]string) // base working dir -> trunk branch
	for i := range projects {
		w := projects[i]
		if !isWB(w) || w.WorkingDir == "" {
			continue
		}
		// Longest registered base name that is a strict dash-prefix of the
		// workbench name; the remainder is the agent (the SidebarTree rule,
		// Go-side).
		parent, parentIdx, agent := "", -1, ""
		for name, bi := range bases {
			if strings.HasPrefix(w.Name, name+"-") && len(name) > len(parent) {
				parent, parentIdx, agent = name, bi, w.Name[len(name)+1:]
			}
		}
		if parent == "" || agent == "" {
			continue
		}
		baseDir := projects[parentIdx].WorkingDir
		trunk, ok := trunkCache[baseDir]
		if !ok {
			primary, err := workbench.PrimaryDir(baseDir)
			if err != nil {
				trunkCache[baseDir] = "" // negative-cache so we don't retry every workbench
				continue
			}
			t, err := workbench.TrunkBranch(primary)
			if err != nil {
				trunkCache[baseDir] = ""
				continue
			}
			trunk = t
			trunkCache[baseDir] = t
		}
		if trunk == "" {
			continue
		}
		st, err := workbench.Observe(w.WorkingDir, workbench.BranchFor(agent), trunk)
		if err != nil || st.Ahead == 0 {
			continue
		}
		projects[parentIdx].UnlandedWorkbenches = append(projects[parentIdx].UnlandedWorkbenches, agent)
	}
}
