package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/ownerask/stepnote"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// roadmapDocInfo is the project's ROADMAP.md surfaced READ-ONLY alongside the
// structured [[mission]] entries -- the "bridge both" so a markdown roadmap edit
// shows in the app without touching (or being clobbered by) the missions.
type roadmapDocInfo struct {
	Path    string `json:"path"`    // path relative to the working dir
	Content string `json:"content"` // markdown (capped)
}

const taskIDMigrationSchemaVersion = 1

type taskIDMigrationResponse struct {
	SchemaVersion int                           `json:"schema_version"`
	Action        string                        `json:"action"`
	Project       string                        `json:"project"`
	Report        registry.TaskIDBackfillReport `json:"report"`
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
// in-repo commandem.toml (added via `commandem add`, e.g. GameSim) still point the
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
// LLM for the next steps given the missions + engineering health. Edits are
// 1-indexed and write back via registry.WriteMissions (managed block; the rest of
// the manifest is preserved).
func cmdRoadmap(cmd *cobra.Command, args []string) int {
	campaignTitle, _ := cmd.Flags().GetString("add-campaign")
	if strings.TrimSpace(campaignTitle) == "" {
		campaignTitle, _ = cmd.Flags().GetString("add-milestone")
	}
	campaignTitle = strings.TrimSpace(campaignTitle)
	mi, _ := cmd.Flags().GetInt("set-campaign")
	if mi == 0 {
		mi, _ = cmd.Flags().GetInt("set-milestone")
	}
	theater, _ := cmd.Flags().GetString("theater")
	theater = strings.TrimSpace(theater)
	if cmd.Flags().Changed("theater") && (len(args) != 1 || (campaignTitle == "" && mi <= 0)) {
		fmt.Fprintln(os.Stderr, "commandem: --theater requires a project and --add-campaign or --set-campaign.")
		return 2
	}
	var dueEdit *calendarDueEdit
	if calendarDueRequested(cmd) {
		edit, err := parseCalendarDueEdit(cmd, args)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		dueEdit = &edit
	} else {
		if len(args) >= 1 && args[0] == "repair" {
			return cmdRoadmapRepair(cmd, args[1:])
		}
		if len(args) >= 1 && (args[0] == "migrate" || args[0] == "unsplit") {
			return cmdRoadmapLayout(cmd, args)
		}
		if len(args) >= 1 && args[0] == "migrate-store" {
			return cmdRoadmapMigrateStore(cmd, args[1:])
		}
		if len(args) >= 1 && args[0] == "store-path" {
			return cmdRoadmapStorePath(args[1:])
		}
		if len(args) >= 1 && args[0] == "resolve" {
			return cmdRoadmapResolve(cmd, args[1:])
		}
		if len(args) >= 1 && args[0] == "port" {
			return cmdRoadmapPort(cmd, args[1:])
		}
		// Scheduled polling + the field-level-merge conflict surface run BEFORE the
		// single-project path (several are fleet-wide).
		if code, handled := roadmapPollDispatch(cmd, args); handled {
			return code
		}
	}
	if len(args) == 0 {
		jsonOut, _ := cmd.Flags().GetBool("json")
		includeWorkbenches, _ := cmd.Flags().GetBool("include-workbenches")
		partialOK, _ := cmd.Flags().GetBool("partial-ok")
		// --board: every mission across every project as kanban cards (the data
		// behind the app/web roadmap board). Otherwise the cross-project rollup.
		if board, _ := cmd.Flags().GetBool("board"); board {
			return roadmapBoardOutputWithOptions(jsonOut, includeWorkbenches, partialOK)
		}
		return roadmapRollupWithOptions(jsonOut, includeWorkbenches, partialOK)
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	wd := p.WorkingDir
	// A roadmap edit is a read-modify-write over one committed TOML document.
	// Atomic rename prevents torn bytes but not two processes loading the same
	// old snapshot and then replacing each other's changes. Hold one per-manifest
	// lock from BEFORE the load below through the final write/response.
	var releaseRoadmap func()
	if roadmapMutationRequested(cmd) {
		primary, _ := cmd.Flags().GetBool("primary")
		// A configured roadmap store sits outside every worktree and is shared
		// by all of them, so the cross-worktree guard has nothing to protect:
		// every lane writes the one store, serialized by the store lock.
		if !registry.RoadmapStoreActive(wd) {
			if code := guardWriteTarget(wd, p.Name, primary); code != 0 {
				return code
			}
		}
		release, err := registry.LockRoadmap(wd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: lock roadmap: %v\n", err)
			return 1
		}
		releaseRoadmap = release
		defer func() {
			if releaseRoadmap != nil {
				releaseRoadmap()
			}
		}()
		// Name the trailer each written Mission file needs, so the commit
		// passes the commit-msg and pre-push Mission rules the first time.
		missionsBefore := registry.SnapshotMissionFiles(wd)
		defer func() {
			after := registry.SnapshotMissionFiles(wd)
			changed := registry.ChangedMissionIDs(missionsBefore, after)
			for _, line := range registry.MissionTrailerHints(changed) {
				fmt.Fprintln(os.Stderr, line)
			}
			// Release the roadmap lock BEFORE the store commit: the store's own
			// hooks run in it and must not wait on a lock this process holds.
			if releaseRoadmap != nil {
				releaseRoadmap()
				releaseRoadmap = nil
			}
			// Any file change (Mission, Campaign or marker) is committed; the
			// commit is a no-op when nothing changed. A failed store commit
			// never fails the verb; it is disclosed.
			if _, err := registry.AutoCommitRoadmapStore(wd, "update roadmap", changed); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: roadmap store auto-commit failed (the write itself succeeded): %v\n", err)
			}
		}()
	}
	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		// No in-repo commandem.toml. If the project has a ROADMAP.md, still surface
		// it (the read-only "bridge both" companion) for --json rather than
		// erroring -- so a markdown roadmap with no structured missions still shows.
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			doc := findRoadmapDoc(wd, roadmapDocOverride(wd))
			if !errors.Is(err, os.ErrNotExist) {
				out := map[string]any{"project": p.Name, "missions": []registry.Mission{}}
				if doc != nil {
					out["doc"] = doc
				}
				return emitRoadmapReadResult(out, map[string]string{p.Name: err.Error()}, false)
			}
			if doc != nil {
				return emitJSON(map[string]any{"project": p.Name, "missions": []registry.Mission{}, "doc": doc})
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: %v (a roadmap needs a commandem.toml -- run `commandem init` in the project)\n", err)
		return 1
	}
	if cfg.RoadmapErr != nil {
		if releaseRoadmap != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot edit a partial roadmap: %v\n", cfg.RoadmapErr)
			return 1
		}
		if jsonOut, _ := cmd.Flags().GetBool("json"); !jsonOut {
			fmt.Fprintf(os.Stderr, "commandem: roadmap is partial: %v\n", cfg.RoadmapErr)
		}
	}
	// Calendar edits target local data under the same transaction as ordinary
	// roadmap edits, before layering any read-only group roadmap.
	if dueEdit != nil {
		return writeCalendarDue(cmd, wd, p.Name, cfg.RoadmapValue(), *dueEdit)
	}
	missions := cfg.Missions
	campaigns := cfg.Campaigns

	// Group-shared roadmap (LAYERED): if this project shares a group's
	// roadmap_source, the source's missions are the shared BASE. Reads MERGE the
	// base beneath this project's own (local) missions; WRITES stay on this
	// project's manifest, so a member adds its own missions without touching the
	// shared base -- edit that on the source project directly. Base is loaded
	// read-only here; the merge happens just before rendering.
	var sharedBaseMissions []registry.Mission
	var sharedBaseCampaigns []registry.Campaign
	sharedSource := ""
	sharedWorkingDir := ""
	if src, shared, serr := registry.RoadmapSourceFor(p.Name); serr == nil && shared {
		if sp, _ := resolveProject(src); sp != nil {
			if scfg, e := registry.LoadManifest(sp.WorkingDir); e == nil {
				sharedSource = sp.Name
				sharedBaseMissions = scfg.Missions
				sharedBaseCampaigns = scfg.Campaigns
				sharedWorkingDir = sp.WorkingDir
			}
		}
	}

	jsonOut, _ := cmd.Flags().GetBool("json")
	addTitle, _ := cmd.Flags().GetString("add")
	setIdx, _ := cmd.Flags().GetInt("set")
	if want, _ := cmd.Flags().GetString("expect-id"); want != "" && setIdx <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: --expect-id only guards --set N; it was given without --set, so nothing was edited.")
		return 2
	}
	rmIdx, _ := cmd.Flags().GetInt("rm")
	moveIdx, _ := cmd.Flags().GetInt("move")
	toIdx := 0
	if toRaw, _ := cmd.Flags().GetString("to"); toRaw != "" {
		n, convErr := strconv.Atoi(strings.TrimSpace(toRaw))
		if convErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: --to %q is not a position number (--to takes a directory only with migrate-store).\n", toRaw)
			return 2
		}
		toIdx = n
	}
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
	migrateTaskIDs, _ := cmd.Flags().GetBool("migrate-task-ids")
	applyMigration, _ := cmd.Flags().GetBool("apply")
	if applyMigration && !migrateTaskIDs {
		fmt.Fprintln(os.Stderr, "commandem: --apply requires --migrate-task-ids")
		return 2
	}
	if migrateTaskIDs {
		if strings.TrimSpace(args[0]) != p.Name {
			fmt.Fprintf(os.Stderr, "commandem: --migrate-task-ids requires the exact project name %q, not a fuzzy pattern\n", p.Name)
			return 2
		}
		if roadmapOrdinaryMutationRequested(cmd) {
			fmt.Fprintln(os.Stderr, "commandem: --migrate-task-ids cannot be combined with another roadmap mutation")
			return 2
		}
		planned := append([]registry.Mission(nil), missions...)
		for i := range planned {
			planned[i].Tasks = append([]registry.MissionTask(nil), missions[i].Tasks...)
		}
		report, err := registry.BackfillTaskIDs(planned)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: task-id migration: %v\n", err)
			return 1
		}
		action := "preview"
		if applyMigration {
			if report.TaskCount > 0 {
				if err := registry.WriteRoadmap(wd, registry.Roadmap{Campaigns: campaigns, Missions: planned}); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: task-id migration: %v\n", err)
					return 1
				}
			}
			action = "apply"
		}
		response := taskIDMigrationResponse{SchemaVersion: taskIDMigrationSchemaVersion, Action: action, Project: cfg.Name, Report: report}
		if jsonOut {
			return emitJSON(response)
		}
		printTaskIDMigration(response)
		return 0
	}

	// GitHub issue interop: promote a mission to an issue, sync app-side edits
	// through to the linked issues (app wins), or pull GitHub-side state back.
	// All terminal (they write via WriteMissions, which preserves campaigns).
	if promoteIdx > 0 {
		return promoteMissionToIssue(wd, cfg.Name, missions, promoteIdx, yes)
	}
	if pull {
		if releaseRoadmap != nil {
			releaseRoadmap()
			releaseRoadmap = nil
		}
		return runRoadmapSync(wd, cfg.Name, roadmapSyncPullOnly)
	}
	if syncNow {
		if releaseRoadmap != nil {
			releaseRoadmap()
			releaseRoadmap = nil
		}
		return runRoadmapSync(wd, cfg.Name, roadmapSyncFull)
	}

	// Pin / unpin: owner VIEW STATE, not a manifest edit (docs/design-
	// roadmap-pin-sort.md). Handled here, before the manifest-mutation
	// switch below, and deliberately excluded from
	// roadmapOrdinaryMutationRequested -- a pin never touches
	// commandem.toml, so it never needs registry.LockRoadmap or the
	// cross-worktree guardWriteTarget check either.
	pinIdx, _ := cmd.Flags().GetInt("pin")
	unpinIdx, _ := cmd.Flags().GetInt("unpin")
	pinCampaignIdx, _ := cmd.Flags().GetInt("pin-campaign")
	unpinCampaignIdx, _ := cmd.Flags().GetInt("unpin-campaign")
	if pinIdx > 0 || unpinIdx > 0 || pinCampaignIdx > 0 || unpinCampaignIdx > 0 {
		jsonOut, _ := cmd.Flags().GetBool("json")
		return cmdRoadmapPin(cfg.Name, missions, campaigns, pinIdx, unpinIdx, pinCampaignIdx, unpinCampaignIdx, jsonOut)
	}

	design, _ := cmd.Flags().GetString("design")
	approveDesign, _ := cmd.Flags().GetBool("approve-design")
	force, _ := cmd.Flags().GetBool("force")
	// --due is a calendar date on a Mission (--add/--set) or a Campaign
	// (--add-campaign/--set-campaign). The Timeline's deadline states read
	// it as a day, so a value that is not one is refused before any write
	// (Mission m-3dcd3ddc). Empty clears it.
	if cmd.Flags().Changed("due") {
		raw, _ := cmd.Flags().GetString("due")
		if raw = strings.TrimSpace(raw); raw != "" {
			if _, err := time.Parse("2006-01-02", raw); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: --due wants YYYY-MM-DD or an empty value to clear (got %q).\n", raw)
				return 2
			}
		}
		_ = cmd.Flags().Set("due", raw)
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
		if err != nil || n < 1 || n > len(missions) {
			return failDesign(fmt.Errorf("--design wants a Mission number, or a path with --set N/--set-campaign N"))
		}
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			info, err := roadmap.DesignInfoWithBody(wd, "mission", missions[n-1].Design, n)
			if err != nil && info.DesignResolved == "" {
				return failDesign(err)
			}
			return emitJSON(map[string]any{"mission": n, "design": info})
		}
		d, err := roadmap.ReadDesign(wd, missions[n-1].Design, n)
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
	legacyRefCount := 0
	if rmIdx > 0 || moveIdx > 0 {
		findings, err := legacyMissionRefsForProject(registry.ProjectConfig{Name: p.Name, WorkingDir: p.WorkingDir})
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: check legacy Mission references: %v\n", err)
			return 1
		}
		legacyRefCount = len(findings)
		if legacyRefCount > 0 && !force {
			fmt.Fprintf(os.Stderr, "commandem: refusing to renumber Missions while %d persisted reference(s) still use Project#N. Run `commandem doctor --missions`, then `commandem doctor --missions --apply`; use --force only to accept retargeting risk.\n", legacyRefCount)
			return 1
		}
	}

	// Campaign authoring (independent of the mission edits below).
	if campaignTitle != "" {
		due, _ := cmd.Flags().GetString("due")
		campaigns = append(campaigns, registry.Campaign{
			Title:   campaignTitle,
			Why:     strings.TrimSpace(why),
			Status:  normStatus(status, "next"),
			Due:     due,
			Theater: theater,
		})
		i := len(campaigns) - 1
		if preference != "off" {
			link, err := roadmap.ScaffoldDesign(wd, "campaign", i+1, campaigns[i].Title)
			if err != nil {
				return failDesign(err)
			}
			campaigns[i].Design = link
		}
		mutated = true
	}
	if mi > 0 {
		i := mi - 1
		if i >= len(campaigns) {
			fmt.Fprintf(os.Stderr, "commandem: no Campaign %d (have %d).\n", mi, len(campaigns))
			return 1
		}
		if cmd.Flags().Changed("design") {
			campaigns[i].Design = design
		}
		if approveDesign {
			if err := roadmap.ApproveDesignKind(wd, "campaign", campaigns[i].Design, mi); err != nil {
				return failDesign(err)
			}
		}
		if cmd.Flags().Changed("campaign-title") || cmd.Flags().Changed("milestone-title") {
			nt, _ := cmd.Flags().GetString("campaign-title")
			if strings.TrimSpace(nt) == "" {
				nt, _ = cmd.Flags().GetString("milestone-title")
			}
			if nt = strings.TrimSpace(nt); nt != "" {
				old := campaigns[i].Title
				campaigns[i].Title = nt
				// Re-point supporting missions so the link survives the rename.
				for j := range missions {
					if missions[j].Campaign == old {
						missions[j].Campaign = nt
					}
				}
			}
		}
		if cmd.Flags().Changed("why") {
			campaigns[i].Why = strings.TrimSpace(why)
		}
		if cmd.Flags().Changed("theater") {
			campaigns[i].Theater = theater
		}
		if cmd.Flags().Changed("status") {
			campaigns[i].Status = normStatus(status, campaigns[i].Status)
		}
		if cmd.Flags().Changed("due") {
			due, _ := cmd.Flags().GetString("due")
			campaigns[i].Due = due
		}
		// Comment thread on this campaign, mirroring the mission thread (owner:
		// "where are comments for campaigns"). Works on a DONE campaign too,
		// which is the point: a goal's record of how it evolved outlives it.
		if addC, _ := cmd.Flags().GetString("add-comment"); addC != "" {
			campaigns[i].Comments = append(campaigns[i].Comments, registry.CampaignComment{
				Text: addC, At: time.Now().UTC().Format(time.RFC3339)})
		}
		if rmC, _ := cmd.Flags().GetInt("rm-comment"); rmC > 0 {
			if rmC > len(campaigns[i].Comments) {
				fmt.Fprintf(os.Stderr, "commandem: Campaign %d has no comment %d.\n", mi, rmC)
				return 1
			}
			campaigns[i].Comments = append(campaigns[i].Comments[:rmC-1],
				campaigns[i].Comments[rmC:]...)
		}
		mutated = true
	}
	rmCampaign, _ := cmd.Flags().GetInt("rm-campaign")
	if rmCampaign == 0 {
		rmCampaign, _ = cmd.Flags().GetInt("rm-milestone")
	}
	if mi := rmCampaign; mi > 0 {
		i := mi - 1
		if i >= len(campaigns) {
			fmt.Fprintf(os.Stderr, "commandem: no Campaign %d (have %d).\n", mi, len(campaigns))
			return 1
		}
		gone := campaigns[i].Title
		campaigns = append(campaigns[:i], campaigns[i+1:]...)
		for j := range missions { // orphan, don't delete, the supporting missions
			if missions[j].Campaign == gone {
				missions[j].Campaign = ""
			}
		}
		mutated = true
	}

	// Mission edits (exclusive: add XOR set XOR rm XOR move).
	switch {
	case addTitle != "":
		due, _ := cmd.Flags().GetString("due")
		mission := registry.Mission{Title: addTitle, Status: normStatus(status, "next"), Note: note, Due: due}
		if err := applyMissionPlanningFlags(cmd, &mission); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: planning fields: %v\n", err)
			return 2
		}
		if cmd.Flags().Changed("supports") {
			mission.Campaign = resolveCampaignRef(supports, campaigns)
		}
		mission.Design = design
		if preference != "off" && mission.Design == "" {
			link, err := roadmap.ScaffoldDesign(wd, "mission", len(missions)+1, mission.Title)
			if err != nil {
				return failDesign(err)
			}
			mission.Design = link
		}
		if preference == "approve" && mission.Status == "now" {
			if err := roadmap.GateDesign(wd, &mission, len(missions)+1, force); err != nil {
				return failDesign(err)
			}
		}
		missions = append(missions, mission)
		mutated = true
	case setIdx > 0:
		i := setIdx - 1
		if i >= len(missions) {
			fmt.Fprintf(os.Stderr, "commandem: no Mission %d (have %d).\n", setIdx, len(missions))
			return 1
		}
		// --expect-id guards a positional --set against a Mission list that
		// was added to or reordered since the caller read the index.
		if want, _ := cmd.Flags().GetString("expect-id"); want != "" && missions[i].Id != want {
			fmt.Fprintf(os.Stderr, "commandem: Mission %d is %q, not %q: the roadmap changed since the index was read. Nothing was edited.\n", setIdx, missions[i].Id, want)
			return 1
		}
		if cmd.Flags().Changed("design") {
			missions[i].Design = design
		}
		if approveDesign {
			if err := roadmap.ApproveDesign(wd, missions[i].Design, setIdx); err != nil {
				return failDesign(err)
			}
		}
		if preference == "approve" && cmd.Flags().Changed("status") && normStatus(status, "") == "now" {
			if err := roadmap.GateDesign(wd, &missions[i], setIdx, force); err != nil {
				return failDesign(err)
			}
		}
		if cmd.Flags().Changed("status") {
			missions[i].Status = normStatus(status, missions[i].Status)
		}
		if cmd.Flags().Changed("title") && title != "" {
			missions[i].Title = title
		}
		if cmd.Flags().Changed("note") {
			missions[i].Note = note
		}
		if cmd.Flags().Changed("due") {
			due, _ := cmd.Flags().GetString("due")
			missions[i].Due = due
		}
		if cmd.Flags().Changed("supports") {
			missions[i].Campaign = resolveCampaignRef(supports, campaigns)
		}
		if err := applyMissionPlanningFlags(cmd, &missions[i]); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: planning fields: %v\n", err)
			return 2
		}
		// Task sub-items on this mission.
		newTaskIdx := -1 // index of the task --add-task just appended
		if addTask, _ := cmd.Flags().GetString("add-task"); addTask != "" {
			nt := registry.MissionTask{Title: addTask}
			nt.Note, _ = cmd.Flags().GetString("task-note")
			missions[i].Tasks = append(missions[i].Tasks, nt)
			newTaskIdx = len(missions[i].Tasks) - 1
		}
		// --task-note "M=text" (with --set, no --add-task) replaces the note on
		// existing task M, so a malformed owner step can be repaired in place.
		editedNote := false
		if raw, _ := cmd.Flags().GetString("task-note"); newTaskIdx < 0 && raw != "" {
			mIdx, text, ok := parseTaskNote(raw)
			if !ok || mIdx < 1 || mIdx > len(missions[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: --task-note without --add-task wants \"M=text\", M in 1..%d.\n", len(missions[i].Tasks))
				return 2
			}
			if _, err := stepnote.Parse(text); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: --task-note: %v\n", err)
				return 2
			}
			missions[i].Tasks[mIdx-1].Note = text
			editedNote = true
		}
		if ownerStepFlagsGiven(cmd, editedNote) && newTaskIdx < 0 {
			fmt.Fprintln(os.Stderr, "commandem: --from-chat, --anchor and --step-kind describe a new task; pass them with --add-task (--task-note alone takes \"M=text\").")
			return 2
		}
		if sk, _ := cmd.Flags().GetString("step-kind"); sk != "" {
			if k := strings.ToLower(strings.TrimSpace(sk)); k != rules.StepKindDecision && k != rules.StepKindTask {
				fmt.Fprintln(os.Stderr, "commandem: --step-kind wants decision or task.")
				return 2
			}
			if ts, _ := cmd.Flags().GetString("task-state"); ts == "" || strings.ToLower(strings.TrimSpace(ts)) != registry.TaskStateAsk {
				fmt.Fprintln(os.Stderr, "commandem: --step-kind describes an owner step; pass --task-state ask with it.")
				return 2
			}
		}
		if tIdx, _ := cmd.Flags().GetInt("toggle-task"); tIdx > 0 {
			if tIdx > len(missions[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d (have %d).\n", setIdx, tIdx, len(missions[i].Tasks))
				return 1
			}
			if code := refuseUnattendedStepCompletion(&missions[i].Tasks[tIdx-1], registry.TaskStateDone); code != 0 {
				return code
			}
			missions[i].Tasks[tIdx-1].Done = !missions[i].Tasks[tIdx-1].Done
		}
		// --cycle-task M advances task M through pending -> done -> ask -> skip
		// (the app's checkbox click); --task-state "M=state" sets it explicitly.
		if cIdx, _ := cmd.Flags().GetInt("cycle-task"); cIdx > 0 {
			if cIdx > len(missions[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d (have %d).\n", setIdx, cIdx, len(missions[i].Tasks))
				return 1
			}
			t := &missions[i].Tasks[cIdx-1]
			next := registry.NextTaskState(t.TaskState())
			if code := refuseUnattendedStepCompletion(t, next); code != 0 {
				return code
			}
			if code := validateOwnerStep(t.Note, next, t.StepKind, setIdx, cIdx, p.Name); code != 0 {
				return code
			}
			registry.SetTaskState(t, next)
		}
		if ts, _ := cmd.Flags().GetString("task-state"); ts != "" && newTaskIdx >= 0 && !strings.Contains(ts, "=") {
			// With --add-task a bare state applies to the new task:
			// `--add-task "Create the record" --task-state ask`.
			state := strings.ToLower(strings.TrimSpace(ts))
			if _, _, ok := parseTaskState("1=" + state); !ok {
				fmt.Fprintln(os.Stderr, "commandem: --task-state wants a state (pending|done|ask|skip) or \"M=state\".")
				return 2
			}
			t := &missions[i].Tasks[newTaskIdx]
			sk, _ := cmd.Flags().GetString("step-kind")
			if code := validateOwnerStep(t.Note, state, sk, setIdx, 0, p.Name); code != 0 {
				return code
			}
			registry.SetTaskState(t, state)
			if state == registry.TaskStateAsk {
				t.Asked = time.Now().UTC().Format(time.RFC3339)
				chat, _ := cmd.Flags().GetString("from-chat")
				if chat == "" {
					chat = ownerStepFromChatEnv()
				}
				t.ChatSession = chat
				if chat != "" {
					// Keep the session id too: the address changes on relaunch,
					// the session does not.
					_, t.ChatSessionID = ownerask.LookupSession(chat)
				}
				if sk, _ := cmd.Flags().GetString("step-kind"); sk != "" {
					t.StepKind = strings.ToLower(strings.TrimSpace(sk))
				}
				rawAnchor, _ := cmd.Flags().GetString("anchor")
				rawAnchor = strings.TrimSpace(rawAnchor)
				// The word latest is not a message. Click-time resolution
				// lands on whatever the chat said last. A sender passes the
				// uuid it already knows. Old rows may still say latest.
				if strings.EqualFold(rawAnchor, "latest") {
					fmt.Fprintln(os.Stderr, "commandem: --anchor latest is not a message. Pass the message uuid the sender already knows: --anchor uuid:<id>.")
					return 2
				}
				t.Anchor = rawAnchor
				askOpts := ownerask.Options{
					ChatRef: t.ChatSession, WorkingDir: p.WorkingDir, Project: p.Name,
					PrivacyMode: os.Getenv("COMMANDEM_PRIVACY_MODE"), Now: time.Now()}
				if strings.HasPrefix(t.Anchor, ownerask.AnchorPrefix) {
					if len(t.Anchor) == len(ownerask.AnchorPrefix) {
						fmt.Fprintln(os.Stderr, "commandem: --anchor uuid: needs the message uuid the sender already knows.")
						return 2
					}
					res := ownerask.ExcerptFor(askOpts, t.Anchor)
					t.AskExcerpt, t.AskExcerptAt, t.AnchorNote = res.Excerpt, res.ExcerptAt, res.Note
				} else if t.ChatSession != "" && t.Anchor == "" {
					// No sender uuid: still name the last assistant message
					// now, when one can be read. A miss stays blank.
					res := ownerask.Resolve(askOpts)
					t.Anchor = res.Anchor
					t.AskExcerpt, t.AskExcerptAt, t.AnchorNote = res.Excerpt, res.ExcerptAt, res.Note
				}
			}
		} else if ts != "" {
			mIdx, state, ok := parseTaskState(ts)
			if !ok || mIdx < 1 || mIdx > len(missions[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: --task-state wants \"M=state\" (state: pending|done|ask|skip), M in 1..%d.\n", len(missions[i].Tasks))
				return 2
			}
			if code := refuseUnattendedStepCompletion(&missions[i].Tasks[mIdx-1], state); code != 0 {
				return code
			}
			t := &missions[i].Tasks[mIdx-1]
			if t.TaskState() != state {
				if code := validateOwnerStep(t.Note, state, t.StepKind, setIdx, mIdx, p.Name); code != 0 {
					return code
				}
			}
			registry.SetTaskState(t, state)
			if state == registry.TaskStateAsk && t.Asked == "" {
				t.Asked = time.Now().UTC().Format(time.RFC3339)
			}
		}
		// Comment thread on this mission (works on done missions too -- the point
		// of the feature: comment on finished work).
		if addComment, _ := cmd.Flags().GetString("add-comment"); addComment != "" {
			missions[i].Comments = append(missions[i].Comments, registry.MissionComment{
				Text: addComment, At: time.Now().UTC().Format(time.RFC3339)})
		}
		if rmC, _ := cmd.Flags().GetInt("rm-comment"); rmC > 0 {
			if rmC > len(missions[i].Comments) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no comment %d.\n", setIdx, rmC)
				return 1
			}
			missions[i].Comments = append(missions[i].Comments[:rmC-1], missions[i].Comments[rmC:]...)
		}
		if rmTask, _ := cmd.Flags().GetInt("rm-task"); rmTask > 0 {
			if rmTask > len(missions[i].Tasks) {
				fmt.Fprintf(os.Stderr, "commandem: Mission %d has no task %d.\n", setIdx, rmTask)
				return 1
			}
			missions[i].Tasks = append(missions[i].Tasks[:rmTask-1], missions[i].Tasks[rmTask:]...)
		}
		if taskMutationRequested(cmd) {
			if _, err := registry.BackfillTaskIDs(missions, i); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: assign task ids: %v\n", err)
				return 1
			}
		}
		mutated = true
	case rmIdx > 0:
		i := rmIdx - 1
		if i >= len(missions) {
			fmt.Fprintf(os.Stderr, "commandem: no Mission %d.\n", rmIdx)
			return 1
		}
		missions = append(missions[:i], missions[i+1:]...)
		if legacyRefCount > 0 {
			comment := registry.MissionComment{Text: fmt.Sprintf("Forced Mission removal with %d unmigrated Project#N reference(s); later display positions changed (--force).", legacyRefCount), At: time.Now().UTC().Format(time.RFC3339)}
			for j := i; j < len(missions); j++ {
				missions[j].Comments = append(missions[j].Comments, comment)
			}
		}
		mutated = true
	case moveIdx > 0 && toIdx > 0:
		from, to := moveIdx-1, toIdx-1
		if from >= len(missions) || to >= len(missions) {
			fmt.Fprintf(os.Stderr, "commandem: move out of range (have %d Missions).\n", len(missions))
			return 1
		}
		missions = moveMission(missions, from, to)
		if legacyRefCount > 0 {
			comment := registry.MissionComment{Text: fmt.Sprintf("Forced Mission reorder with %d unmigrated Project#N reference(s); display positions changed (--force).", legacyRefCount), At: time.Now().UTC().Format(time.RFC3339)}
			lo, hi := from, to
			if lo > hi {
				lo, hi = hi, lo
			}
			for j := lo; j <= hi; j++ {
				missions[j].Comments = append(missions[j].Comments, comment)
			}
		}
		mutated = true
	}

	road := registry.Roadmap{Campaigns: campaigns, Missions: missions}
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
		maybeAutoSyncRoadmap(wd, cfg.Name, missions, mutated)
	}

	if suggest {
		return suggestRoadmap(cfg, road, model)
	}

	// Compose the DISPLAY roadmap: the shared base (from the group source)
	// beneath this project's own missions, deduped by title so an initial forked
	// copy collapses into the base instead of doubling. Writes above already
	// landed on this project's own manifest; only the rendered view merges.
	displayMissions, displayCampaigns := missions, campaigns
	localCount := 0
	if sharedSource != "" {
		displayMissions = mergeSharedMissions(sharedBaseMissions, missions)
		displayCampaigns = mergeSharedCampaigns(sharedBaseCampaigns, campaigns)
		localCount = len(displayMissions) - len(sharedBaseMissions)
	}
	displayRoad := registry.Roadmap{Campaigns: displayCampaigns, Missions: displayMissions}
	links := loadExperimentLinks(map[string]bool{p.Name: true})

	if jsonOut {
		// Computed design metadata is a JSON read view, separate from the
		// registry values used by the comment-preserving writer.
		mission := roadmap.MissionViews(wd, missions)
		designs := roadmap.CampaignViews(wd, campaigns)
		if sharedSource != "" {
			mission = mergeSharedItems(roadmap.MissionViews(sharedWorkingDir, sharedBaseMissions), mission,
				func(p roadmap.MissionView) string { return p.Title })
			designs = mergeSharedItems(roadmap.CampaignViews(sharedWorkingDir, sharedBaseCampaigns), designs,
				func(m roadmap.CampaignView) string { return m.Title })
		}
		sortMode, _ := cmd.Flags().GetString("sort")
		mission = sortMissionItems(mission, sortMode, func(p roadmap.MissionView) registry.Mission { return p.Mission })
		ms := campaignViews(displayCampaigns, displayMissions)
		for i := range ms {
			ms[i].DesignInfo = designs[i].DesignInfo
		}

		// Owner view-state pins (the roadmap pin sort design note (internal)), scoped to
		// THIS project's own name -- a mission merged in from a shared
		// roadmap_source base (sharedSource != "") is addressed under its
		// OWN project there, not cfg.Name, so it shows unpinned here; pin it
		// via `roadmap <sharedSource> --json --pin N` directly instead.
		roadmap.AnnotatePinned(cfg.Name, mission, nil)
		pinnedCampaignRefs := roadmap.PinnedCampaignRefs()
		for i := range ms {
			if id := ms[i].Campaign.Id; id != "" {
				ms[i].Pinned = pinnedCampaignRefs[cfg.Name+"@"+id]
			}
		}

		// Mission m-fed79cd3 Slice 3: the additive, derived `step` per Mission
		// (how far the REAL work has gotten, independent of Status). Gathered
		// once per invocation, never once per Mission. Goes through the SAME
		// LandCache the board fan-out uses (load once, resolve, save once) so
		// a repeated single-project query also benefits from a warm cache
		// rather than re-running a full-history git log every call.
		stepEvidence := loadMissionStepEvidence()
		stepCache := missionstep.LoadLandCache()
		steps := missionstep.DeriveAllCached(cfg, missions, stepEvidence, stepCache)
		if sharedSource != "" {
			sharedProj := registry.ProjectConfig{Name: sharedSource, WorkingDir: sharedWorkingDir}
			for id, r := range missionstep.DeriveAllCached(sharedProj, sharedBaseMissions, stepEvidence, stepCache) {
				if _, exists := steps[id]; !exists {
					steps[id] = r
				}
			}
		}
		_ = stepCache.Save()

		out := map[string]any{
			"project":   cfg.Name,
			"campaigns": ms,
			"missions":  attachMissionSteps(mission, steps),
			"next":      roadmapNextAction(displayRoad),
		}
		attachExperimentLinks(out, links)
		if sharedSource != "" {
			// Additive: names the shared source and how many trailing missions are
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
		if cfg.RoadmapErr != nil {
			partialOK, _ := cmd.Flags().GetBool("partial-ok")
			return emitRoadmapReadResult(out, map[string]string{p.Name: cfg.RoadmapErr.Error()}, partialOK)
		}
		return emitJSON(out)
	}

	if sharedSource != "" {
		fmt.Printf("commandem: %s shows a shared roadmap from %s + %d local Mission(s)\n",
			cfg.Name, sharedSource, localCount)
	}
	renderRoadmapText(cfg.Name, displayRoad)
	renderExperimentLinks(os.Stdout, links)
	return 0
}

