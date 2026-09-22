package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// roadmapDocInfo is the project's ROADMAP.md surfaced READ-ONLY alongside the
// structured [[mission]] entries -- the "bridge both" so a markdown roadmap edit
// shows in the app without touching (or being clobbered by) the phases.
type roadmapDocInfo struct {
	Path    string `json:"path"`    // path relative to the working dir
	Content string `json:"content"` // markdown (capped)
}

// findRoadmapDoc resolves a project's markdown roadmap: an explicit configured
// path (roadmap_doc) first, then the conventions ROADMAP.md / docs/ROADMAP.md.
// Returns nil when none exists.
func findRoadmapDoc(workingDir, explicit string) *roadmapDocInfo {
	var rels []string
	if e := strings.TrimSpace(explicit); e != "" {
		rels = append(rels, e)
	}
	rels = append(rels, "ROADMAP.md", filepath.Join("docs", "ROADMAP.md"))
	for _, rel := range rels {
		p := rel
		if !filepath.IsAbs(p) {
			p = filepath.Join(workingDir, rel)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		content := string(b)
		const maxDoc = 64 * 1024
		if len(content) > maxDoc {
			content = content[:maxDoc] + "\n\n[... truncated ...]"
		}
		return &roadmapDocInfo{Path: rel, Content: content}
	}
	return nil
}

// roadmapDocOverride returns the roadmap_doc configured for the project at
// workingDir (from its registry entry), or "". This lets a project WITHOUT an
// in-repo commandem.toml (added via `commandem add`, e.g. HearthSim) still point the
// app roadmap at a markdown doc whose name isn't a convention (ENGINE_ROADMAP.md).
func roadmapDocOverride(workingDir string) string {
	configs, err := registry.Load()
	if err != nil {
		return ""
	}
	for _, c := range configs {
		if c.WorkingDir == workingDir {
			return c.RoadmapDoc
		}
	}
	return ""
}

// cmdRoadmap lists/edits a project's roadmap Missions (stored as a managed
// [[mission]] block in its in-repo commandem.toml) and, with --suggest, asks an
// LLM for the next steps given the phases + engineering health. Edits are
// 1-indexed and write back via registry.WritePhases (managed block; the rest of
// the manifest is preserved).
func cmdRoadmap(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		jsonOut, _ := cmd.Flags().GetBool("json")
		// --board: every phase across every project as kanban cards (the data
		// behind the app/web roadmap board). Otherwise the cross-project rollup.
		if board, _ := cmd.Flags().GetBool("board"); board {
			return roadmapBoardOutput(jsonOut)
		}
		return roadmapRollup(jsonOut)
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	wd := p.WorkingDir
	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		// No in-repo commandem.toml. If the project has a ROADMAP.md, still surface
		// it (the read-only "bridge both" companion) for --json rather than
		// erroring -- so a markdown roadmap with no structured phases still shows.
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			if doc := findRoadmapDoc(wd, roadmapDocOverride(wd)); doc != nil {
				return emitJSON(map[string]any{"project": p.Name, "missions": []registry.Phase{}, "doc": doc})
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: %v (a roadmap needs a commandem.toml -- run `commandem init` in the project)\n", err)
		return 1
	}
	phases := cfg.Phases
	milestones := cfg.Milestones

	// Group-shared roadmap (LAYERED): if this project shares a group's
	// roadmap_source, the source's phases are the shared BASE. Reads MERGE the
	// base beneath this project's own (local) phases; WRITES stay on this
	// project's manifest, so a member adds its own phases without touching the
	// shared base -- edit that on the source project directly. Base is loaded
	// read-only here; the merge happens just before rendering.
	var sharedBasePhases []registry.Phase
	var sharedBaseMilestones []registry.Milestone
	sharedSource := ""
	sharedWorkingDir := ""
	if src, shared, serr := registry.RoadmapSourceFor(p.Name); serr == nil && shared {
		if sp, _ := resolveProject(src); sp != nil {
			if scfg, e := registry.LoadManifest(sp.WorkingDir); e == nil {
				sharedSource = sp.Name
				sharedBasePhases = scfg.Phases
				sharedBaseMilestones = scfg.Milestones
				sharedWorkingDir = sp.WorkingDir
			}
		}
	}

	jsonOut, _ := cmd.Flags().GetBool("json")
	addTitle, _ := cmd.Flags().GetString("add")
	setIdx, _ := cmd.Flags().GetInt("set")
	rmIdx, _ := cmd.Flags().GetInt("rm")
	moveIdx, _ := cmd.Flags().GetInt("move")
	toIdx, _ := cmd.Flags().GetInt("to")
	status, _ := cmd.Flags().GetString("status")
	note, _ := cmd.Flags().GetString("note")
	title, _ := cmd.Flags().GetString("title")
	suggest, _ := cmd.Flags().GetBool("suggest")
	model, _ := cmd.Flags().GetString("model")
	promoteIdx, _ := cmd.Flags().GetInt("promote")
	pull, _ := cmd.Flags().GetBool("pull")
	syncNow, _ := cmd.Flags().GetBool("sync")
	yes, _ := cmd.Flags().GetBool("yes")
	why, _ := cmd.Flags().GetString("why")
	supports, _ := cmd.Flags().GetString("supports")

	// GitHub issue interop: promote a phase to an issue, sync app-side edits
	// through to the linked issues (app wins), or pull GitHub-side state back.
	// All terminal (they write via WritePhases, which preserves milestones).
	if promoteIdx > 0 {
		return promotePhaseToIssue(wd, cfg.Name, phases, promoteIdx, yes)
	}
	if pull {
		return runRoadmapSync(wd, cfg.Name, roadmapSyncPullOnly)
	}
	if syncNow {
		return runRoadmapSync(wd, cfg.Name, roadmapSyncFull)
	}

	design, _ := cmd.Flags().GetString("design")
	approveDesign, _ := cmd.Flags().GetBool("approve-design")
	force, _ := cmd.Flags().GetBool("force")
	mi, _ := cmd.Flags().GetInt("set-campaign")
	if mi == 0 {
		mi, _ = cmd.Flags().GetInt("set-milestone")
	}
	failDesign := func(err error) int { fmt.Fprintf(os.Stderr, "commandem: design: %v\n", err); return 1 }
	preference, err := roadmap.DesignPreference(cfg)
	if err != nil {
		return failDesign(err)
	}
	if approveDesign && setIdx <= 0 && mi <= 0 {
		return failDesign(fmt.Errorf("--approve-design requires --set N or --set-campaign N"))
	}
	if cmd.Flags().Changed("design") && setIdx == 0 && mi == 0 && addTitle == "" {
		n, err := strconv.Atoi(design)
		if err != nil || n < 1 || n > len(phases) {
			return failDesign(fmt.Errorf("--design wants a Mission number, or a path with --set N/--set-campaign N"))
		}
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			info, err := roadmap.DesignInfoWithBody(wd, "mission", phases[n-1].Design, n)
			if err != nil && info.DesignResolved == "" {
				return failDesign(err)
			}
			return emitJSON(map[string]any{"mission": n, "design": info})
		}
		d, err := roadmap.ReadDesign(wd, phases[n-1].Design, n)
		if err != nil {
			return failDesign(err)
		}
		fmt.Printf("%s\n%s", d.Resolved, d.Body)
		return 0
	}
	if approveDesign && agents.IsUnattendedChild() {
		// Owner-only by construction: an unattended run may draft or edit a
		// design, never stamp its own approval (the agentSelfGate refuses the
		// verb too; this is the belt for a caller that reaches the function).
		return failDesign(fmt.Errorf("--approve-design is refused inside an unattended agent run; only the owner may approve a design"))
	}
	mutated := false

	// Milestone authoring (independent of the phase edits below).
	mt, _ := cmd.Flags().GetString("add-campaign")
	if strings.TrimSpace(mt) == "" {
		mt, _ = cmd.Flags().GetString("add-milestone")
	}
	if strings.TrimSpace(mt) != "" {
		due, _ := cmd.Flags().GetString("due")
		milestones = append(milestones, registry.Milestone{
			Title:  strings.TrimSpace(mt),
			Why:    strings.TrimSpace(why),
			Status: normStatus(status, "next"),
			Due:    due,
		})
		i := len(milestones) - 1
		if preference != "off" {
			link, err := roadmap.ScaffoldDesign(wd, "campaign", i+1, milestones[i].Title)
			if err != nil {
				return failDesign(err)
			}
			milestones[i].Design = link
		}
		mutated = true
	}
	if mi > 0 {
		i := mi - 1
		if i >= len(milestones) {
			fmt.Fprintf(os.Stderr, "commandem: no Campaign %d (have %d).\n", mi, len(milestones))
			return 1
		}
		if cmd.Flags().Changed("design") {
			milestones[i].Design = design
		}
		if approveDesign {
			if err := roadmap.ApproveDesignKind(wd, "campaign", milestones[i].Design, mi); err != nil {
				return failDesign(err)
			}
		}
		if cmd.Flags().Changed("campaign-title") || cmd.Flags().Changed("milestone-title") {
			nt, _ := cmd.Flags().GetString("campaign-title")
			if strings.TrimSpace(nt) == "" {
				nt, _ = cmd.Flags().GetString("milestone-title")
			}
			if nt = strings.TrimSpace(nt); nt != "" {
				old := milestones[i].Title
				milestones[i].Title = nt
				// Re-point supporting phases so the link survives the rename.
				for j := range phases {
					if phases[j].Milestone == old {
						phases[j].Milestone = nt
					}
				}
			}
		}
		if cmd.Flags().Changed("why") {
			milestones[i].Why = strings.TrimSpace(why)
		}
		if cmd.Flags().Changed("status") {
			milestones[i].Status = normStatus(status, milestones[i].Status)
		}
		if cmd.Flags().Changed("due") {
			due, _ := cmd.Flags().GetString("due")
			milestones[i].Due = due
		}
		// Comment thread on this milestone, mirroring the phase thread (owner:
		// "where are comments for milestones"). Works on a DONE milestone too,
		// which is the point: a goal's record of how it evolved outlives it.
		if addC, _ := cmd.Flags().GetString("add-comment"); addC != "" {
			milestones[i].Comments = append(milestones[i].Comments, registry.MilestoneComment{
				Text: addC, At: time.Now().UTC().Format(time.RFC3339)})
		}
		if rmC, _ := cmd.Flags().GetInt("rm-comment"); rmC > 0 {
			if rmC > len(milestones[i].Comments) {
				fmt.Fprintf(os.Stderr, "commandem: Campaign %d has no comment %d.\n", mi, rmC)
				return 1
			}
			milestones[i].Comments = append(milestones[i].Comments[:rmC-1],
				milestones[i].Comments[rmC:]...)
		}
		mutated = true
	}
	rmCampaign, _ := cmd.Flags().GetInt("rm-campaign")
	if rmCampaign == 0 {
		rmCampaign, _ = cmd.Flags().GetInt("rm-milestone")
	}
	if mi := rmCampaign; mi > 0 {
		i := mi - 1
		if i >= len(milestones) {
			fmt.Fprintf(os.Stderr, "commandem: no Campaign %d (have %d).\n", mi, len(milestones))
			return 1
		}
		gone := milestones[i].Title
		milestones = append(milestones[:i], milestones[i+1:]...)
		for j := range phases { // orphan, don't delete, the supporting phases
			if phases[j].Milestone == gone {
				phases[j].Milestone = ""
			}
		}
		mutated = true
	}

	// Phase edits (exclusive: add XOR set XOR rm XOR move).
	switch {
	case addTitle != "":
		due, _ := cmd.Flags().GetString("due")
		ph := registry.Phase{Title: addTitle, Status: normStatus(status, "next"), Note: note, Due: due}
		if cmd.Flags().Changed("supports") {
			ph.Milestone = resolveMilestoneRef(supports, milestones)
		}
		ph.Design = design
		if preference != "off" && ph.Design == "" {
			link, err := roadmap.ScaffoldDesign(wd, "mission", len(phases)+1, ph.Title)
			if err != nil {
				return failDesign(err)
			}
			ph.Design = link
		}
		if preference == "approve" && ph.Status == "now" {
			if err := roadmap.GateDesign(wd, &ph, len(phases)+1, force); err != nil {
				return failDesign(err)
			}
		}
		phases = append(phases, ph)
		mutated = true
	case setIdx > 0:
		i := setIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: no Mission %d (have %d).\n", setIdx, len(phases))
			return 1
		}
		if cmd.Flags().Changed("design") {
			phases[i].Design = design
		}
		if approveDesign {
			if err := roadmap.ApproveDesign(wd, phases[i].Design, setIdx); err != nil {
				return failDesign(err)
			}
		}
		if preference == "approve" && cmd.Flags().Changed("status") && normStatus(status, "") == "now" {
			if err := roadmap.GateDesign(wd, &phases[i], setIdx, force); err != nil {
				return failDesign(err)
			}
		}
		if cmd.Flags().Changed("status") {
			phases[i].Status = normStatus(status, phases[i].Status)
		}
		if cmd.Flags().Changed("title") && title != "" {
			phases[i].Title = title
		}
		if cmd.Flags().Changed("note") {
			phases[i].Note = note
		}
		if cmd.Flags().Changed("due") {
			due, _ := cmd.Flags().GetString("due")
			phases[i].Due = due
		}
		if cmd.Flags().Changed("supports") {
			phases[i].Milestone = resolveMilestoneRef(supports, milestones)
		}
		// Task sub-items on this phase.
		if addTask, _ := cmd.Flags().GetString("add-task"); addTask != "" {
			phases[i].Tasks = append(phases[i].Tasks, registry.PhaseTask{Title: addTask})
		}
		if tIdx, _ := cmd.Flags().GetInt("toggle-task"); tIdx > 0 {
			if tIdx > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d (have %d).\n", setIdx, tIdx, len(phases[i].Tasks))
				return 1
			}
			phases[i].Tasks[tIdx-1].Done = !phases[i].Tasks[tIdx-1].Done
		}
		// --cycle-task M advances task M through pending -> done -> ask -> skip
		// (the app's checkbox click); --task-state "M=state" sets it explicitly.
		if cIdx, _ := cmd.Flags().GetInt("cycle-task"); cIdx > 0 {
			if cIdx > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d (have %d).\n", setIdx, cIdx, len(phases[i].Tasks))
				return 1
			}
			t := &phases[i].Tasks[cIdx-1]
			registry.SetTaskState(t, registry.NextTaskState(t.TaskState()))
		}
		if ts, _ := cmd.Flags().GetString("task-state"); ts != "" {
			mIdx, state, ok := parseTaskState(ts)
			if !ok || mIdx < 1 || mIdx > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: --task-state wants \"M=state\" (state: pending|done|ask|skip), M in 1..%d.\n", len(phases[i].Tasks))
				return 2
			}
			registry.SetTaskState(&phases[i].Tasks[mIdx-1], state)
		}
		// Comment thread on this phase (works on done phases too -- the point
		// of the feature: comment on finished work).
		if addComment, _ := cmd.Flags().GetString("add-comment"); addComment != "" {
			phases[i].Comments = append(phases[i].Comments, registry.PhaseComment{
				Text: addComment, At: time.Now().UTC().Format(time.RFC3339)})
		}
		if rmC, _ := cmd.Flags().GetInt("rm-comment"); rmC > 0 {
			if rmC > len(phases[i].Comments) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no comment %d.\n", setIdx, rmC)
				return 1
			}
			phases[i].Comments = append(phases[i].Comments[:rmC-1], phases[i].Comments[rmC:]...)
		}
		if rmTask, _ := cmd.Flags().GetInt("rm-task"); rmTask > 0 {
			if rmTask > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d.\n", setIdx, rmTask)
				return 1
			}
			phases[i].Tasks = append(phases[i].Tasks[:rmTask-1], phases[i].Tasks[rmTask:]...)
		}
		mutated = true
	case rmIdx > 0:
		i := rmIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: no Mission %d.\n", rmIdx)
			return 1
		}
		phases = append(phases[:i], phases[i+1:]...)
		mutated = true
	case moveIdx > 0 && toIdx > 0:
		from, to := moveIdx-1, toIdx-1
		if from >= len(phases) || to >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: move out of range (have %d Missions).\n", len(phases))
			return 1
		}
		phases = movePhase(phases, from, to)
		mutated = true
	}

	road := registry.Roadmap{Milestones: milestones, Phases: phases}
	if mutated {
		if err := registry.WriteRoadmap(wd, road); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write roadmap: %v\n", err)
			return 1
		}
	}

	// Opportunistic GitHub sync (fire-and-forget, offline-tolerant, no
	// daemon): a mutation pushes app-side edits through to linked issues; a
	// plain read (the app's roadmap tab open shells `roadmap <p> --json`)
	// re-syncs occasionally, debounced. Never blocks or errors this command.
	if !suggest {
		maybeAutoSyncRoadmap(wd, cfg.Name, phases, mutated)
	}

	if suggest {
		return suggestRoadmap(cfg, road, model)
	}

	// Compose the DISPLAY roadmap: the shared base (from the group source)
	// beneath this project's own phases, deduped by title so an initial forked
	// copy collapses into the base instead of doubling. Writes above already
	// landed on this project's own manifest; only the rendered view merges.
	displayPhases, displayMilestones := phases, milestones
	localCount := 0
	if sharedSource != "" {
		displayPhases = mergeSharedPhases(sharedBasePhases, phases)
		displayMilestones = mergeSharedMilestones(sharedBaseMilestones, milestones)
		localCount = len(displayPhases) - len(sharedBasePhases)
	}
	displayRoad := registry.Roadmap{Milestones: displayMilestones, Phases: displayPhases}

	if jsonOut {
		// Computed design metadata is a JSON read view, separate from the
		// registry values used by the comment-preserving writer.
		ph := roadmap.PhaseViews(wd, phases)
		designs := roadmap.MilestoneViews(wd, milestones)
		if sharedSource != "" {
			ph = mergeSharedItems(roadmap.PhaseViews(sharedWorkingDir, sharedBasePhases), ph,
				func(p roadmap.PhaseView) string { return p.Title })
			designs = mergeSharedItems(roadmap.MilestoneViews(sharedWorkingDir, sharedBaseMilestones), designs,
				func(m roadmap.MilestoneView) string { return m.Title })
		}
		sortMode, _ := cmd.Flags().GetString("sort")
		ph = sortPhaseItems(ph, sortMode, func(p roadmap.PhaseView) registry.Phase { return p.Phase })
		ms := milestoneViews(displayMilestones, displayPhases)
		for i := range ms {
			ms[i].DesignInfo = designs[i].DesignInfo
		}

		out := map[string]any{
			"project":   cfg.Name,
			"campaigns": ms,
			"missions":  ph,
			"next":      roadmapNextAction(displayRoad),
		}
		if sharedSource != "" {
			// Additive: names the shared source and how many trailing phases are
			// THIS project's own, so a client can section shared vs local.
			out["shared_source"] = sharedSource
			out["local_mission_count"] = localCount
		}
		explicit := cfg.RoadmapDoc
		if explicit == "" {
			explicit = roadmapDocOverride(wd)
		}
		if doc := findRoadmapDoc(wd, explicit); doc != nil {
			out["doc"] = doc
		}
		return emitJSON(out)
	}

	if sharedSource != "" {
		fmt.Printf("commandem: %s shows a shared roadmap from %s + %d local Mission(s)\n",
			cfg.Name, sharedSource, localCount)
	}
	renderRoadmapText(cfg.Name, displayRoad)
	return 0
}

