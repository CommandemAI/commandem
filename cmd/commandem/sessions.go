package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const maxGraphNodes = 500

func buildSessionGraph(project string, data []sessiongraph.SessionData, branches []sessiongraph.Branch, stats *sessiongraph.BuildStats, featureHits, featureMisses int) sessiongraph.Graph {
	started := time.Now()
	if stats == nil {
		stats = &sessiongraph.BuildStats{}
	}
	var embedFn func(string) ([]float32, error)
	var cache *sessiongraph.EmbeddingCache
	stats.EmbeddingCache = nil
	if memory.EmbedAvailable() {
		// Resolve configured identity once per graph build. Hits are
		// bound to that snapshot and never hash the helper or probe a backend.
		space, spaceErr := memory.CurrentEmbeddingSpace()
		if spaceErr != nil {
			stats.EmbeddingCache = &sessiongraph.EmbeddingCacheObservation{
				SchemaVersion: 1, NamespaceState: "configured_space_unavailable",
			}
		} else {
			cache = sessiongraph.LoadEmbeddingCacheForSpace(support.Path("session_graph_embeddings.json"), space)
			embedFn = func(text string) ([]float32, error) {
				return cache.EmbedWithSpace(text, func(value string) ([]float32, memory.EmbeddingSpace, error) {
					return memory.EmbedWithSpace(context.Background(), value)
				})
			}
		}
	}
	graphStarted := time.Now()
	// Configured space admits cached vectors; it does not attest the actual
	// runtime/provider weights. Keep scorer identity unknown rather than
	// infer it from configured model aliases, helper paths or endpoints.
	g := sessiongraph.GenerateWithOptions(project, data, branches, embedFn, sessiongraph.GenerateOptions{})
	stats.GraphUS = time.Since(graphStarted).Microseconds()
	if cache != nil {
		_ = cache.Save()
	}
	g.Stats = stats
	stats.GenerationMS = time.Since(started).Milliseconds()
	stats.FeatureHits = featureHits
	stats.FeatureMisses = featureMisses
	if cache != nil {
		g.Stats.EmbeddingHits = cache.Hits
		g.Stats.EmbeddingMisses = cache.Misses
		observation := cache.Observation()
		g.Stats.EmbeddingCache = &observation
	}
	return g
}

// Session identity is provider/account/id. This census intentionally does not
// remove duplicates: the instrumentation must leave current graph contents
// unchanged while exposing repeated discovery through workbench aliases.
func recordSessionIdentity(stats *sessiongraph.BuildStats, data []sessiongraph.SessionData) {
	started := time.Now()
	seen := make(map[string]struct{}, len(data))
	for _, sd := range data {
		seen[sd.Source+"\x00"+sd.Account+"\x00"+sd.ID] = struct{}{}
	}
	stats.SessionsFound = len(data)
	stats.UniqueSessions = len(seen)
	stats.DuplicateDiscoveries += len(data) - len(seen)
	stats.DedupUS += time.Since(started).Microseconds()
}

// JSON cannot contain the elapsed time of its own encoding in one pass. Time
// an identically shaped encoding, then write the final encoding with that
// measured probe. The field is intentionally a probe, not stdout write time.
func emitMatrixJSON(payload map[string]any, stats *sessiongraph.BuildStats) int {
	started := time.Now()
	if _, err := json.MarshalIndent(payload, "", "  "); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	stats.SerializationUS = time.Since(started).Microseconds()
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if _, err := os.Stdout.Write(append(b, '\n')); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	return 0
}

// sessionProfiles returns every distinct configured state root for a provider.
// A managed profile wins if a registry entry happens to point at the physical
// default directory, so the account label still identifies the explicit owner.
func sessionProfiles(agent string) []agentaccount.Profile {
	profiles, err := agentaccount.StorageProfiles(agent)
	if err != nil {
		return nil
	}
	var out []agentaccount.Profile
	byHome := map[string]int{}
	for _, p := range profiles {
		home := filepath.Clean(p.Home)
		if i, ok := byHome[home]; ok {
			if p.Managed && !out[i].Managed {
				out[i] = p
			}
			continue
		}
		byHome[home] = len(out)
		out = append(out, p)
	}
	return out
}

// gatherSessionData reads one project's graph-ready sessions across ALL agents
// (claude + codex + gemini), tagged with Source and Project, with probe/canary
// and one-shot fragments filtered. Returns the data and the skipped count.
func gatherSessionData(cfg registry.ProjectConfig) ([]sessiongraph.SessionData, int, int, int) {
	return gatherSessionDataMeasured(cfg, nil)
}

func gatherSessionDataMeasured(cfg registry.ProjectConfig, stats *sessiongraph.BuildStats) ([]sessiongraph.SessionData, int, int, int) {
	var data []sessiongraph.SessionData
	skipped := 0
	featureHits, featureMisses := 0, 0
	cacheStarted := time.Now()
	claudeCache := sessiongraph.LoadFeatureCache(support.Path("session_graph_claude_features.json"))
	if stats != nil {
		stats.FeaturesUS += time.Since(cacheStarted).Microseconds()
	}
	for _, profile := range sessionProfiles("claude") {
		metrics := &sessiongraph.InventoryMetrics{}
		started := time.Now()
		cs, _ := claude.SessionsAtWithMetrics(profile.Home, cfg.WorkingDir, metrics)
		found := 0
		for _, s := range cs {
			featureStarted := time.Now()
			sd, _, cached := claudeCache.Get(s.Path, sessiongraph.ClaudeFeatureParserRevision)
			if !cached {
				var perr error
				sd, perr = sessiongraph.ParseSession(s.Path, s.ID)
				if perr != nil {
					metrics.FeatureUS += time.Since(featureStarted).Microseconds()
					continue
				}
				claudeCache.Put(s.Path, sessiongraph.ClaudeFeatureParserRevision, "", sd)
			}
			metrics.FeatureUS += time.Since(featureStarted).Microseconds()
			if cached {
				featureHits++
			} else {
				featureMisses++
			}
			if s.Messages < sessiongraph.MinGraphMessages || sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Source = "claude"
			sd.Account = profile.Name
			sd.Project = cfg.Name
			data = append(data, sd)
			found++
		}
		recordProfileStats(stats, "claude", profile.Name, time.Since(started), *metrics, found)
	}
	for _, profile := range sessionProfiles("codex") {
		metrics := &sessiongraph.InventoryMetrics{}
		started := time.Now()
		more, _ := codex.SessionsAtWithMetrics(profile.Home, cfg.WorkingDir, metrics)
		found := 0
		for _, sd := range more {
			if sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Account = profile.Name
			sd.Project = cfg.Name
			if sd.CacheHit {
				featureHits++
			} else {
				featureMisses++
			}
			data = append(data, sd)
			found++
		}
		recordProfileStats(stats, "codex", profile.Name, time.Since(started), *metrics, found)
	}
	for _, profile := range sessionProfiles("gemini") {
		metrics := &sessiongraph.InventoryMetrics{}
		started := time.Now()
		more, _ := gemini.SessionsAtWithMetrics(profile.Home, cfg.WorkingDir, metrics)
		found := 0
		for _, sd := range more {
			if sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Account = profile.Name
			sd.Project = cfg.Name
			if sd.CacheHit {
				featureHits++
			} else {
				featureMisses++
			}
			data = append(data, sd)
			found++
		}
		recordProfileStats(stats, "gemini", profile.Name, time.Since(started), *metrics, found)
	}
	cacheStarted = time.Now()
	_ = claudeCache.Save()
	if stats != nil {
		stats.FeaturesUS += time.Since(cacheStarted).Microseconds()
	}
	return data, skipped, featureHits, featureMisses
}