// cmdRoadmapPin handles --pin/--unpin/--pin-campaign/--unpin-campaign.
// These are terminal: each performs exactly the pin action(s) the caller
// named against the already-loaded missions/campaigns (indices are
// 1-based, matching --set/--rm/--move's own convention on THIS project's
// own manifest), writes to the support-dir pin store (internal/roadmap's
// PinMission/PinCampaign), and reports the result -- never touching
// commandem.toml. See the roadmap pin sort design note (internal).
func cmdRoadmapPin(project string, missions []registry.Mission, campaigns []registry.Campaign,
	pinIdx, unpinIdx, pinCampaignIdx, unpinCampaignIdx int, jsonOut bool) int {
	type pinActionResult struct {
		Action string `json:"action"` // "pin" or "unpin"
		Kind   string `json:"kind"`   // "mission" or "campaign"
		Index  int    `json:"index"`
		Title  string `json:"title,omitempty"`
		Ref    string `json:"ref,omitempty"`
	}
	var results []pinActionResult
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	noID := func(kind string, idx int) int {
		return fail("%s %d has no durable id yet; save the roadmap once (e.g. any --set/--set-campaign edit) so one is assigned, then pin it.", kind, idx)
	}

	if pinIdx > 0 {
		i := pinIdx - 1
		if i < 0 || i >= len(missions) {
			return fail("no Mission %d (have %d).", pinIdx, len(missions))
		}
		if missions[i].Id == "" {
			return noID("Mission", pinIdx)
		}
		if err := roadmap.PinMission(project, missions[i].Id); err != nil {
			return fail("%v", err)
		}
		results = append(results, pinActionResult{Action: "pin", Kind: "mission", Index: pinIdx, Title: missions[i].Title, Ref: project + "@" + missions[i].Id})
	}
	if unpinIdx > 0 {
		i := unpinIdx - 1
		if i < 0 || i >= len(missions) {
			return fail("no Mission %d (have %d).", unpinIdx, len(missions))
		}
		ref := ""
		if missions[i].Id != "" {
			if err := roadmap.UnpinMission(project, missions[i].Id); err != nil {
				return fail("%v", err)
			}
			ref = project + "@" + missions[i].Id
		}
		results = append(results, pinActionResult{Action: "unpin", Kind: "mission", Index: unpinIdx, Title: missions[i].Title, Ref: ref})
	}
	if pinCampaignIdx > 0 {
		i := pinCampaignIdx - 1
		if i < 0 || i >= len(campaigns) {
			return fail("no Campaign %d (have %d).", pinCampaignIdx, len(campaigns))
		}
		if campaigns[i].Id == "" {
			return noID("Campaign", pinCampaignIdx)
		}
		if err := roadmap.PinCampaign(project, campaigns[i].Id); err != nil {
			return fail("%v", err)
		}
		results = append(results, pinActionResult{Action: "pin", Kind: "campaign", Index: pinCampaignIdx, Title: campaigns[i].Title, Ref: project + "@" + campaigns[i].Id})
	}
	if unpinCampaignIdx > 0 {
		i := unpinCampaignIdx - 1
		if i < 0 || i >= len(campaigns) {
			return fail("no Campaign %d (have %d).", unpinCampaignIdx, len(campaigns))
		}
		ref := ""
		if campaigns[i].Id != "" {
			if err := roadmap.UnpinCampaign(project, campaigns[i].Id); err != nil {
				return fail("%v", err)
			}
			ref = project + "@" + campaigns[i].Id
		}
		results = append(results, pinActionResult{Action: "unpin", Kind: "campaign", Index: unpinCampaignIdx, Title: campaigns[i].Title, Ref: ref})
	}

	if jsonOut {
		return emitJSON(map[string]any{"project": project, "results": results})
	}
	for _, r := range results {
		verb, kind := "Pinned", "Mission"
		if r.Action == "unpin" {
			verb = "Unpinned"
		}
		if r.Kind == "campaign" {
			kind = "Campaign"
		}
		fmt.Printf("%s %s %d: %s\n", verb, kind, r.Index, r.Title)
	}
	return 0
}