// mergeSharedPhases layers a project's own phases beneath a shared base: the
// base first, then local phases whose title isn't already in the base (so an
// initial forked copy collapses into the base rather than doubling).
func mergeSharedPhases(base, local []registry.Phase) []registry.Phase {
	return mergeSharedItems(base, local, func(p registry.Phase) string { return p.Title })
}

// mergeSharedMilestones layers a project's own milestones beneath a shared
// base, deduped by title -- the milestone analog of mergeSharedPhases.
func mergeSharedMilestones(base, local []registry.Milestone) []registry.Milestone {
	return mergeSharedItems(base, local, func(m registry.Milestone) string { return m.Title })
}

// Use the same merge for persisted items and their computed JSON views.
func mergeSharedItems[T any](base, local []T, title func(T) string) []T {
	seen := map[string]bool{}
	for _, item := range base {
		seen[strings.ToLower(strings.TrimSpace(title(item)))] = true
	}
	out := append([]T{}, base...)
	for _, item := range local {
		if !seen[strings.ToLower(strings.TrimSpace(title(item)))] {
			out = append(out, item)
		}
	}
	return out
}

// resolveMilestoneRef turns a --supports value into a stored milestone title.
// Empty clears the link. A bare number selects milestone N (1-indexed). Text
// matches an existing milestone by exact title, then case-insensitive
// substring; an unmatched string is kept verbatim, so you can link a phase to a
// milestone you're about to add (the render nests it once the titles agree).
func resolveMilestoneRef(ref string, milestones []registry.Milestone) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(milestones) {
		return milestones[n-1].Title
	}
	for _, m := range milestones {
		if strings.EqualFold(m.Title, ref) {
			return m.Title
		}
	}
	low := strings.ToLower(ref)
	for _, m := range milestones {
		if strings.Contains(strings.ToLower(m.Title), low) {
			return m.Title
		}
	}
	return ref
}