func recordProfileStats(stats *sessiongraph.BuildStats, provider, account string, elapsed time.Duration, metrics sessiongraph.InventoryMetrics, found int) {
	if stats == nil {
		return
	}
	featureUS := metrics.FeatureUS
	wallUS := elapsed.Microseconds()
	if featureUS > wallUS {
		featureUS = wallUS // independently rounded subspans can exceed a tiny call
	}
	profile := sessiongraph.ProfileBuildStats{Provider: provider, Account: account,
		InventoryUS: wallUS - featureUS, FeaturesUS: featureUS,
		RootsScanned: metrics.RootsScanned, FilesScanned: metrics.FilesScanned, SessionsFound: found}
	merged := false
	for i := range stats.Profiles {
		p := &stats.Profiles[i]
		if p.Provider == provider && p.Account == account {
			p.InventoryUS += profile.InventoryUS
			p.FeaturesUS += profile.FeaturesUS
			p.RootsScanned += profile.RootsScanned
			p.FilesScanned += profile.FilesScanned
			p.SessionsFound += profile.SessionsFound
			merged = true
			break
		}
	}
	if !merged {
		stats.Profiles = append(stats.Profiles, profile)
	}
	stats.InventoryUS += profile.InventoryUS
	stats.FeaturesUS += profile.FeaturesUS
	stats.RootsScanned += profile.RootsScanned
	stats.FilesScanned += profile.FilesScanned
}

// attachSessionEvidence joins the session inventory to Commandem-owned causal
// artifacts. It uses explicit join keys and structured file refs only; it does
// not scrape shell commands or transcript prose for paths.
func attachSessionEvidence(g *sessiongraph.Graph) {
	if g == nil {
		return
	}
	seen := map[string]bool{}
	files := map[string][]string{}
	add := func(e sessiongraph.EvidenceEdge) {
		if e.Session == "" || e.ID == "" {
			return
		}
		key := e.Session + "\x00" + e.Kind + "\x00" + e.ID
		if seen[key] {
			return
		}
		seen[key] = true
		g.Evidence = append(g.Evidence, e)
		if e.Kind == "file" {
			files[e.ID] = append(files[e.ID], e.Session)
		}
	}
	nodesBySession := map[string][]*sessiongraph.Node{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		nodesBySession[n.ProviderSessionID()] = append(nodesBySession[n.ProviderSessionID()], n)
		for _, ref := range n.MissionRefs {
			add(sessiongraph.EvidenceEdge{Session: n.ID, Kind: "mission", ID: ref,
				Label: ref, Confidence: "observed"})
		}
	}
	findNode := func(sessionID, provider, account, project string) *sessiongraph.Node {
		var match *sessiongraph.Node
		for _, node := range nodesBySession[sessionID] {
			if provider != "" && provider != node.Source {
				continue
			}
			if account != "" && account != node.Account {
				continue
			}
			if project != "" && project != node.Project {
				continue
			}
			if match != nil {
				return nil
			}
			match = node
		}
		return match
	}

	runIDs := map[string][]string{}
	if st, err := agents.LoadStore(); err == nil {
		for _, run := range st.ListRuns() {
			if node := findNode(run.SessionID, run.Agent, run.Account, run.Project); node != nil {
				add(sessiongraph.EvidenceEdge{Session: node.ID, Kind: "run", ID: run.RunID,
					Label: string(run.Phase), ObservedAt: run.EndedAt, Confidence: "observed"})
				runIDs[node.ID] = append(runIDs[node.ID], run.RunID)
				if node.Model == "" && run.Model != "" {
					node.Model = run.Model
				}
				if node.Runtime == "" && run.Agent != "" {
					node.Runtime = run.Agent + "-cli"
				}
			}
		}
	}
	if receipts, err := agents.RecentReceipts(500); err == nil {
		for i, receipt := range receipts {
			if node := findNode(receipt.SessionID, receipt.Agent, receipt.Account, receipt.Project); node != nil {
				id := receipt.RunID
				if id == "" {
					id = fmt.Sprintf("receipt-%d-%d", receipt.FinishedAt.Unix(), i)
				}
				add(sessiongraph.EvidenceEdge{Session: node.ID, Kind: "receipt", ID: id,
					Label: shorten(receipt.Reason, 80), ObservedAt: receipt.FinishedAt, Confidence: "observed"})
				if receipt.RunID != "" {
					runIDs[node.ID] = append(runIDs[node.ID], receipt.RunID)
				}
				if node.Model == "" && receipt.Model != "" {
					node.Model = receipt.Model
				}
			}
		}
	}

	for _, node := range g.Nodes {
		owners := append([]string{node.ProviderSessionID()}, runIDs[node.ID]...)
		for _, owner := range owners {
			manifests, err := contextmanifest.List(owner)
			if err != nil {
				continue
			}
			for _, manifest := range manifests {
				if manifest.Project != "" && manifest.Project != node.Project ||
					manifest.Agent != "" && manifest.Agent != node.Source ||
					manifest.Account != "" && manifest.Account != node.Account {
					continue
				}
				// A run owner was already joined to this exact node above. A
				// provider-session owner still needs unique Profile resolution;
				// legacy manifests without account identity attach nowhere when
				// the same native id exists in more than one Profile.
				if owner == node.ProviderSessionID() {
					sessionID := manifest.SessionID
					if sessionID == "" {
						sessionID = node.ProviderSessionID()
					}
					if target := findNode(sessionID, manifest.Agent, manifest.Account, manifest.Project); target == nil || target.ID != node.ID {
						continue
					}
				}
				id := fmt.Sprintf("%s/%d", owner, manifest.TurnSeq)
				add(sessiongraph.EvidenceEdge{Session: node.ID, Kind: "context", ID: id,
					Label:      fmt.Sprintf("turn %d · %d entries", manifest.TurnSeq, len(manifest.Entries)),
					ObservedAt: manifest.CapturedAt, Confidence: "observed"})
				for _, entry := range manifest.Entries {
					// A discoverable/selected reference is not delivered context.
					// Keep that weaker evidence in the manifest, without turning
					// it into shared-file evidence or a SharedFile learning signal.
					// Even delivered context does not prove a provider read/edit.
					if entry.State != "delivered" || entry.Permission != "allowed" || strings.TrimSpace(entry.Exclusion) != "" {
						continue
					}
					if entry.Ref == nil || entry.Ref.Kind != "file" || strings.TrimSpace(entry.Ref.ID) == "" {
						continue
					}
					ref := filepath.Clean(entry.Ref.ID)
					add(sessiongraph.EvidenceEdge{Session: node.ID, Kind: "file", ID: ref,
						Label: filepath.Base(ref), ObservedAt: manifest.CapturedAt, Confidence: "observed"})
				}
			}
		}
	}
	for _, sessions := range files {
		sort.Strings(sessions)
		for i := 0; i < len(sessions); i++ {
			for j := i + 1; j < len(sessions); j++ {
				g.Edges = append(g.Edges, sessiongraph.Edge{Parent: sessions[i], Child: sessions[j], Kind: "shared-file", Weight: 1})
			}
		}
	}
	// Generate annotated the pre-evidence graph. Shared-file relationships are
	// now final; refresh multigraph degree and weak components without changing
	// lineage-only Root flags. Later model application changes weights only.
	sessiongraph.Annotate(g)
}