func roadmapMutationRequested(cmd *cobra.Command) bool {
	migrateTaskIDs, _ := cmd.Flags().GetBool("migrate-task-ids")
	applyMigration, _ := cmd.Flags().GetBool("apply")
	return calendarDueRequested(cmd) || migrateTaskIDs && applyMigration || roadmapOrdinaryMutationRequested(cmd)
}

func roadmapOrdinaryMutationRequested(cmd *cobra.Command) bool {
	for _, name := range []string{
		"add", "set", "rm", "move", "to", "status", "note", "title",
		"add-task", "toggle-task", "cycle-task", "task-state", "rm-task",
		"task-note", "from-chat", "anchor", "step-kind",
		"add-comment", "rm-comment", "supports", "due", "design", "approve-design",
		"priority", "estimate", "planned-start", "planned-end", "depends-on",
		"add-campaign", "set-campaign", "rm-campaign", "campaign-title", "why", "theater",
		// Compatibility aliases still mutate the same canonical roadmap.
		"add-milestone", "set-milestone", "rm-milestone", "milestone-title",
		"promote", "pull", "sync",
	} {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

// parseTaskNote splits a --task-note "M=text" value.
func parseTaskNote(raw string) (int, string, bool) {
	k, text, ok := strings.Cut(raw, "=")
	if !ok {
		return 0, "", false
	}
	n, err := strconv.Atoi(strings.TrimSpace(k))
	if err != nil {
		return 0, "", false
	}
	return n, text, true
}

// ownerStepGuardOff lets tests that file deliberately incomplete or legacy
// steps skip the guard. Only test code sets it; no flag or env reaches it.
var ownerStepGuardOff bool

// validateOwnerStep refuses an owner step (state ask) the owner could not act
// on: it needs a note, and an explicit decision needs an options
// block with at least two choices. A task-kind step needs only a note saying
// what to do. The app hides a step without these, so refuse at filing time.
func validateOwnerStep(note, state, kind string, setIdx, taskNo int, project string) int {
	if state != registry.TaskStateAsk || ownerStepGuardOff {
		return 0
	}
	parsed, err := stepnote.Parse(note)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: --task-note: %v\n", err)
		return 2
	}
	fix := fmt.Sprintf("commandem roadmap %s --set %d --task-note %d=\"<note>\"", orPlaceholder(project, "<project>"), setIdx, taskNo)
	if taskNo == 0 {
		fix = "pass --task-note \"<note>\" with --add-task"
	}
	if strings.TrimSpace(parsed.Text) == "" && len(parsed.Fields) == 0 && parsed.WhatHappensNext == "" {
		fmt.Fprintf(os.Stderr, "commandem: an owner step needs a note: it has none, so the app would hide it from the owner. Add one (a decision needs an options block of at least two lines; a task needs the action): %s\n", fix)
		return 2
	}
	if rules.NormalizeStepKind(kind) == rules.StepKindTask {
		return 0
	}
	if len(admiral.MatchOptions(parsed.Text)) < 2 {
		fmt.Fprintf(os.Stderr, "commandem: an owner decision needs an options block (```options with at least two lines, or an \"Options:\" list) in its note; the note has none, so the app would hide it from the owner. Add one, or use --step-kind task if it only asks for an action: %s\n", fix)
		return 2
	}
	return 0
}

func orPlaceholder(s, p string) string {
	if s == "" {
		return p
	}
	return s
}

// ownerStepFlagsGiven reports whether any owner-step-only task flag was passed.
func ownerStepFlagsGiven(cmd *cobra.Command, noteEdited bool) bool {
	names := []string{"task-note", "from-chat", "anchor", "step-kind"}
	if noteEdited {
		names = names[1:]
	}
	for _, n := range names {
		if cmd.Flags().Changed(n) {
			return true
		}
	}
	return false
}

// refuseUnattendedStepCompletion keeps completion of an owner step (a task in
// state (owner request)) with the owner: an unattended agent run or plugin may create a
// step but may not move it out of "ask". Best-effort like the other
// unattended-run gates (the env is strippable); it raises the floor.
func refuseUnattendedStepCompletion(t *registry.MissionTask, to string) int {
	if t.TaskState() == registry.TaskStateAsk && to != registry.TaskStateAsk && ownerStepsUnattended() {
		fmt.Fprintf(os.Stderr, "commandem: task %q is an owner step; completing or changing it is refused inside an unattended agent run or a plugin. Ask the owner.\n", t.Title)
		return 1
	}
	return 0
}

func taskMutationRequested(cmd *cobra.Command) bool {
	for _, name := range []string{"add-task", "toggle-task", "cycle-task", "task-state", "rm-task"} {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func printTaskIDMigration(response taskIDMigrationResponse) {
	fmt.Printf("Task ID migration %s for %s: %d task(s) across %d Mission(s), digest %s.\n",
		response.Action, response.Project, response.Report.TaskCount, response.Report.MissionCount, response.Report.Digest)
	for _, assignment := range response.Report.Assignments {
		fmt.Printf("  Mission %d %s, task %d -> %s\n", assignment.MissionIndex, assignment.MissionID, assignment.TaskIndex, assignment.TaskID)
	}
	if response.Action == "preview" {
		fmt.Println("Preview only; no file or provider was changed. Re-run with --apply to persist this exact deterministic backfill.")
		return
	}
	fmt.Println("Task identities written locally; no provider request was made.")
}

func applyMissionPlanningFlags(cmd *cobra.Command, mission *registry.Mission) error {
	if cmd.Flags().Changed("priority") {
		raw, _ := cmd.Flags().GetString("priority")
		raw = strings.TrimSpace(raw)
		if raw == "" {
			mission.Priority = nil
		} else {
			value, err := strconv.Atoi(raw)
			if err != nil {
				return fmt.Errorf("--priority wants an integer or an empty value to clear")
			}
			mission.Priority = &value
		}
	}
	if cmd.Flags().Changed("estimate") {
		raw, _ := cmd.Flags().GetString("estimate")
		raw = strings.ToUpper(strings.TrimSpace(raw))
		switch raw {
		case "", "XS", "S", "M", "L", "XL":
			mission.Estimate = raw
		default:
			return fmt.Errorf("--estimate wants XS, S, M, L, XL, or an empty value to clear")
		}
	}
	for _, field := range []struct {
		flag   string
		target *string
	}{
		{flag: "planned-start", target: &mission.PlannedStart},
		{flag: "planned-end", target: &mission.PlannedEnd},
	} {
		flag, target := field.flag, field.target
		if !cmd.Flags().Changed(flag) {
			continue
		}
		raw, _ := cmd.Flags().GetString(flag)
		raw = strings.TrimSpace(raw)
		if raw != "" {
			if _, err := time.Parse("2006-01-02", raw); err != nil {
				return fmt.Errorf("--%s wants YYYY-MM-DD or an empty value to clear", flag)
			}
		}
		*target = raw
	}
	if mission.PlannedStart != "" && mission.PlannedEnd != "" && mission.PlannedEnd < mission.PlannedStart {
		return fmt.Errorf("planned end %s precedes planned start %s", mission.PlannedEnd, mission.PlannedStart)
	}
	if cmd.Flags().Changed("depends-on") {
		rawRefs, _ := cmd.Flags().GetStringSlice("depends-on")
		refs := make([]string, 0, len(rawRefs))
		seen := make(map[string]bool)
		for _, raw := range rawRefs {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			canonical, warning, err := canonicalPlanningDependency(raw)
			if err != nil {
				return err
			}
			if warning != "" {
				fmt.Fprintf(os.Stderr, "commandem: planning dependency %s: %s\n", canonical, warning)
			}
			if !seen[canonical] {
				seen[canonical] = true
				refs = append(refs, canonical)
			}
		}
		mission.DependsOn = refs
	}
	return nil
}

func canonicalPlanningDependency(raw string) (canonical, warning string, err error) {
	ref, ok := roadmap.ParseRef(raw)
	if !ok {
		return "", "", fmt.Errorf("invalid --depends-on reference %q (want Project@m-xxxxxxxx or legacy Project#N)", raw)
	}
	configs, loadErr := registry.Load()
	if loadErr != nil {
		if ref.ID != "" {
			return ref.String(), "local registry unavailable; stored durable ref without validation", nil
		}
		return "", "", fmt.Errorf("resolve legacy dependency %q: %w", raw, loadErr)
	}
	for _, cfg := range configs {
		if cfg.Name != ref.Project {
			continue
		}
		manifest, loadErr := registry.LoadManifest(cfg.WorkingDir)
		if loadErr != nil {
			if ref.ID != "" {
				return ref.String(), "target manifest unavailable; stored durable ref without validation", nil
			}
			return "", "", fmt.Errorf("resolve legacy dependency %q: %w", raw, loadErr)
		}
		if canonical, ok := roadmap.CanonicalizeRef(cfg.Name, ref.String(), manifest.Missions); ok {
			return canonical.String(), "", nil
		}
		if ref.ID != "" {
			return ref.String(), "target Mission is not present locally; stored durable ref as an explicit unresolved dependency", nil
		}
		return "", "", fmt.Errorf("legacy dependency %q does not resolve in project %s", raw, cfg.Name)
	}
	if ref.ID != "" {
		return ref.String(), "target project is not registered locally; stored durable ref without validation", nil
	}
	return "", "", fmt.Errorf("legacy dependency %q cannot be canonicalized because project %s is not registered locally", raw, ref.Project)
}

// mergeSharedMissions layers a project's own missions beneath a shared base: the
// base first, then local missions whose title isn't already in the base (so an
// initial forked copy collapses into the base rather than doubling).
func mergeSharedMissions(base, local []registry.Mission) []registry.Mission {
	return mergeSharedItems(base, local, func(p registry.Mission) string { return p.Title })
}

// mergeSharedCampaigns layers a project's own campaigns beneath a shared
// base, deduped by title -- the campaign analog of mergeSharedMissions.
func mergeSharedCampaigns(base, local []registry.Campaign) []registry.Campaign {
	return mergeSharedItems(base, local, func(m registry.Campaign) string { return m.Title })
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

// resolveCampaignRef turns a --supports value into a stored campaign title.
// Empty clears the link. A bare number selects campaign N (1-indexed). Text
// matches an existing campaign by exact title, then case-insensitive
// substring; an unmatched string is kept verbatim, so you can link a mission to a
// campaign you're about to add (the render nests it once the titles agree).
func resolveCampaignRef(ref string, campaigns []registry.Campaign) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(campaigns) {
		return campaigns[n-1].Title
	}
	for _, m := range campaigns {
		if strings.EqualFold(m.Title, ref) {
			return m.Title
		}
	}
	low := strings.ToLower(ref)
	for _, m := range campaigns {
		if strings.Contains(strings.ToLower(m.Title), low) {
			return m.Title
		}
	}
	return ref
}

// campaignView is a campaign plus its supporting-mission progress -- the shape
// the app/web roadmap and `--json` render. The embedded Campaign's fields
// (title/why/status/due) flatten into the JSON object.
type campaignView struct {
	registry.Campaign
	roadmap.DesignInfo
	MissionsDone  int `json:"missions_done"`
	MissionsTotal int `json:"missions_total"`
	// Pinned is owner view state from the support-dir pin store; see
	// the roadmap pin sort design note (internal). Annotated by the --json path in
	// cmdRoadmap, not by campaignViews itself (which has no project name
	// to scope the lookup to).
	Pinned bool `json:"pinned,omitempty"`
}

// campaignViews attaches each campaign's supporting-mission progress.
func campaignViews(campaigns []registry.Campaign, missions []registry.Mission) []campaignView {
	out := make([]campaignView, 0, len(campaigns))
	for _, m := range campaigns {
		d, t := campaignProgress(m.Title, missions)
		out = append(out, campaignView{Campaign: m, MissionsDone: d, MissionsTotal: t})
	}
	return out
}

// campaignProgress counts done/total missions supporting a campaign title.
func campaignProgress(title string, missions []registry.Mission) (done, total int) {
	for _, p := range missions {
		if p.Campaign == title {
			total++
			if p.Status == "done" {
				done++
			}
		}
	}
	return done, total
}

// campaignDisplayOrderIdx sorts campaign indices into workflow order (now ->
// next -> later -> done), keeping each campaign's stored index for addressing.
func campaignDisplayOrderIdx(ms []registry.Campaign) []int {
	idx := make([]int, len(ms))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return registry.MissionStatusRank(ms[idx[a]].Status) < registry.MissionStatusRank(ms[idx[b]].Status)
	})
	return idx
}

// roadmapNextAction names the single highest-leverage next step -- the proactive
// core: which campaign to push, and the concrete mission that moves it. Purely
// deterministic (no LLM, no spend); `--suggest` is the richer model-backed
// sibling. The ladder: no campaigns -> define the goals; an active campaign
// with a "now"/"next" mission -> that mission; a campaign with no missions -> add
// one; everything done -> decide the next goal.
func roadmapNextAction(r registry.Roadmap) string {
	if len(r.Campaigns) == 0 {
		return "Define the Campaigns this roadmap is working toward (roadmap --add-campaign \"...\")."
	}
	m := activeCampaign(r.Campaigns)
	if m == nil {
		return "Every Campaign is done. Decide the next outcome, or archive the roadmap."
	}
	supporting := missionsFor(m.Title, r.Missions)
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

// activeCampaign picks the campaign to push: an explicit "now", else the
// earliest-due unfinished, else the first non-done in author order.
func activeCampaign(ms []registry.Campaign) *registry.Campaign {
	for i := range ms {
		if ms[i].Status == "now" {
			return &ms[i]
		}
	}
	var best *registry.Campaign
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

func missionsFor(title string, missions []registry.Mission) []registry.Mission {
	var out []registry.Mission
	for _, p := range missions {
		if p.Campaign == title {
			out = append(out, p)
		}
	}
	return out
}

func firstWithStatus(missions []registry.Mission, status string) *registry.Mission {
	for i := range missions {
		if missions[i].Status == status {
			return &missions[i]
		}
	}
	return nil
}

// renderRoadmapText prints the roadmap organized around its goals: each
// campaign (its why + progress) with the missions supporting it nested beneath,
// then any unaligned missions (flagged -- work that isn't tied to a goal), and
// finally the proactive next action.
func renderRoadmapText(name string, r registry.Roadmap) {
	if len(r.Campaigns) == 0 && len(r.Missions) == 0 {
		fmt.Printf("%s: no roadmap yet. Start with a Campaign and a Mission:\n"+
			"  commandem roadmap %q --add-campaign \"first outcome\" --status now\n"+
			"  commandem roadmap %q --add \"first Mission\" --status now --supports \"first outcome\"\n", name, name, name)
		return
	}
	fmt.Printf("Roadmap for %s\n", name)

	if len(r.Campaigns) > 0 {
		fmt.Printf("\nCampaigns:\n")
		for _, mi := range campaignDisplayOrderIdx(r.Campaigns) {
			m := r.Campaigns[mi]
			done, total := campaignProgress(m.Title, r.Missions)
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
			printMissionLines(r.Missions, func(p registry.Mission) bool { return p.Campaign == m.Title }, "       ")
		}
	}

	// Missions that support no (existing) campaign -- work not tied to a goal.
	unaligned := func(p registry.Mission) bool {
		if strings.TrimSpace(p.Campaign) == "" {
			return true
		}
		for _, m := range r.Campaigns {
			if m.Title == p.Campaign {
				return false
			}
		}
		return true // links a campaign that no longer exists
	}
	anyUnaligned := false
	for _, p := range r.Missions {
		if unaligned(p) {
			anyUnaligned = true
			break
		}
	}
	if anyUnaligned {
		if len(r.Campaigns) == 0 {
			fmt.Printf("\nMissions:\n")
		} else {
			fmt.Printf("\nUnaligned Missions (not supporting any Campaign):\n")
		}
		printMissionLines(r.Missions, unaligned, "  ")
	}

	if na := roadmapNextAction(r); na != "" {
		fmt.Printf("\nNext: %s\n", na)
	}
}

// printMissionLines prints the missions matching keep, in workflow order, each
// keeping its STORED 1-based index (so --set N still addresses them); indent
// prefixes every line so a nested mission reads under its campaign.
func printMissionLines(missions []registry.Mission, keep func(registry.Mission) bool, indent string) {
	for _, i := range missionDisplayOrderIdx(missions) {
		p := missions[i]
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

// missionDisplayOrderIdx returns the mission indices sorted into workflow display
// order (now -> next -> later -> done), stable within a status so equal-status
// missions keep their authored order. It returns INDICES (not missions) so callers
// preserve each mission's stored position for edit addressing.
func missionDisplayOrderIdx(missions []registry.Mission) []int {
	idx := make([]int, len(missions))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return registry.MissionStatusRank(missions[idx[a]].Status) <
			registry.MissionStatusRank(missions[idx[b]].Status)
	})
	return idx
}

// sortMissionsForJSON returns a COPY of missions ordered per the `roadmap --json
// --sort` mode: "name" (case-insensitive by title), "status" (workflow rank
// now->next->later->done, stable within a status), or "order" (the authored/
// stored order -- the default, unchanged). An unknown/empty mode falls back to
// "order". It sorts a COPY so the caller's slice (and the manifest order the
// CLI/app edit missions by 1-indexed position) is never reordered.
func sortMissionsForJSON(missions []registry.Mission, mode string) []registry.Mission {
	return sortMissionItems(missions, mode, func(p registry.Mission) registry.Mission { return p })
}

func sortMissionItems[T any](items []T, mode string, mission func(T) registry.Mission) []T {
	out := append([]T{}, items...)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "name":
		sort.SliceStable(out, func(a, b int) bool {
			return strings.ToLower(mission(out[a]).Title) < strings.ToLower(mission(out[b]).Title)
		})
	case "status":
		sort.SliceStable(out, func(a, b int) bool {
			return registry.MissionStatusRank(mission(out[a]).Status) < registry.MissionStatusRank(mission(out[b]).Status)
		})
	}
	return out
}

// moveMission relocates the mission at index from to index to, shifting the others,
// and returns the reordered slice. Both indices must be in range (the caller
// bounds-checks). Extracted from cmdRoadmap so the index math is unit-tested.
func moveMission(missions []registry.Mission, from, to int) []registry.Mission {
	mission := missions[from]
	missions = append(missions[:from], missions[from+1:]...)
	rest := append([]registry.Mission{mission}, missions[to:]...)
	return append(missions[:to], rest...)
}

func normStatus(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, v := range registry.MissionStatuses {
		if s == v {
			return s
		}
	}
	return fallback
}

// roadmapTaskStateFlag keeps the single-edit syntax and rejects repeats at
// flag parsing time, before any task can be changed.
type roadmapTaskStateFlag struct {
	value string
	set   bool
}

func (f *roadmapTaskStateFlag) String() string { return f.value }
func (f *roadmapTaskStateFlag) Type() string   { return "string" }
func (f *roadmapTaskStateFlag) Set(value string) error {
	if f.set {
		return fmt.Errorf("--task-state may be specified only once; use a separate roadmap command for each task")
	}
	f.value, f.set = value, true
	return nil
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
// (campaigns/goals + missions) and the project's engineering-health checks. It is
// told to reason from the goals down, so the advice serves the campaigns rather
// than being a flat mission to-do list.
func suggestRoadmap(cfg registry.ProjectConfig, road registry.Roadmap, model string) int {
	missions := road.Missions
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("You are advising on the next steps for the coding project %q.\n\n", cfg.Name))
	if len(road.Campaigns) > 0 {
		sb.WriteString("Campaigns (status = done|now|next|later; every Mission should serve one):\n")
		for _, m := range road.Campaigns {
			d, tot := campaignProgress(m.Title, missions)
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
	if len(missions) > 0 {
		sb.WriteString("Roadmap Missions (status = done|now|next|later; -> names the Campaign it supports):\n")
		for _, mission := range missions {
			sb.WriteString(fmt.Sprintf("- [%s] %s", mission.Status, mission.Title))
			if mission.Campaign != "" {
				sb.WriteString(" -> " + mission.Campaign)
			} else {
				sb.WriteString(" -> (unaligned)")
			}
			if mission.Note != "" {
				sb.WriteString(" -- " + mission.Note)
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
	if q := roadmapMemoryQuery(cfg.Name, missions); q != "" {
		if seed, n := buildMemorySeed(cfg.Name, q, 4); n > 0 {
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
	provider = llm.WithPrivacyContext(provider, llm.QueryOptions{Project: cfg.Name, WorkingDir: cfg.WorkingDir})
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
// work -- the "now" mission plus the first "next" titles -- so buildMemorySeed
// surfaces lessons relevant to what's actually in flight, not the whole history.
func roadmapMemoryQuery(project string, missions []registry.Mission) string {
	var parts []string
	for _, mission := range missions {
		if mission.Status == "now" || mission.Status == "next" {
			parts = append(parts, mission.Title)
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
// project's current "now" mission + done/total progress, projects with active work
// first. `commandem roadmap` with no project pattern. The gathering + sort live
// in internal/roadmap (shared with digest, the web endpoint, and the MCP tool).
func roadmapRollup(jsonOut bool) int {
	return roadmapRollupWithOptions(jsonOut, false, false)
}

func roadmapRollupWithOptions(jsonOut, includeWorkbenches, partialOK bool) int {
	opts := roadmap.Options{IncludeWorkbenches: includeWorkbenches, ProjectNames: workspace.MemberNames()}
	links := loadExperimentLinks(roadmapVisibleProjectNames(opts))
	rows, totalDone, totalMissions, active, hidden, sourceErrors := roadmap.RollupChecked(opts)
	if jsonOut {
		printRoadmapWorkbenchNote(os.Stderr, hidden)
	} else {
		defer printRoadmapWorkbenchNote(os.Stdout, hidden)
	}

	if jsonOut {
		out := map[string]any{
			"projects": rows, "active": active, "missions_done": totalDone, "missions_total": totalMissions,
			"hidden_workbenches": hidden,
		}
		attachExperimentLinks(out, links)
		// theater_progress is additive (theater synergy #2): a fleet with
		// no theaters declared omits the key entirely, like every other
		// optional rollup field in this envelope.
		if theaters, err := roadmap.TheaterRollupWithOptions(opts); err == nil && len(theaters) > 0 {
			out["theater_progress"] = theaters
		}
		return emitRoadmapReadResult(out, sourceErrors, partialOK)
	}
	renderExperimentLinks(os.Stdout, links)
	if cause := roadmap.SourceReadError(sourceErrors); cause != nil {
		fmt.Fprintln(os.Stderr, cause)
	}

	if len(rows) == 0 {
		if len(sourceErrors) > 0 {
			fmt.Println("Roadmap data unavailable.")
			return 1
		}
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
	fmt.Printf("\n%d project(s) with active work; %d/%d Missions done overall.\n", active, totalDone, totalMissions)
	if theaters, err := roadmap.TheaterRollupWithOptions(opts); err == nil && len(theaters) > 0 {
		fmt.Printf("\nTheater progress (Missions: %s; Campaigns: %s; scope: %s):\n", roadmap.TheaterMissionScope, roadmap.TheaterCampaignScope, theaters[0].ProjectScope)
		for _, t := range theaters {
			fmt.Printf("  %s  Missions %d/%d, Campaigns %d/%d  (%s)\n", t.Theater, t.MissionsDone, t.MissionsTotal, t.CampaignsDone, t.CampaignsTotal, strings.Join(t.Projects, ", "))
		}
	}
	if len(sourceErrors) > 0 {
		return 1
	}
	return 0
}

// roadmapBoardOutput prints the board -- JSON for the app/web, or a
// status-grouped text view for the terminal. The card list is built in
// internal/roadmap (shared with the web board view).
func roadmapBoardOutput(jsonOut bool) int {
	return roadmapBoardOutputWithOptions(jsonOut, false, false)
}

func roadmapBoardOutputWithOptions(jsonOut, includeWorkbenches, partialOK bool) int {
	opts := roadmap.Options{IncludeWorkbenches: includeWorkbenches, ProjectNames: workspace.MemberNames()}
	links := loadExperimentLinks(roadmapVisibleProjectNames(opts))
	cards, campaigns, hidden, sourceErrors := roadmap.BoardDataChecked(opts)
	if jsonOut {
		printRoadmapWorkbenchNote(os.Stderr, hidden)
	} else {
		defer printRoadmapWorkbenchNote(os.Stdout, hidden)
	}
	// Home consumes this fleet payload once. Annotate it from one content-free
	// collaboration-store read so showing comment counts does not add a
	// subprocess or store load per project/card. Count failure is additive UI
	// degradation: the roadmap itself remains available.
	if counts, _, err := collabsync.DefaultNativeStore().ThreadCountsAll(); err == nil {
		annotateBoardLocalCommentCounts(cards, campaigns, counts)
	}
	// Workspace selection already happened before manifests were read and
	// before the hidden-workbench count was computed.
	if jsonOut {
		if cards == nil {
			cards = []roadmap.MissionCard{}
		}
		if campaigns == nil {
			campaigns = []roadmap.CampaignCard{}
		}
		// Mission m-fed79cd3 Slice 3: additive `step` per card, grouped by
		// owning project so a fleet-wide board render still does one `git
		// log` per PROJECT, not per Mission (attachCardSteps).
		out := map[string]any{"missions": attachCardSteps(cards, loadMissionStepEvidence()), "campaigns": campaigns, "hidden_workbenches": hidden}
		attachExperimentLinks(out, links)
		return emitRoadmapReadResult(out, sourceErrors, partialOK)
	}
	renderExperimentLinks(os.Stdout, links)
	if cause := roadmap.SourceReadError(sourceErrors); cause != nil {
		fmt.Fprintln(os.Stderr, cause)
	}
	if len(cards) == 0 {
		if len(sourceErrors) > 0 {
			fmt.Println("Roadmap data unavailable.")
			return 1
		}
		fmt.Println("No project roadmaps yet. Add Missions with `commandem roadmap <project> --add \"...\"`.")
		return 0
	}
	for _, st := range registry.MissionStatuses {
		var col []roadmap.MissionCard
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
	if len(sourceErrors) > 0 {
		return 1
	}
	return 0
}

func annotateBoardLocalCommentCounts(cards []roadmap.MissionCard, campaigns []roadmap.CampaignCard,
	counts []collabsync.ThreadCount) {
	byTarget := make(map[string]int, len(counts))
	for _, count := range counts {
		byTarget[string(count.Target.Kind)+"\x00"+count.Target.ProjectID+"\x00"+count.Target.ObjectID] = count.Count
	}
	for i := range cards {
		cards[i].LocalCommentCount = byTarget[string(collabsync.TargetMission)+"\x00"+cards[i].Project+"\x00"+cards[i].ID]
	}
	for i := range campaigns {
		campaigns[i].LocalCommentCount = byTarget[string(collabsync.TargetCampaign)+"\x00"+campaigns[i].Project+"\x00"+campaigns[i].ID]
	}
}

// promoteMissionToIssue creates a GitHub issue from a mission (`gh issue create`
// in the repo) and stores the issue number back on the mission -- the local
// authoring surface pushing up to the shared tracker. Outward-facing: confirms
// unless yes.
func promoteMissionToIssue(workingDir, project string, missions []registry.Mission, idx int, yes bool) int {
	i := idx - 1
	if i < 0 || i >= len(missions) {
		fmt.Fprintf(os.Stderr, "commandem: no Mission %d (have %d).\n", idx, len(missions))
		return 1
	}
	mission := missions[i]
	if mission.Issue > 0 {
		fmt.Printf("Mission %d is already linked to issue #%d.\n", idx, mission.Issue)
		return 0
	}
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}
	if !yes {
		fmt.Printf("Create a GitHub issue from Mission %d %q in %s? [y/N] ", idx, mission.Title, project)
		if !confirmYes() {
			fmt.Println("Not created.")
			return 0
		}
	}
	// Compose note -> managed task checklist -> status footer via the same
	// upserts sync uses, so the issue body's shape is identical either way and
	// GitHub renders the [[mission.task]] items as a native task list.
	body := strings.TrimSpace(mission.Note)
	if body == "" {
		body = "(no description)"
	}
	body = roadmap.UpsertTaskBlock(body, mission.Tasks)
	body = roadmap.UpsertStatusFooter(body, mission.Status, mission.Due)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "gh", "issue", "create", "--title", mission.Title, "--body", body)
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
	missions[i].Issue = num
	// Stamp the sync fingerprint next to the link: the issue now mirrors this
	// exact state, so GitHub-side checkbox edits can pull back until the mission
	// is next touched locally (the app-wins conflict policy).
	missions[i].SyncHash = roadmap.MissionFingerprint(missions[i])
	missions[i].SyncedAt = time.Now().Format(time.RFC3339)
	if err := registry.WriteMissions(workingDir, missions); err != nil {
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

// emitRoadmapReadResult prints a fleet/project roadmap read. A partial read
// (some source unreadable) exits 1 by default so a script never mistakes it
// for a full one. partialOK is the opt-in for a client that renders partial
// results (the app's board): the payload still carries source_errors and
// stderr still names every bad project, only the exit code is 0. Without it
// the app discarded 1,600 readable Missions because one manifest was bad.
func emitRoadmapReadResult(out map[string]any, sourceErrors map[string]string, partialOK bool) int {
	if len(sourceErrors) > 0 {
		out["source_errors"] = sourceErrors
		fmt.Fprintln(os.Stderr, roadmap.SourceReadError(sourceErrors))
	}
	if code := emitJSON(out); code != 0 {
		return code
	}
	if len(sourceErrors) > 0 && !partialOK {
		return 1
	}
	return 0
}