// milestoneView is a milestone plus its supporting-phase progress -- the shape
// the app/web roadmap and `--json` render. The embedded Milestone's fields
// (title/why/status/due) flatten into the JSON object.
type milestoneView struct {
	registry.Milestone
	roadmap.DesignInfo
	PhasesDone  int `json:"missions_done"`
	PhasesTotal int `json:"missions_total"`
}

// milestoneViews attaches each milestone's supporting-phase progress.
func milestoneViews(milestones []registry.Milestone, phases []registry.Phase) []milestoneView {
	out := make([]milestoneView, 0, len(milestones))
	for _, m := range milestones {
		d, t := milestoneProgress(m.Title, phases)
		out = append(out, milestoneView{Milestone: m, PhasesDone: d, PhasesTotal: t})
	}
	return out
}

// milestoneProgress counts done/total phases supporting a milestone title.
func milestoneProgress(title string, phases []registry.Phase) (done, total int) {
	for _, p := range phases {
		if p.Milestone == title {
			total++
			if p.Status == "done" {
				done++
			}
		}
	}
	return done, total
}

// milestoneDisplayOrderIdx sorts milestone indices into workflow order (now ->
// next -> later -> done), keeping each milestone's stored index for addressing.
func milestoneDisplayOrderIdx(ms []registry.Milestone) []int {
	idx := make([]int, len(ms))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return registry.PhaseStatusRank(ms[idx[a]].Status) < registry.PhaseStatusRank(ms[idx[b]].Status)
	})
	return idx
}