// cmdSessionsGraphAll builds ONE combined graph across every registered
// project's sessions (all agents). The payoff is the CROSS-project similarity
// edges: conversations about the same thing in different repos / different
// agents, surfaced in one map.
func canonicalMatrixProjects(configs []registry.ProjectConfig) map[string]string {
	bases := make([]string, 0, len(configs))
	isWorkbench := func(config registry.ProjectConfig) bool {
		for _, tag := range config.Tags {
			if tag == workbench.Tag {
				return true
			}
		}
		return false
	}
	for _, config := range configs {
		if !isWorkbench(config) {
			bases = append(bases, config.Name)
		}
	}
	sort.Slice(bases, func(i, j int) bool {
		if len(bases[i]) != len(bases[j]) {
			return len(bases[i]) > len(bases[j])
		}
		return bases[i] < bases[j]
	})
	canonical := make(map[string]string, len(configs))
	for _, config := range configs {
		if !isWorkbench(config) {
			canonical[config.Name] = config.Name
			continue
		}
		// Durable workbenches are registered as <base>-<agent>. Treating each
		// one as an independent project would leak the same repository across
		// grouped evaluation folds and falsely satisfy project coverage.
		for _, base := range bases {
			if strings.HasPrefix(config.Name, base+"-") {
				canonical[config.Name] = base
				break
			}
		}
		// A tagged workbench without a registered base stays absent from the
		// Matrix instead of becoming a fabricated project identity.
	}
	return canonical
}

func loadCombinedSessionGraph(cachedOnly bool) (sessiongraph.Graph, int, bool, error) {
	return loadCombinedSessionGraphFor(cachedOnly, "graph_all")
}

func loadCombinedSessionGraphFor(cachedOnly bool, caller string) (sessiongraph.Graph, int, bool, error) {
	if cachedOnly {
		return loadCombinedSessionGraphObserved(true, nil)
	}
	attempt := beginMatrixRefresh("global", caller)
	g, projects, truncated, err := loadCombinedSessionGraphObserved(false, attempt)
	attempt.finish(g, projects, truncated, err)
	return g, projects, truncated, err
}

func loadCombinedSessionGraphObserved(cachedOnly bool, attempt *matrixRefreshAttempt) (sessiongraph.Graph, int, bool, error) {
	pipelineStarted := time.Now()
	stats := &sessiongraph.BuildStats{}
	if attempt != nil {
		attempt.stats = stats
	}
	registryStarted := time.Now()
	configs, err := registry.Load()
	stats.RegistryUS = time.Since(registryStarted).Microseconds()
	if err != nil {
		attempt.failure("registry_unavailable", err)
		return sessiongraph.Graph{}, 0, false, err
	}
	if len(configs) == 0 {
		attempt.failure("no_projects", nil)
		return sessiongraph.Graph{}, 0, false, errors.New("no projects in the registry (run `commandem scan` or `commandem import`)")
	}

	dedupStarted := time.Now()
	_ = canonicalMatrixProjects(configs)
	stats.DedupUS = time.Since(dedupStarted).Microseconds()
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	registryID := matrixInventoryIdentity(projectIdentity, profiles)
	var cachedIdx MatrixIndex
	cachedFresh := true
	cachedReason := matrixReasonCachedOnly
	if cachedOnly {
		idx, file := loadMatrixIndexStatus(matrixIndexPath())
		now := time.Now().UTC()
		av := matrixIndexAvailability(idx, file, registryID, now)
		if av.State == "unavailable" {
			return sessiongraph.Graph{}, 0, false, fmt.Errorf("no compatible cached Matrix index (%s, age %s); refresh the Matrix once",
				av.Reason, av.Age.Round(time.Second))
		}
		cachedIdx = idx
		fresh := ensureMatrixFresh(matrixOriginSessions, idx, configs, matrixFreshBudget)
		missing := matrixMissingRoots(idx, configs, profiles)
		if idx.Registry == registryID {
			if g, projects, truncated, ok := cachedMatrixProjection(idx); ok {
				g.Stats.RegistryUS = stats.RegistryUS
				g.Stats.DedupUS = stats.DedupUS
				g.Stats.IndexAgeSeconds = int64(av.Age / time.Second)
				g.Stats.IndexMissingRoots = missing
				if !fresh.Fresh {
					// State stays "cached" (frozen shape); reason and age say stale.
					g.Stats.IndexReason = matrixReasonStale
				}
				g.Stats.DurationMS = time.Since(pipelineStarted).Milliseconds()
				return g, projects, truncated, nil
			}
		}
		stats.IndexAgeSeconds = int64(av.Age / time.Second)
		stats.IndexMissingRoots = missing
		if idx.Registry != registryID {
			cachedReason = matrixReasonRegistryChanged
		}
		cachedFresh = fresh.Fresh
	}
	projectsWithSessions := map[string]bool{}
	truncated := false
	var data []sessiongraph.SessionData
	var featureHits, featureMisses int
	if cachedOnly {
		idx := cachedIdx
		stats.IndexState = "cached"
		stats.IndexReason = cachedReason
		if !cachedFresh {
			if cachedReason == matrixReasonCachedOnly {
				stats.IndexReason = matrixReasonStale
			}
		}
		data, _, featureHits, featureMisses = projectMatrixIndex(idx, configs, profiles, nil, stats)
	} else {
		data, _, featureHits, featureMisses, err = refreshMatrixIndexObserved(matrixIndexPath(), configs, profiles, stats, attempt)
		if err != nil {
			return sessiongraph.Graph{}, 0, false, err
		}
	}
	if len(data) >= maxGraphNodes {
		data = data[:maxGraphNodes]
		truncated = true
	}
	for _, sd := range data {
		projectsWithSessions[sd.Project] = true
	}

	recordSessionIdentity(stats, data)
	branches, _ := sessiongraph.Load()
	g := buildSessionGraph("", data, branches, stats, featureHits, featureMisses) // "" -> per-node project
	evidenceStarted := time.Now()
	anchors, _ := sessiongraph.LoadAnchors()
	sessiongraph.AttachRoadmapRefs(&g, anchors)
	attachSessionEvidence(&g)
	g.Stats.EvidenceUS = time.Since(evidenceStarted).Microseconds()
	learningStarted := time.Now()
	sessiongraph.ApplyActiveModel(&g)
	g.Stats.LearningUS = time.Since(learningStarted).Microseconds()
	g.Stats.DurationMS = time.Since(pipelineStarted).Milliseconds()
	if !cachedOnly && (g.Stats.IndexState == "fresh" || g.Stats.IndexPublished) {
		_ = saveMatrixProjectionObserved(matrixIndexPath(), registryID, g.Stats.IndexUpdatedAt, g,
			len(projectsWithSessions), truncated, attempt)
	}
	return g, len(projectsWithSessions), truncated, nil
}

