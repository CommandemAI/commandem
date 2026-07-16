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

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
)

// roadmapDocInfo is the project's ROADMAP.md surfaced READ-ONLY alongside the
// structured [[phase]] entries -- the "bridge both" so a markdown roadmap edit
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
// in-repo polaris.toml (added via `commandem add`, e.g. HearthSim) still point the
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

// cmdRoadmap lists/edits a project's roadmap phases (stored as a managed
// [[phase]] block in its in-repo polaris.toml) and, with --suggest, asks an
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
		// No in-repo polaris.toml. If the project has a ROADMAP.md, still surface
		// it (the read-only "bridge both" companion) for --json rather than
		// erroring -- so a markdown roadmap with no structured phases still shows.
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			if doc := findRoadmapDoc(wd, roadmapDocOverride(wd)); doc != nil {
				return emitJSON(map[string]any{"project": p.Name, "phases": []registry.Phase{}, "doc": doc})
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: %v (a roadmap needs a commandem.toml -- run `commandem init` in the project)\n", err)
		return 1
	}
	phases := cfg.Phases
	milestones := cfg.Milestones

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
	yes, _ := cmd.Flags().GetBool("yes")
	why, _ := cmd.Flags().GetString("why")
	supports, _ := cmd.Flags().GetString("supports")

	// GitHub issue interop: promote a phase to an issue, or pull linked issue
	// state back onto the phases. Both are terminal (they write via WritePhases,
	// which preserves the thesis + milestones).
	if promoteIdx > 0 {
		return promotePhaseToIssue(wd, cfg.Name, phases, promoteIdx, yes)
	}
	if pull {
		return pullPhaseIssues(wd, cfg.Name, phases)
	}

	mutated := false

	// Milestone authoring (independent of the phase edits below).
	if mt, _ := cmd.Flags().GetString("add-milestone"); strings.TrimSpace(mt) != "" {
		due, _ := cmd.Flags().GetString("due")
		milestones = append(milestones, registry.Milestone{
			Title:  strings.TrimSpace(mt),
			Why:    strings.TrimSpace(why),
			Status: normStatus(status, "next"),
			Due:    due,
		})
		mutated = true
	}
	if mi, _ := cmd.Flags().GetInt("set-milestone"); mi > 0 {
		i := mi - 1
		if i >= len(milestones) {
			fmt.Fprintf(os.Stderr, "commandem: no milestone %d (have %d).\n", mi, len(milestones))
			return 1
		}
		if cmd.Flags().Changed("milestone-title") {
			nt, _ := cmd.Flags().GetString("milestone-title")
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
		mutated = true
	}
	if mi, _ := cmd.Flags().GetInt("rm-milestone"); mi > 0 {
		i := mi - 1
		if i >= len(milestones) {
			fmt.Fprintf(os.Stderr, "commandem: no milestone %d (have %d).\n", mi, len(milestones))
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
		phases = append(phases, ph)
		mutated = true
	case setIdx > 0:
		i := setIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: no phase %d (have %d).\n", setIdx, len(phases))
			return 1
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
				fmt.Fprintf(os.Stderr, "commandem: phase %d has no task %d (have %d).\n", setIdx, tIdx, len(phases[i].Tasks))
				return 1
			}
			phases[i].Tasks[tIdx-1].Done = !phases[i].Tasks[tIdx-1].Done
		}
		// --cycle-task M advances task M through pending -> done -> ask -> skip
		// (the app's checkbox click); --task-state "M=state" sets it explicitly.
		if cIdx, _ := cmd.Flags().GetInt("cycle-task"); cIdx > 0 {
			if cIdx > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: phase %d has no task %d (have %d).\n", setIdx, cIdx, len(phases[i].Tasks))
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
		if rmTask, _ := cmd.Flags().GetInt("rm-task"); rmTask > 0 {
			if rmTask > len(phases[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: phase %d has no task %d.\n", setIdx, rmTask)
				return 1
			}
			phases[i].Tasks = append(phases[i].Tasks[:rmTask-1], phases[i].Tasks[rmTask:]...)
		}
		mutated = true
	case rmIdx > 0:
		i := rmIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: no phase %d.\n", rmIdx)
			return 1
		}
		phases = append(phases[:i], phases[i+1:]...)
		mutated = true
	case moveIdx > 0 && toIdx > 0:
		from, to := moveIdx-1, toIdx-1
		if from >= len(phases) || to >= len(phases) {
			fmt.Fprintf(os.Stderr, "commandem: move out of range (have %d phases).\n", len(phases))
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

	if suggest {
		return suggestRoadmap(cfg, road, model)
	}
	if jsonOut {
		// Emit empty ARRAYS, never null, so a bare project (that still has a
		// ROADMAP.md doc) decodes cleanly Swift-side instead of failing.
		ph := phases
		if ph == nil {
			ph = []registry.Phase{}
		}
		ms := milestoneViews(milestones, phases)
		out := map[string]any{
			"project":    cfg.Name,
			"milestones": ms,
			"phases":     ph,
			"next":       roadmapNextAction(road),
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

	renderRoadmapText(cfg.Name, road)
	return 0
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
	PhasesDone  int `json:"phases_done"`
	PhasesTotal int `json:"phases_total"`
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
		return "Define the goals this roadmap is working toward (roadmap --add-milestone \"...\")."
	}
	m := activeMilestone(r.Milestones)
	if m == nil {
		return "Every milestone is done. Decide the next goal, or archive the roadmap."
	}
	supporting := phasesFor(m.Title, r.Phases)
	if len(supporting) == 0 {
		return fmt.Sprintf("Milestone %q has no phases -- add one that moves it (roadmap --add \"...\" --supports %q --status now).", m.Title, m.Title)
	}
	if p := firstWithStatus(supporting, "now"); p != nil {
		return fmt.Sprintf("Finish %q (supports %q).", p.Title, m.Title)
	}
	if p := firstWithStatus(supporting, "next"); p != nil {
		return fmt.Sprintf("Start %q (supports %q).", p.Title, m.Title)
	}
	return fmt.Sprintf("All phases for %q are done -- mark the milestone done, or add the remaining work.", m.Title)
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
		fmt.Printf("%s: no roadmap yet. Start with a goal and a phase:\n"+
			"  commandem roadmap %q --add-milestone \"first goal\" --status now\n"+
			"  commandem roadmap %q --add \"first phase\" --status now --supports \"first goal\"\n", name, name, name)
		return
	}
	fmt.Printf("Roadmap for %s\n", name)

	if len(r.Milestones) > 0 {
		fmt.Printf("\nMilestones:\n")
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
			fmt.Printf("\nPhases:\n")
		} else {
			fmt.Printf("\nUnaligned phases (not supporting any milestone):\n")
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
		sb.WriteString("Milestones/goals (status = done|now|next|later; every phase should serve one):\n")
		for _, m := range road.Milestones {
			d, tot := milestoneProgress(m.Title, phases)
			sb.WriteString(fmt.Sprintf("- [%s] %s (%d/%d phases done)", m.Status, m.Title, d, tot))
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
		sb.WriteString("Roadmap phases (status = done|now|next|later; -> names the milestone it supports):\n")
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
		sb.WriteString("No roadmap phases defined yet.\n")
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
		"Reason FROM THE GOALS DOWN: which milestone most needs to move, and the specific phase(s) that " +
		"advance it. Be OPINIONATED: finishing the active milestone's 'now' work, the highest-value 'next' " +
		"phase, any UNALIGNED phase that should be tied to a goal or dropped, and the biggest " +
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

// rollupRow is one project's roadmap state in the cross-project rollup.
type rollupRow struct {
	Project string `json:"project"`
	Now     string `json:"now,omitempty"`
	Done    int    `json:"phases_done"`
	Total   int    `json:"phases_total"`
}

// roadmapRollup renders a cross-project view of every registered project's
// roadmap -- the command-center answer to "what's in flight everywhere": each
// project's current "now" phase + done/total progress, projects with active work
// first. `commandem roadmap` with no project pattern.
// computeRoadmapRollup gathers every registered project's roadmap state, sorted
// active-first then least-complete then name. Shared by the CLI rollup and the
// web /api/roadmap endpoint so they never diverge.
func computeRoadmapRollup() (rows []rollupRow, done, total, active int) {
	configs, err := registry.Load()
	if err != nil {
		return nil, 0, 0, 0
	}
	for _, c := range configs {
		now, d, t := roadmapProgress(c.WorkingDir)
		if t == 0 {
			continue // no roadmap in this project
		}
		rows = append(rows, rollupRow{Project: c.Name, Now: now, Done: d, Total: t})
		done += d
		total += t
		if now != "" {
			active++
		}
	}
	// Active (has a "now" phase) first, then least-complete first (most work
	// remaining = most in flight), then name.
	sort.Slice(rows, func(i, j int) bool {
		ai, aj := rows[i].Now != "", rows[j].Now != ""
		if ai != aj {
			return ai
		}
		fi := float64(rows[i].Done) / float64(rows[i].Total)
		fj := float64(rows[j].Done) / float64(rows[j].Total)
		if fi != fj {
			return fi < fj
		}
		return rows[i].Project < rows[j].Project
	})
	return rows, done, total, active
}

func roadmapRollup(jsonOut bool) int {
	rows, totalDone, totalPhases, active := computeRoadmapRollup()

	if jsonOut {
		return emitJSON(map[string]any{
			"projects":     rows,
			"active":       active,
			"phases_done":  totalDone,
			"phases_total": totalPhases,
		})
	}

	if len(rows) == 0 {
		fmt.Println("No project roadmaps yet. Add phases with `commandem roadmap <project> --add \"...\"`.")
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
	fmt.Printf("\n%d project(s) with active work; %d/%d phases done overall.\n", active, totalDone, totalPhases)
	return 0
}

// roadmapCard is one phase of one project as a kanban card.
type roadmapCard struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Index      int    `json:"index"` // 1-based, so a drag maps to `roadmap <p> --set N`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	Issue      int    `json:"issue,omitempty"` // linked GitHub issue (0 = none)
	TasksDone  int    `json:"tasks_done,omitempty"`
	TasksTotal int    `json:"tasks_total,omitempty"`
	Due        string `json:"due,omitempty"` // target date (YYYY-MM-DD)
}

// computeRoadmapBoard returns every phase across every registered project as a
// flat card list; the app/web groups them into columns by Status. The 1-based
// Index lets a drag write back straight through `roadmap <project> --set N`.
func computeRoadmapBoard() []roadmapCard {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	var cards []roadmapCard
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue
		}
		for i, ph := range cfg.Phases {
			done := 0
			for _, t := range ph.Tasks {
				if t.Done {
					done++
				}
			}
			cards = append(cards, roadmapCard{
				Project: c.Name, WorkingDir: c.WorkingDir,
				Index: i + 1, Title: ph.Title, Status: ph.Status, Note: ph.Note, Issue: ph.Issue,
				TasksDone: done, TasksTotal: len(ph.Tasks), Due: ph.Due,
			})
		}
	}
	return cards
}

// roadmapBoardOutput prints the board -- JSON for the app/web, or a
// status-grouped text view for the terminal.
func roadmapBoardOutput(jsonOut bool) int {
	cards := computeRoadmapBoard()
	if jsonOut {
		if cards == nil {
			cards = []roadmapCard{}
		}
		return emitJSON(map[string]any{"cards": cards})
	}
	if len(cards) == 0 {
		fmt.Println("No project roadmaps yet. Add phases with `commandem roadmap <project> --add \"...\"`.")
		return 0
	}
	for _, st := range registry.PhaseStatuses {
		var col []roadmapCard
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
		fmt.Fprintf(os.Stderr, "commandem: no phase %d (have %d).\n", idx, len(phases))
		return 1
	}
	ph := phases[i]
	if ph.Issue > 0 {
		fmt.Printf("Phase %d is already linked to issue #%d.\n", idx, ph.Issue)
		return 0
	}
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}
	if !yes {
		fmt.Printf("Create a GitHub issue from phase %d %q in %s? [y/N] ", idx, ph.Title, project)
		if !confirmYes() {
			fmt.Println("Not created.")
			return 0
		}
	}
	body := strings.TrimSpace(ph.Note)
	if body == "" {
		body = "(no description)"
	}
	body += fmt.Sprintf("\n\n---\nPolaris roadmap phase (status: %s).", ph.Status)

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
	if err := registry.WritePhases(workingDir, phases); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: link write: %v\n", err)
		return 1
	}
	fmt.Printf("Linked phase %d to issue #%d: %s\n", idx, num, url)
	return 0
}

// pullPhaseIssues reflects each linked issue's state back onto the phases: a
// CLOSED issue moves its phase to done (the round-trip that keeps the local
// board honest with the shared tracker).
func pullPhaseIssues(workingDir, project string, phases []registry.Phase) int {
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	changed := 0
	for i := range phases {
		if phases[i].Issue <= 0 {
			continue
		}
		if ghIssueState(ctx, workingDir, phases[i].Issue) == "CLOSED" && phases[i].Status != "done" {
			fmt.Printf("  phase %d %q -> done (issue #%d closed)\n", i+1, phases[i].Title, phases[i].Issue)
			phases[i].Status = "done"
			changed++
		}
	}
	if changed == 0 {
		fmt.Println("No linked issues closed since the last pull.")
		return 0
	}
	if err := registry.WritePhases(workingDir, phases); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Updated %d phase(s) from GitHub.\n", changed)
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

// ghIssueState returns the uppercased state (OPEN|CLOSED) of an issue, or "" on
// error.
func ghIssueState(ctx context.Context, workingDir string, number int) string {
	c := exec.CommandContext(ctx, "gh", "issue", "view", strconv.Itoa(number), "--json", "state", "-q", ".state")
	c.Dir = workingDir
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(string(out)))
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