// roadmapNextAction names the single highest-leverage next step -- the proactive
// core: which milestone to push, and the concrete phase that moves it. Purely
// deterministic (no LLM, no spend); `--suggest` is the richer model-backed
// sibling. The ladder: no milestones -> define the goals; an active milestone
// with a "now"/"next" phase -> that phase; a milestone with no phases -> add
// one; everything done -> decide the next goal.
func roadmapNextAction(r registry.Roadmap) string {
	if len(r.Milestones) == 0 {
		return "Define the Campaigns this roadmap is working toward (roadmap --add-campaign \"...\")."
	}
	m := activeMilestone(r.Milestones)
	if m == nil {
		return "Every Campaign is done. Decide the next outcome, or archive the roadmap."
	}
	supporting := phasesFor(m.Title, r.Phases)
	if len(supporting) == 0 {
		return fmt.Sprintf("Campaign %q has no Missions -- add one that moves it (roadmap --add \"...\" --supports %q --status now).", m.Title, m.Title)
	}
	if p := firstWithStatus(supporting, "now"); p != nil {
		return fmt.Sprintf("Finish %q (supports %q).", p.Title, m.Title)
	}
	if p := firstWithStatus(supporting, "next"); p != nil {
		return fmt.Sprintf("Start %q (supports %q).", p.Title, m.Title)
	}
	return fmt.Sprintf("All Missions for %q are done -- mark the Campaign done, or add the remaining work.", m.Title)
}