func cmdSessionsGraphAll(jsonOut, dot, analyze, cachedOnly bool, model string) int {
	g, withSessions, truncated, err := loadCombinedSessionGraph(cachedOnly)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}

	if analyze {
		return analyzeSessionGraph(g, model)
	}

	switch {
	case jsonOut:
		return emitMatrixJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges, "evidence_edges": g.Evidence, "build_stats": g.Stats, "truncated": truncated}, g.Stats)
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
		sb.WriteString("\nINFERRED conversations that are similar across different projects (strongest first):\n")
		for i, c := range cross {
			if i >= 25 {
				break
			}
			sb.WriteString(fmt.Sprintf("- [%s] %s ~ [%s] %s\n", c.ap, shorten(c.at, 50), c.bp, shorten(c.bt, 50)))
		}
	}
	if len(g.Evidence) > 0 {
		sb.WriteString("\nOBSERVED causal artifacts joined by recorded identity (bounded):\n")
		for i, e := range g.Evidence {
			if i >= 60 {
				break
			}
			n := nodeByID[e.Session]
			sb.WriteString(fmt.Sprintf("- [%s] %s -> %s:%s (%s)\n",
				n.Project, shorten(n.Title, 42), e.Kind, shorten(e.Label, 56), e.Confidence))
		}
	}
	sb.WriteString("\nWrite a concise, actionable analysis in markdown (under ~250 words):\n")
	sb.WriteString("1. **Cross-cutting themes** -- recurring problems/patterns showing up in multiple repos.\n")
	sb.WriteString("2. **Related work** -- which projects are solving similar problems (could share code/approach).\n")
	sb.WriteString("3. **Opportunities** -- concrete consolidation, shared-library extraction, or coordination worth doing.\n")
	sb.WriteString("Prefix each claim with Observed, Inferred, or Unknown. Similarity is inferred, not proof of causation. ")
	sb.WriteString("Do not claim shared files, runs, context, or outcomes unless an observed artifact above supports it. ")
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
	commandStarted := time.Now()
	if forget, _ := cmd.Flags().GetBool("forget-copy"); forget {
		return cmdSessionsForget(cmd, args)
	}
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		fmt.Fprintln(os.Stderr, "commandem: --yes applies only to --forget-copy")
		return 2
	}
	page, _ := cmd.Flags().GetBool("page")
	if err := validateSessionsHistoryPageFlags(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	captureStatus, _ := cmd.Flags().GetBool("capture-status")
	if captureStatus {
		incompatible := false
		cmd.Flags().Visit(func(flag *pflag.Flag) {
			if flag.Name != "capture-status" && flag.Name != "json" {
				incompatible = true
			}
		})
		if incompatible {
			fmt.Fprintln(os.Stderr, "commandem: --capture-status accepts only an optional project and --json")
			return 2
		}
		jsonOut, _ := cmd.Flags().GetBool("json")
		return cmdMatrixCaptureStatus(args, jsonOut)
	}
	view, _ := cmd.Flags().GetBool("view")
	sessionID, _ := cmd.Flags().GetString("session")
	nStr, _ := cmd.Flags().GetString("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	graph, _ := cmd.Flags().GetBool("graph")
	dot, _ := cmd.Flags().GetBool("dot")
	all, _ := cmd.Flags().GetBool("all")
	cachedOnly, _ := cmd.Flags().GetBool("cached")
	analyze, _ := cmd.Flags().GetBool("analyze")
	model, _ := cmd.Flags().GetString("model")
	useWorkbench, _ := cmd.Flags().GetBool("workbench")
	label, _ := cmd.Flags().GetString("label")
	labelBatch, _ := cmd.Flags().GetString("label-batch")
	labelQueue, _ := cmd.Flags().GetBool("label-queue")
	trainLinks, _ := cmd.Flags().GetBool("train-links")
	learningStatus, _ := cmd.Flags().GetBool("learning-status")
	rollbackLearning, _ := cmd.Flags().GetBool("rollback-learning")
	exportLinks, _ := cmd.Flags().GetString("export-links")
	if cachedOnly && (!graph || !all) {
		fmt.Fprintln(os.Stderr, "commandem: --cached requires --graph --all")
		return 2
	}
	if label != "" || labelBatch != "" || labelQueue || trainLinks || learningStatus || rollbackLearning || exportLinks != "" {
		return cmdMatrixLearning(cmd, label, labelQueue, trainLinks, learningStatus, rollbackLearning, jsonOut)
	}

	agent, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	allAccounts, _ := cmd.Flags().GetBool("all-accounts")
	if agent == "" {
		agent = "claude"
	}
	if agent == "acp:copilot" {
		agent = "copilot"
	}
	ledger, _ := cmd.Flags().GetBool("ledger")
	if agent != "claude" && agent != "codex" && agent != "gemini" && agent != "antigravity" && agent != "grok" && agent != "copilot" && agent != "local" {
		fmt.Fprintln(os.Stderr, "commandem: sessions --agent must be claude, codex, gemini, antigravity, grok, copilot, or local")
		return 2
	}
	if allAccounts && strings.TrimSpace(accountName) != "" {
		fmt.Fprintln(os.Stderr, "commandem: --all-accounts and --account cannot be used together")
		return 2
	}
	if allAccounts && (view || ledger) {
		fmt.Fprintln(os.Stderr, "commandem: --all-accounts is for session listings; select --account when viewing one session")
		return 2
	}
	var agentHome, resolvedAccount string
	if agentaccount.Supports(agent) {
		account, err := agentaccount.Resolve(agent, accountName)
		if err != nil {
			if page {
				return emitSessionsHistoryPageError("profile_unavailable", "The selected Profile is unavailable; select it again before loading history.")
			}
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		agentHome = account.Home
		resolvedAccount = account.Name
	} else if accountName != "" && accountName != agentaccount.DefaultName {
		fmt.Fprintf(os.Stderr, "commandem: --account is unavailable with --agent %s\n", agent)
		return 2
	} else if allAccounts {
		fmt.Fprintf(os.Stderr, "commandem: --all-accounts is unavailable with --agent %s\n", agent)
		return 2
	}
	if agent != "claude" && (graph || ledger || all || analyze || dot) {
		fmt.Fprintln(os.Stderr, "commandem: --agent codex/gemini/local supports session listing and --view; graph/ledger options are separate")
		return 2
	}

	n, err := strconv.Atoi(nStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --n %q: %v\n", nStr, err)
		return 2
	}

	// --graph --all: one combined graph across EVERY registered project's
	// sessions (all agents) -- no pattern needed.
	if graph && all {
		return cmdSessionsGraphAll(jsonOut, dot, analyze, cachedOnly, model)
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem sessions` requires a single project pattern (or --graph --all).")
		return 2
	}
	pattern := args[0]

	registryStarted := time.Now()
	configs, err := registry.Load()
	registryUS := time.Since(registryStarted).Microseconds()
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
	if useWorkbench {
		routed, rerr := agentWorkbenchConfig(*cfg, agent)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: sessions workbench: %v\n", rerr)
			return 1
		}
		cfg = routed
	}

	if agent == "antigravity" {
		return cmdAntigravitySessions(view, sessionID, n, jsonOut, agentHome)
	}
	if agent == "grok" {
		return cmdGrokSessions(*cfg, view, sessionID, n, jsonOut, agentHome)
	}
	if agent == "copilot" {
		return cmdCopilotSessions(view, sessionID, n, jsonOut, agentHome)
	}
	if agent == "gemini" {
		return cmdGeminiSessions(*cfg, view, sessionID, n, jsonOut, agentHome, resolvedAccount, allAccounts)
	}
	if agent == "codex" {
		if page {
			before, _ := cmd.Flags().GetString("before")
			return cmdCodexHistoryPage(*cfg, sessionID, n, agentHome, resolvedAccount, before)
		}
		return cmdCodexSessions(*cfg, view, sessionID, n, jsonOut, agentHome, resolvedAccount, allAccounts)
	}
	if agent == "local" {
		return cmdLocalSessions(*cfg, view, sessionID, n, jsonOut)
	}

	if page && agent == "claude" {
		before, _ := cmd.Flags().GetString("before")
		return cmdClaudeHistoryPage(*cfg, sessionID, n, agentHome, resolvedAccount, before)
	}
	var refreshAttempt *matrixRefreshAttempt
	if graph {
		refreshAttempt = beginMatrixRefresh("project", "graph_project")
	}
	var sessions []claude.Session
	var hiddenAccounts []string
	if allAccounts {
		for _, profile := range sessionProfiles("claude") {
			if claude.SessionDirHidden(profile.Home, cfg.WorkingDir) {
				hiddenAccounts = append(hiddenAccounts, profile.Name)
			}
			more, readErr := claude.SessionsAt(profile.Home, cfg.WorkingDir)
			if readErr != nil {
				err = readErr
				break
			}
			for i := range more {
				more[i].Account = profile.Name
			}
			sessions = append(sessions, more...)
		}
		sort.Slice(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	} else {
		sessions, err = claude.SessionsAt(agentHome, cfg.WorkingDir)
		if claude.SessionDirHidden(agentHome, cfg.WorkingDir) {
			name := resolvedAccount
			if name == "" {
				name = "default"
			}
			hiddenAccounts = append(hiddenAccounts, name)
		}
		for i := range sessions {
			sessions[i].Account = resolvedAccount
		}
	}
	if err != nil {
		if refreshAttempt != nil {
			refreshAttempt.failure("provider_inventory_failed", err)
			refreshAttempt.finish(sessiongraph.Graph{}, 0, false, err)
		}
		fmt.Fprintf(os.Stderr, "commandem: reading sessions for %s: %v\n", cfg.Name, err)
		return 1
	}

	// --graph: the session graph for this project -- a "Loom". It PROCESSES the
	// existing session transcripts (sessiongraph.Generate) into nodes + edges:
	// branch edges (recorded lineage + shared-uuid-prefix inference) and similar
	// edges (cosine over session summaries when an embed model is configured,
	// else keyword overlap). text | dot | json.
	if graph {
		stats := &sessiongraph.BuildStats{RegistryUS: registryUS}
		data, skipped, featureHits, featureMisses := gatherSessionDataMeasured(*cfg, stats)
		recordSessionIdentity(stats, data)
		branches, _ := sessiongraph.Load()
		g := buildSessionGraph(cfg.Name, data, branches, stats, featureHits, featureMisses)
		evidenceStarted := time.Now()
		anchors, _ := sessiongraph.LoadAnchors()
		sessiongraph.AttachRoadmapRefs(&g, anchors)
		attachSessionEvidence(&g)
		g.Stats.EvidenceUS = time.Since(evidenceStarted).Microseconds()
		learningStarted := time.Now()
		sessiongraph.ApplyActiveModel(&g)
		g.Stats.LearningUS = time.Since(learningStarted).Microseconds()
		g.Stats.DurationMS = time.Since(commandStarted).Milliseconds()
		refreshAttempt.finish(g, 1, false, nil)
		switch {
		case jsonOut:
			return emitMatrixJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges, "evidence_edges": g.Evidence, "build_stats": g.Stats}, g.Stats)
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

	// A hidden account is said, not read as empty: the note goes to stdout in
	// place of "No Claude sessions" in text mode, and to stderr otherwise so
	// the frozen --json shapes stay unchanged.
	hiddenNotes := hiddenAccountNotes(hiddenAccounts)
	if len(sessions) == 0 && len(hiddenNotes) > 0 && !jsonOut {
		for _, note := range hiddenNotes {
			fmt.Println(note)
		}
		return 0
	}
	for _, note := range hiddenNotes {
		fmt.Fprintln(os.Stderr, "commandem: "+note)
	}
	if len(sessions) == 0 {
		if jsonOut && !view && !ledger {
			return emitJSON(map[string]any{"provider": "claude", "sessions": []claude.Session{}})
		}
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

func cmdMatrixLearning(cmd *cobra.Command, label string, labelQueue, train, status, rollback, jsonOut bool) int {
	if rollback {
		if err := sessiongraph.RollbackLinkModel(); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"active": false, "rolled_back": true})
		}
		fmt.Println("Matrix learned scoring is inactive; deterministic scoring restored.")
		return 0
	}
	feedback, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if batchJSON, _ := cmd.Flags().GetString("label-batch"); batchJSON != "" {
		return recordMatrixLabelBatch(batchJSON, feedback, jsonOut)
	}
	if labelQueue {
		nStr, _ := cmd.Flags().GetString("limit")
		limit, parseErr := strconv.Atoi(nStr)
		if parseErr != nil || limit < 0 {
			fmt.Fprintf(os.Stderr, "commandem: invalid --n %q\n", nStr)
			return 2
		}
		g, _, _, graphErr := loadCombinedSessionGraphFor(false, "label_queue")
		if graphErr != nil {
			fmt.Fprintln(os.Stderr, "commandem:", graphErr)
			return 1
		}
		crossProviderOnly, _ := cmd.Flags().GetBool("cross-provider")
		candidates := sessiongraph.BuildLabelQueueWithOptions(g, feedback, sessiongraph.LabelQueueOptions{
			Limit: limit, CrossProviderOnly: crossProviderOnly,
		})
		pack := sessiongraph.NewLabelReviewPack(candidates, crossProviderOnly)
		corpus := sessiongraph.InspectTrainingCorpus(feedback)
		if jsonOut {
			return emitJSON(map[string]any{
				"corpus": corpus, "candidates": candidates, "cross_provider_only": crossProviderOnly,
				"review_pack": pack,
			})
		}
		fmt.Printf("Matrix labeling: %d/%d labels · %d/%d projects · %d/%d providers · cross-provider %d/%d\n",
			corpus.Labels, corpus.MinimumLabels, corpus.Projects, corpus.MinimumProjects,
			corpus.Providers, corpus.MinimumProviders, corpus.CrossProviderLabels, corpus.MinimumCrossProvider)
		for i, candidate := range candidates {
			fmt.Printf("%2d. [%s/%s] %s  ~  [%s/%s] %s  %.2f  (%s)\n", i+1,
				candidate.FromProject, candidate.FromProvider, shorten(candidate.FromTitle, 38),
				candidate.ToProject, candidate.ToProvider, shorten(candidate.ToTitle, 38),
				candidate.Features.Similarity, strings.Join(candidate.Reasons, ", "))
		}
		return 0
	}
	if path, _ := cmd.Flags().GetString("export-links"); path != "" {
		dataset, exportErr := sessiongraph.ExportTrainingDataset(path, feedback)
		if exportErr != nil {
			fmt.Fprintln(os.Stderr, "commandem:", exportErr)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"path": path, "examples": len(dataset.Examples), "schema_version": dataset.SchemaVersion})
		}
		fmt.Printf("Exported %d frozen Matrix examples to %s.\n", len(dataset.Examples), path)
		return 0
	}
	if status {
		m, modelErr := sessiongraph.LoadLinkModel()
		if modelErr != nil && !errors.Is(modelErr, os.ErrNotExist) {
			fmt.Fprintln(os.Stderr, "commandem:", modelErr)
			return 1
		}
		corpus := sessiongraph.InspectTrainingCorpus(feedback)
		if jsonOut {
			return emitJSON(map[string]any{"labels": corpus.Labels, "minimum_labels": corpus.MinimumLabels, "corpus": corpus, "model": m, "refresh_attempts": inspectMatrixRefresh(), "ordinary_use_pipeline": matrixOrdinaryUsePipelineReadiness(), "bundle_usefulness": inspectMatrixUsefulness()})
		}
		fmt.Printf("Matrix learning: %d/%d labels; %d/%d projects; %d/%d providers; cross-provider %d/%d; active=%v version=%s\n",
			corpus.Labels, corpus.MinimumLabels, corpus.Projects, corpus.MinimumProjects,
			corpus.Providers, corpus.MinimumProviders, corpus.CrossProviderLabels,
			corpus.MinimumCrossProvider, m.Active, m.Version)
		if !corpus.Ready {
			fmt.Printf("training blocked: %s\n", corpus.BlockedReason)
		}
		writeMatrixOrdinaryUsePipeline(os.Stdout)
		printMatrixRefreshSummary(os.Stdout, inspectMatrixRefresh())
		printMatrixUsefulnessSummary(os.Stdout, inspectMatrixUsefulness())
		if m.Version != "" {
			fmt.Printf("holdout=%d baseline_accuracy=%.3f learned_accuracy=%.3f baseline_log_loss=%.3f learned_log_loss=%.3f\n", m.Metrics.Holdout, m.Metrics.BaselineAccuracy, m.Metrics.LearnedAccuracy, m.Metrics.BaselineLogLoss, m.Metrics.LearnedLogLoss)
		}
		return 0
	}
	if train {
		m, trainErr := sessiongraph.TrainLinkModel(feedback)
		if trainErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: Matrix model not activated:", trainErr)
			return 1
		}
		if err := sessiongraph.SaveLinkModel(m); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if jsonOut {
			return emitJSON(m)
		}
		fmt.Printf("Activated %s: held-out accuracy %.3f vs baseline %.3f; rollback with --rollback-learning.\n", m.Version, m.Metrics.LearnedAccuracy, m.Metrics.BaselineAccuracy)
		return 0
	}
	if label != "related" && label != "unrelated" {
		fmt.Fprintln(os.Stderr, "commandem: --label must be related or unrelated")
		return 2
	}
	from, _ := cmd.Flags().GetString("from")
	to, _ := cmd.Flags().GetString("to")
	score, _ := cmd.Flags().GetFloat64("score")
	sharedFile, _ := cmd.Flags().GetBool("shared-file")
	sharedMission, _ := cmd.Flags().GetBool("shared-mission")
	sameModel, _ := cmd.Flags().GetBool("same-model")
	crossProvider, _ := cmd.Flags().GetBool("cross-provider")
	if score < 0 || score > 1 {
		fmt.Fprintln(os.Stderr, "commandem: --score must be between 0 and 1")
		return 2
	}
	fromIdentity, toIdentity, identityErr := matrixPairIdentity(from, to)
	if identityErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", identityErr)
		return 1
	}
	observedCrossProvider := fromIdentity.Provider != toIdentity.Provider
	if crossProvider && !observedCrossProvider {
		fmt.Fprintln(os.Stderr, "commandem: --cross-provider disagrees with the recorded session providers")
		return 2
	}
	item := sessiongraph.LinkFeedback{
		From: from, To: to,
		FromProject: fromIdentity.Project, ToProject: toIdentity.Project,
		FromProvider: fromIdentity.Provider, ToProvider: toIdentity.Provider,
		FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
		Related:         label == "related", Features: sessiongraph.LinkFeatures{
			Similarity: score, SharedFile: sharedFile, SharedMission: sharedMission,
			SameModel: sameModel, CrossProvider: observedCrossProvider,
		}}
	if err := sessiongraph.RecordLinkFeedback(item); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	recorded, _ := sessiongraph.LoadLinkFeedback()
	labelCount := len(recorded)
	corpus := sessiongraph.InspectTrainingCorpus(recorded)
	if jsonOut {
		return emitJSON(map[string]any{"recorded": true, "labels": labelCount, "corpus": corpus})
	}
	fmt.Printf("Recorded Matrix judgment (%d/%d minimum labels).\n", labelCount, sessiongraph.MinimumTrainingLabels)
	return 0
}

type matrixBatchJudgment struct {
	CandidateID string `json:"candidate_id,omitempty"`
	From        string `json:"from"`
	To          string `json:"to"`
	Label       string `json:"label"`
}

type matrixReviewPackSubmission struct {
	PackID            string                `json:"pack_id"`
	FeatureRevision   string                `json:"feature_revision"`
	CrossProviderOnly bool                  `json:"cross_provider_only"`
	CandidateCount    int                   `json:"candidate_count"`
	Decisions         []matrixBatchJudgment `json:"decisions"`
}

func matrixLabelPairKey(from, to string) string {
	if to < from {
		from, to = to, from
	}
	return from + "\x00" + to
}

func recordMatrixLabelBatch(raw string, feedback []sessiongraph.LinkFeedback, jsonOut bool) int {
	if strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return recordMatrixReviewPack(raw, feedback, jsonOut)
	}
	var requested []matrixBatchJudgment
	if err := json.Unmarshal([]byte(raw), &requested); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: --label-batch must be a JSON array of {from,to,label}")
		return 2
	}
	if len(requested) == 0 || len(requested) > 40 {
		fmt.Fprintln(os.Stderr, "commandem: --label-batch needs 1 to 40 judgments")
		return 2
	}
	g, _, _, err := loadCombinedSessionGraphFor(false, "label_batch")
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	batch, err := resolveMatrixLabelBatch(g, feedback, requested)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if err := sessiongraph.RecordLinkFeedbackBatch(batch); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	recorded, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	corpus := sessiongraph.InspectTrainingCorpus(recorded)
	if jsonOut {
		return emitJSON(map[string]any{"recorded": true, "labels_added": len(batch), "labels": len(recorded), "corpus": corpus})
	}
	fmt.Printf("Recorded %d Matrix judgments atomically (%d/%d minimum labels).\n", len(batch), len(recorded), sessiongraph.MinimumTrainingLabels)
	return 0
}

func recordMatrixReviewPack(raw string, feedback []sessiongraph.LinkFeedback, jsonOut bool) int {
	var requested matrixReviewPackSubmission
	if err := json.Unmarshal([]byte(raw), &requested); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: review-pack submission must be a JSON object")
		return 2
	}
	g, _, _, err := loadCombinedSessionGraphFor(false, "review_pack")
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	batch, pack, skipped, err := resolveMatrixReviewPack(g, feedback, requested)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if len(batch) > 0 {
		if err := sessiongraph.RecordLinkFeedbackBatch(batch); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
	}
	recorded, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	corpus := sessiongraph.InspectTrainingCorpus(recorded)
	if jsonOut {
		return emitJSON(map[string]any{
			"recorded": true, "labels_added": len(batch), "skipped": skipped,
			"labels": len(recorded), "corpus": corpus, "pack_id": pack.ID,
		})
	}
	fmt.Printf("Recorded %d Matrix judgments atomically; %d skipped (%d/%d minimum labels).\n",
		len(batch), skipped, len(recorded), sessiongraph.MinimumTrainingLabels)
	return 0
}

func resolveMatrixReviewPack(g sessiongraph.Graph, feedback []sessiongraph.LinkFeedback, requested matrixReviewPackSubmission) ([]sessiongraph.LinkFeedback, sessiongraph.LabelReviewPack, int, error) {
	if requested.PackID == "" || requested.FeatureRevision == "" || requested.CandidateCount < 1 ||
		requested.CandidateCount > sessiongraph.DefaultLabelReviewPackSize {
		return nil, sessiongraph.LabelReviewPack{}, 0, errors.New("review-pack submission is missing its bounded pack identity")
	}
	if requested.FeatureRevision != sessiongraph.CurrentLinkFeatureRevision {
		return nil, sessiongraph.LabelReviewPack{}, 0, errors.New("review pack is stale because Matrix link features changed; reload it before labeling")
	}
	candidates := sessiongraph.BuildLabelQueueWithOptions(g, feedback, sessiongraph.LabelQueueOptions{
		Limit: sessiongraph.DefaultLabelReviewPackSize, CrossProviderOnly: requested.CrossProviderOnly,
	})
	pack := sessiongraph.NewLabelReviewPack(candidates, requested.CrossProviderOnly)
	if pack.ID != requested.PackID || pack.FeatureRevision != requested.FeatureRevision ||
		pack.CandidateCount != requested.CandidateCount {
		return nil, pack, 0, errors.New("review pack is stale because its candidates or evidence changed; reload it before labeling")
	}
	if len(requested.Decisions) != len(candidates) {
		return nil, pack, 0, errors.New("review pack needs one Related, Unrelated, or Skip decision for every candidate")
	}
	byID := make(map[string]sessiongraph.LabelCandidate, len(candidates))
	for _, candidate := range candidates {
		byID[candidate.ID] = candidate
	}
	seen := map[string]bool{}
	judgments := make([]matrixBatchJudgment, 0, len(requested.Decisions))
	skipped := 0
	for _, decision := range requested.Decisions {
		candidate, ok := byID[decision.CandidateID]
		if !ok || candidate.From != decision.From || candidate.To != decision.To {
			return nil, pack, 0, errors.New("review pack contains a stale or mismatched candidate identity")
		}
		if seen[decision.CandidateID] {
			return nil, pack, 0, errors.New("review pack contains a duplicate candidate")
		}
		seen[decision.CandidateID] = true
		switch decision.Label {
		case "related", "unrelated":
			judgments = append(judgments, matrixBatchJudgment{
				CandidateID: decision.CandidateID, From: decision.From, To: decision.To, Label: decision.Label,
			})
		case "skip":
			skipped++
		default:
			return nil, pack, 0, errors.New("every review-pack decision must be related, unrelated, or skip")
		}
	}
	batch, err := resolveMatrixLabelBatch(g, feedback, judgments)
	return batch, pack, skipped, err
}

func resolveMatrixLabelBatch(g sessiongraph.Graph, feedback []sessiongraph.LinkFeedback, requested []matrixBatchJudgment) ([]sessiongraph.LinkFeedback, error) {
	allLimit := len(g.Edges) + len(g.ReviewPairs) + 1
	available := map[string]sessiongraph.LabelCandidate{}
	for _, candidate := range sessiongraph.BuildLabelQueue(g, feedback, allLimit) {
		available[matrixLabelPairKey(candidate.From, candidate.To)] = candidate
	}
	for _, candidate := range sessiongraph.BuildLabelQueueWithOptions(g, feedback, sessiongraph.LabelQueueOptions{
		Limit: allLimit, CrossProviderOnly: true,
	}) {
		available[matrixLabelPairKey(candidate.From, candidate.To)] = candidate
	}

	seen := map[string]bool{}
	batch := make([]sessiongraph.LinkFeedback, 0, len(requested))
	for _, request := range requested {
		if request.Label != "related" && request.Label != "unrelated" {
			return nil, errors.New("every batch label must be related or unrelated")
		}
		key := matrixLabelPairKey(request.From, request.To)
		if seen[key] {
			return nil, errors.New("label batch contains a duplicate pair")
		}
		seen[key] = true
		candidate, ok := available[key]
		if !ok {
			return nil, errors.New("a batch pair is stale, already labeled, or absent from the current review pool")
		}
		batch = append(batch, sessiongraph.LinkFeedback{
			From: candidate.From, To: candidate.To,
			FromProject: candidate.FromProject, ToProject: candidate.ToProject,
			FromProvider: candidate.FromProvider, ToProvider: candidate.ToProvider,
			FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
			Related:         request.Label == "related", Features: candidate.Features,
		})
	}
	return batch, nil
}

type matrixSessionIdentity struct {
	Project  string
	Provider string
}

// matrixPairIdentity resolves provenance from Commandem's own session
// inventory. Feedback flags are operator judgments, but project/provider
// identity is observed data and must never be accepted on trust from argv.
func matrixPairIdentity(from, to string) (matrixSessionIdentity, matrixSessionIdentity, error) {
	g, _, _, err := loadCombinedSessionGraphFor(false, "label_pair_identity")
	if err != nil {
		return matrixSessionIdentity{}, matrixSessionIdentity{}, err
	}
	return resolveMatrixPairIdentity(g.Nodes, from, to)
}

func resolveMatrixPairIdentity(nodes []sessiongraph.Node, from, to string) (matrixSessionIdentity, matrixSessionIdentity, error) {
	if from == "" || to == "" || from == to {
		return matrixSessionIdentity{}, matrixSessionIdentity{}, errors.New("matrix feedback needs two distinct session ids")
	}
	candidates := map[string]map[matrixSessionIdentity]bool{from: {}, to: {}}
	for _, node := range nodes {
		if node.Project == "" || node.Source == "" {
			continue
		}
		identity := matrixSessionIdentity{Project: node.Project, Provider: node.Source}
		for _, id := range []string{node.ID, node.ProviderSessionID()} {
			if set, wanted := candidates[id]; wanted {
				set[identity] = true
			}
		}
	}
	resolve := func(id string) (matrixSessionIdentity, error) {
		set := candidates[id]
		if len(set) == 0 {
			return matrixSessionIdentity{}, fmt.Errorf("session %q is absent from the current Matrix", id)
		}
		if len(set) > 1 {
			return matrixSessionIdentity{}, fmt.Errorf("session %q has ambiguous project/provider provenance", id)
		}
		for identity := range set {
			return identity, nil
		}
		return matrixSessionIdentity{}, fmt.Errorf("session %q has no provenance", id)
	}
	a, err := resolve(from)
	if err != nil {
		return matrixSessionIdentity{}, matrixSessionIdentity{}, err
	}
	b, err := resolve(to)
	return a, b, err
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
		// Object with a named key, never a bare array (the --json contract) --
		// keeps a future additive field non-breaking. The menubar decoder is
		// tolerant of both shapes, so this migration needs no lockstep release.
		if sessions == nil {
			sessions = []claude.Session{}
		}
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(map[string]any{"provider": "claude", "sessions": sessions})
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

// hiddenAccountNotes says why an account's sessions are missing: its folder
// exists but this process may not read it (a lane's sandbox isolates other
// accounts' credentials, or the folder's permissions forbid it).
func hiddenAccountNotes(accounts []string) []string {
	notes := make([]string, 0, len(accounts))
	for _, account := range accounts {
		notes = append(notes, fmt.Sprintf("account %s hidden by this lane's sandbox (credentials isolation) or its folder permissions; run from outside a chat to see it", account))
	}
	return notes
}