// activeMilestone picks the milestone to push: an explicit "now", else the
// earliest-due unfinished, else the first non-done in author order.
func activeMilestone(ms []registry.Milestone) *registry.Milestone {
	for i := range ms {
		if ms[i].Status == "now" {
			return &ms[i]
		}
	}
	var best *registry.Milestone
	var bestDue time.Time
	for i := range ms {
		if ms[i].Status == "done" {
			continue
		}
		d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(ms[i].Due), time.Local)
		if err != nil {
			continue
		}
		if best == nil || d.Before(bestDue) {
			best, bestDue = &ms[i], d
		}
	}
	if best != nil {
		return best
	}
	for i := range ms {
		if ms[i].Status != "done" {
			return &ms[i]
		}
	}
	return nil
}

func phasesFor(title string, phases []registry.Phase) []registry.Phase {
	var out []registry.Phase
	for _, p := range phases {
		if p.Milestone == title {
			out = append(out, p)
		}
	}
	return out
}

func firstWithStatus(phases []registry.Phase, status string) *registry.Phase {
	for i := range phases {
		if phases[i].Status == status {
			return &phases[i]
		}
	}
	return nil
}

// renderRoadmapText prints the roadmap organized around its goals: each
// milestone (its why + progress) with the phases supporting it nested beneath,
// then any unaligned phases (flagged -- work that isn't tied to a goal), and
// finally the proactive next action.
func renderRoadmapText(name string, r registry.Roadmap) {
	if len(r.Milestones) == 0 && len(r.Phases) == 0 {
		fmt.Printf("%s: no roadmap yet. Start with a Campaign and a Mission:\n"+
			"  commandem roadmap %q --add-campaign \"first outcome\" --status now\n"+
			"  commandem roadmap %q --add \"first Mission\" --status now --supports \"first outcome\"\n", name, name, name)
		return
	}
	fmt.Printf("Roadmap for %s\n", name)

	if len(r.Milestones) > 0 {
		fmt.Printf("\nCampaigns:\n")
		for _, mi := range milestoneDisplayOrderIdx(r.Milestones) {
			m := r.Milestones[mi]
			done, total := milestoneProgress(m.Title, r.Phases)
			line := fmt.Sprintf("  %d. %s %s", mi+1, statusMark(m.Status), m.Title)
			if total > 0 {
				line += fmt.Sprintf("  %s %d/%d", progressBar(done, total, 8), done, total)
			}
			if m.Due != "" {
				line += "  [due " + m.Due + dueSuffix(m.Due) + "]"
			}
			fmt.Println(line)
			if w := strings.TrimSpace(m.Why); w != "" {
				fmt.Printf("       why: %s\n", w)
			}
			printPhaseLines(r.Phases, func(p registry.Phase) bool { return p.Milestone == m.Title }, "       ")
		}
	}

	// Phases that support no (existing) milestone -- work not tied to a goal.
	unaligned := func(p registry.Phase) bool {
		if strings.TrimSpace(p.Milestone) == "" {
			return true
		}
		for _, m := range r.Milestones {
			if m.Title == p.Milestone {
				return false
			}
		}
		return true // links a milestone that no longer exists
	}
	anyUnaligned := false
	for _, p := range r.Phases {
		if unaligned(p) {
			anyUnaligned = true
			break
		}
	}
	if anyUnaligned {
		if len(r.Milestones) == 0 {
			fmt.Printf("\nMissions:\n")
		} else {
			fmt.Printf("\nUnaligned Missions (not supporting any Campaign):\n")
		}
		printPhaseLines(r.Phases, unaligned, "  ")
	}

	if na := roadmapNextAction(r); na != "" {
		fmt.Printf("\nNext: %s\n", na)
	}
}

// printPhaseLines prints the phases matching keep, in workflow order, each
// keeping its STORED 1-based index (so --set N still addresses them); indent
// prefixes every line so a nested phase reads under its milestone.
func printPhaseLines(phases []registry.Phase, keep func(registry.Phase) bool, indent string) {
	for _, i := range phaseDisplayOrderIdx(phases) {
		p := phases[i]
		if !keep(p) {
			continue
		}
		line := fmt.Sprintf("%s%d. %s %s", indent, i+1, statusMark(p.Status), p.Title)
		if p.Due != "" {
			line += "  [due " + p.Due + dueSuffix(p.Due) + "]"
		}
		if p.Issue > 0 {
			line += fmt.Sprintf("  (#%d)", p.Issue)
		}
		if p.Note != "" {
			line += "  -- " + p.Note
		}
		fmt.Println(line)
		for j, t := range p.Tasks {
			box := "[ ]"
			if t.Done {
				box = "[x]"
			}
			fmt.Printf("%s     %d.%d %s %s\n", indent, i+1, j+1, box, t.Title)
		}
	}
}

// phaseDisplayOrderIdx returns the phase indices sorted into workflow display
// order (now -> next -> later -> done), stable within a status so equal-status
// phases keep their authored order. It returns INDICES (not phases) so callers
// preserve each phase's stored position for edit addressing.
func phaseDisplayOrderIdx(phases []registry.Phase) []int {
	idx := make([]int, len(phases))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return registry.PhaseStatusRank(phases[idx[a]].Status) <
			registry.PhaseStatusRank(phases[idx[b]].Status)
	})
	return idx
}

// sortPhasesForJSON returns a COPY of phases ordered per the `roadmap --json
// --sort` mode: "name" (case-insensitive by title), "status" (workflow rank
// now->next->later->done, stable within a status), or "order" (the authored/
// stored order -- the default, unchanged). An unknown/empty mode falls back to
// "order". It sorts a COPY so the caller's slice (and the manifest order the
// CLI/app edit phases by 1-indexed position) is never reordered.
func sortPhasesForJSON(phases []registry.Phase, mode string) []registry.Phase {
	return sortPhaseItems(phases, mode, func(p registry.Phase) registry.Phase { return p })
}

func sortPhaseItems[T any](items []T, mode string, phase func(T) registry.Phase) []T {
	out := append([]T{}, items...)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "name":
		sort.SliceStable(out, func(a, b int) bool {
			return strings.ToLower(phase(out[a]).Title) < strings.ToLower(phase(out[b]).Title)
		})
	case "status":
		sort.SliceStable(out, func(a, b int) bool {
			return registry.PhaseStatusRank(phase(out[a]).Status) < registry.PhaseStatusRank(phase(out[b]).Status)
		})
	}
	return out
}

// movePhase relocates the phase at index from to index to, shifting the others,
// and returns the reordered slice. Both indices must be in range (the caller
// bounds-checks). Extracted from cmdRoadmap so the index math is unit-tested.
func movePhase(phases []registry.Phase, from, to int) []registry.Phase {
	ph := phases[from]
	phases = append(phases[:from], phases[from+1:]...)
	rest := append([]registry.Phase{ph}, phases[to:]...)
	return append(phases[:to], rest...)
}

func normStatus(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, v := range registry.PhaseStatuses {
		if s == v {
			return s
		}
	}
	return fallback
}

// parseTaskState parses a --task-state "M=state" value into a 1-based task
// index and a validated state token. ok=false on a malformed value or an
// unknown state.
func parseTaskState(v string) (idx int, state string, ok bool) {
	eq := strings.IndexByte(v, '=')
	if eq <= 0 {
		return 0, "", false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v[:eq]))
	if err != nil {
		return 0, "", false
	}
	state = strings.ToLower(strings.TrimSpace(v[eq+1:]))
	switch state {
	case registry.TaskStatePending, registry.TaskStateDone,
		registry.TaskStateAsk, registry.TaskStateSkip:
		return n, state, true
	default:
		return 0, "", false
	}
}

func statusMark(s string) string {
	switch s {
	case "done":
		return "[x] done "
	case "now":
		return "[>] NOW  "
	case "next":
		return "[ ] next "
	default:
		return "[ ] later"
	}
}

// suggestRoadmap asks the LLM for prioritized next steps given the roadmap
// (milestones/goals + phases) and the project's engineering-health checks. It is
// told to reason from the goals down, so the advice serves the milestones rather
// than being a flat phase to-do list.
func suggestRoadmap(cfg registry.ProjectConfig, road registry.Roadmap, model string) int {
	phases := road.Phases
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("You are advising on the next steps for the coding project %q.\n\n", cfg.Name))
	if len(road.Milestones) > 0 {
		sb.WriteString("Campaigns (status = done|now|next|later; every Mission should serve one):\n")
		for _, m := range road.Milestones {
			d, tot := milestoneProgress(m.Title, phases)
			sb.WriteString(fmt.Sprintf("- [%s] %s (%d/%d Missions done)", m.Status, m.Title, d, tot))
			if w := strings.TrimSpace(m.Why); w != "" {
				sb.WriteString(" -- " + w)
			}
			if m.Due != "" {
				sb.WriteString(" [due " + m.Due + "]")
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	if len(phases) > 0 {
		sb.WriteString("Roadmap Missions (status = done|now|next|later; -> names the Campaign it supports):\n")
		for _, ph := range phases {
			sb.WriteString(fmt.Sprintf("- [%s] %s", ph.Status, ph.Title))
			if ph.Milestone != "" {
				sb.WriteString(" -> " + ph.Milestone)
			} else {
				sb.WriteString(" -> (unaligned)")
			}
			if ph.Note != "" {
				sb.WriteString(" -- " + ph.Note)
			}
			sb.WriteString("\n")
		}
	} else {
		sb.WriteString("No roadmap Missions defined yet.\n")
	}
	hp := health.RunProjectChecks(cfg)
	sb.WriteString(fmt.Sprintf("\nEngineering health (%d/%d checks passing):\n", hp.Passed, hp.Total))
	for _, r := range hp.Checks {
		sb.WriteString(fmt.Sprintf("- %s: %s -- %s\n", r.Name, r.Status, r.Message))
	}

	// Memory-ranked: pull relevant cross-project lessons (memory.Search via
	// buildMemorySeed) keyed on the roadmap's live work, so the suggestion is
	// informed by how you solved similar things in OTHER repos, not generic
	// advice. Reference-only framing; degrades silently when memory is empty.
	seededFrom := 0
	if q := roadmapMemoryQuery(cfg.Name, phases); q != "" {
		if seed, n := buildMemorySeed(q, 4); n > 0 {
			sb.WriteString("\n" + seed)
			seededFrom = n
		}
	}

	sb.WriteString("\nWrite 3-5 concrete, prioritized next steps in markdown (under ~200 words). " +
		"Reason FROM THE OUTCOMES DOWN: which Campaign most needs to move, and the specific Mission(s) that " +
		"advance it. Be OPINIONATED: finishing the active Campaign's 'now' work, the highest-value 'next' " +
		"Mission, any UNALIGNED Mission that should be tied to a Campaign or dropped, and the biggest " +
		"engineering-health gaps (tests, coverage, linting, pre-commit, trunk-based). " +
		"Be specific to this project; skip generic advice. If a cross-project lesson above is relevant, apply it.\n")

	provider, err := llm.Resolve(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure its CLI/credentials, or pass --model).\n", provider.Name())
		return 1
	}
	out, err := provider.Query(sb.String(), 900)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: suggest failed: %v\n", err)
		return 1
	}
	fmt.Println(strings.TrimSpace(out))
	if seededFrom > 0 {
		fmt.Fprintf(os.Stderr, "\n(informed by %d relevant cross-project lesson(s) from commandem memory)\n", seededFrom)
	}
	return 0
}

// roadmapMemoryQuery builds a memory-search query from a project's LIVE roadmap
// work -- the "now" phase plus the first "next" titles -- so buildMemorySeed
// surfaces lessons relevant to what's actually in flight, not the whole history.
func roadmapMemoryQuery(project string, phases []registry.Phase) string {
	var parts []string
	for _, ph := range phases {
		if ph.Status == "now" || ph.Status == "next" {
			parts = append(parts, ph.Title)
		}
		if len(parts) >= 3 {
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return project + ": " + strings.Join(parts, "; ")
}

// roadmapRollup renders a cross-project view of every registered project's
// roadmap -- the command-center answer to "what's in flight everywhere": each
// project's current "now" phase + done/total progress, projects with active work
// first. `commandem roadmap` with no project pattern. The gathering + sort live
// in internal/roadmap (shared with digest, the web endpoint, and the MCP tool).
func roadmapRollup(jsonOut bool) int {
	rows, totalDone, totalPhases, active := roadmap.Rollup()
	// Scope to the active workspace (Rollup loads the full registry; the digest/
	// web consumers keep the unscoped Rollup, only this verb filters). Recompute
	// the totals over the members. nil = no workspace = no-op.
	if members := workspace.MemberNames(); members != nil {
		kept := rows[:0]
		totalDone, totalPhases, active = 0, 0, 0
		for _, r := range rows {
			if !members[r.Project] {
				continue
			}
			kept = append(kept, r)
			totalDone += r.Done
			totalPhases += r.Total
			if r.Now != "" {
				active++
			}
		}
		rows = kept
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"projects":       rows,
			"active":         active,
			"missions_done":  totalDone,
			"missions_total": totalPhases,
		})
	}

	if len(rows) == 0 {
		fmt.Println("No project roadmaps yet. Add Missions with `commandem roadmap <project> --add \"...\"`.")
		return 0
	}
	fmt.Printf("Roadmaps across %d project(s):\n", len(rows))
	w := 0
	for _, r := range rows {
		if len(r.Project) > w {
			w = len(r.Project)
		}
	}
	for _, r := range rows {
		line := fmt.Sprintf("  %-*s  %s  %d/%d", w, r.Project, progressBar(r.Done, r.Total, 10), r.Done, r.Total)
		switch {
		case r.Now != "":
			line += "  now: " + r.Now
		case r.Done == r.Total:
			line += "  (complete)"
		}
		fmt.Println(line)
	}
	fmt.Printf("\n%d project(s) with active work; %d/%d Missions done overall.\n", active, totalDone, totalPhases)
	return 0
}

// roadmapBoardOutput prints the board -- JSON for the app/web, or a
// status-grouped text view for the terminal. The card list is built in
// internal/roadmap (shared with the web board view).
func roadmapBoardOutput(jsonOut bool) int {
	cards, milestones := roadmap.BoardData()
	// Scope the cross-project board to the ACTIVE workspace (the menubar Home's
	// roadmap kanban reads this). nil members = no workspace = no-op;
	// --all-workspaces bypasses via ActiveName.
	if members := workspace.MemberNames(); members != nil {
		kept := cards[:0]
		for _, c := range cards {
			if members[c.Project] {
				kept = append(kept, c)
			}
		}
		cards = kept
		keptMilestones := milestones[:0]
		for _, m := range milestones {
			if members[m.Project] {
				keptMilestones = append(keptMilestones, m)
			}
		}
		milestones = keptMilestones
	}
	if jsonOut {
		if cards == nil {
			cards = []roadmap.Card{}
		}
		if milestones == nil {
			milestones = []roadmap.MilestoneCard{}
		}
		return emitJSON(map[string]any{"missions": cards, "campaigns": milestones})
	}
	if len(cards) == 0 {
		fmt.Println("No project roadmaps yet. Add Missions with `commandem roadmap <project> --add \"...\"`.")
		return 0
	}
	for _, st := range registry.PhaseStatuses {
		var col []roadmap.Card
		for _, c := range cards {
			if c.Status == st {
				col = append(col, c)
			}
		}
		if len(col) == 0 {
			continue
		}
		fmt.Printf("\n%s (%d)\n", strings.ToUpper(st), len(col))
		for _, c := range col {
			fmt.Printf("  %-18s  %s\n", c.Project, c.Title)
		}
	}
	return 0
}

// promotePhaseToIssue creates a GitHub issue from a phase (`gh issue create`
// in the repo) and stores the issue number back on the phase -- the local
// authoring surface pushing up to the shared tracker. Outward-facing: confirms
// unless yes.
func promotePhaseToIssue(workingDir, project string, phases []registry.Phase, idx int, yes bool) int {
	i := idx - 1
	if i < 0 || i >= len(phases) {
		fmt.Fprintf(os.Stderr, "commandem: no Mission %d (have %d).\n", idx, len(phases))
		return 1
	}
	ph := phases[i]
	if ph.Issue > 0 {
		fmt.Printf("Mission %d is already linked to issue #%d.\n", idx, ph.Issue)
		return 0
	}
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}
	if !yes {
		fmt.Printf("Create a GitHub issue from Mission %d %q in %s? [y/N] ", idx, ph.Title, project)
		if !confirmYes() {
			fmt.Println("Not created.")
			return 0
		}
	}
	// Compose note -> managed task checklist -> status footer via the same
	// upserts sync uses, so the issue body's shape is identical either way and
	// GitHub renders the [[mission.task]] items as a native task list.
	body := strings.TrimSpace(ph.Note)
	if body == "" {
		body = "(no description)"
	}
	body = roadmap.UpsertTaskBlock(body, ph.Tasks)
	body = roadmap.UpsertStatusFooter(body, ph.Status, ph.Due)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "gh", "issue", "create", "--title", ph.Title, "--body", body)
	c.Dir = workingDir
	out, err := c.Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gh issue create: %v\n", err)
		return 1
	}
	url := strings.TrimSpace(string(out))
	num := parseIssueNumber(url)
	if num == 0 {
		fmt.Fprintf(os.Stderr, "commandem: created the issue but couldn't parse its number from %q.\n", url)
		return 1
	}
	phases[i].Issue = num
	// Stamp the sync fingerprint next to the link: the issue now mirrors this
	// exact state, so GitHub-side checkbox edits can pull back until the phase
	// is next touched locally (the app-wins conflict policy).
	phases[i].SyncHash = roadmap.PhaseFingerprint(phases[i])
	phases[i].SyncedAt = time.Now().Format(time.RFC3339)
	if err := registry.WritePhases(workingDir, phases); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: link write: %v\n", err)
		return 1
	}
	fmt.Printf("Linked Mission %d to issue #%d: %s\n", idx, num, url)
	return 0
}

// dueSuffix annotates a YYYY-MM-DD date with " overdue" / " today" / " in Nd"
// relative to today, or "" if the date is unparseable.
func dueSuffix(due string) string {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(due), time.Local)
	if err != nil {
		return ""
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	days := int(t.Sub(today).Hours() / 24)
	switch {
	case days < 0:
		return ", overdue"
	case days == 0:
		return ", today"
	case days == 1:
		return ", tomorrow"
	default:
		return fmt.Sprintf(", in %dd", days)
	}
}

// parseIssueNumber pulls the trailing number out of a `gh issue create` URL
// (…/issues/NNN).
func parseIssueNumber(url string) int {
	parts := strings.Split(strings.TrimRight(url, "/"), "/")
	if len(parts) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(parts[len(parts)-1])
	return n
}

// progressBar renders a [####......] bar of the given width from done/total.
func progressBar(done, total, width int) string {
	if total <= 0 {
		return "[" + strings.Repeat("·", width) + "]"
	}
	filled := done * width / total
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return "[" + strings.Repeat("#", filled) + strings.Repeat("·", width-filled) + "]"
}
