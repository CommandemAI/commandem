package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/debrief"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// cmdDebrief is the thin shell over internal/debrief: it loads the recorded
// facts (read-only; no queue reconcile, no writes, no spend) and prints.
func cmdDebrief(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem debrief <run-id> [--json]")
		return 2
	}
	id := strings.TrimSpace(args[0])
	if i := strings.Index(id, ":"); i > 0 {
		fmt.Fprintf(os.Stderr, "commandem: debrief covers local runs only; %q looks like a fleet run (node:id). Run it on that node.\n", id)
		return 1
	}
	in, err := loadDebriefInputs(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	d := debrief.Build(*in)
	if jsonOut {
		return emitJSON(debrief.Wrapper{Debrief: d})
	}
	fmt.Print(debrief.Render(d))
	return 0
}

func loadDebriefInputs(id string) (*debrief.Inputs, error) {
	in := &debrief.Inputs{Now: nowUTC()}
	// Pure read paths only: the normal loaders can quarantine (rename) a
	// corrupt state file, which would be a write in a read-only verb.
	st, err := agents.LoadStoreReadOnly()
	if err != nil {
		return nil, err
	}
	in.Run = st.GetRun(id)
	// The run's durable privacy label (finding kinds only), read-only.
	in.PersonalDataSent = agents.PrivacyRunLabel(id)
	if in.Run == nil {
		// Terminal runs past the live-store cap are kept in the archive.
		archived, aerr := agents.RecentArchivedRuns(0)
		in.ArchiveErr = aerr
		for _, r := range archived {
			if r != nil && r.RunID == id {
				in.Run, in.RunFromArchive = r, true
			}
		}
	}

	rcs, rerr := agents.RecentReceiptsStrict(0)
	if rerr != nil {
		in.ReceiptsErr = rerr
	}
	var reportedCost float64
	hasPlanReceipt := false
	for i := len(rcs) - 1; i >= 0; i-- {
		if rcs[i].RunID == id {
			if in.Receipt == nil {
				r := rcs[i]
				in.Receipt = &r
			}
			reportedCost += rcs[i].CostUSD
			hasPlanReceipt = hasPlanReceipt || rcs[i].Kind == "runner-plan"
		}
	}
	// New planning receipts make the reported stretches reconstructable even
	// without a hard cap. Older histories still disclose only their old data.
	if hasPlanReceipt && in.Receipt != nil && in.Receipt.CumulativeUSD == 0 {
		in.Receipt.CumulativeUSD = reportedCost
	}
	if in.Run == nil && in.Receipt == nil {
		return nil, fmt.Errorf("no run %q in the queue history or receipts.", id)
	}
	if audit := support.Path("policy_audit.jsonl"); audit != "" {
		if f, err := os.Open(audit); err == nil {
			_ = f.Close()
		} else if !os.IsNotExist(err) {
			in.AuditErr = err
		}
	}

	project := ""
	missionRef := ""
	if in.Run != nil {
		project, missionRef = in.Run.Project, in.Run.MissionRef
	} else {
		project = in.Receipt.Project
	}
	cfgs, _ := registry.Load()
	byName := func(name string) *registry.ProjectConfig {
		for i := range cfgs {
			if cfgs[i].Name == name {
				return &cfgs[i]
			}
		}
		return nil
	}
	if p := byName(project); p != nil && p.WorkingDir != "" {
		in.Registered = true
		in.Git = debrief.GitCLI{Dir: p.WorkingDir}
	}
	if ref, ok := roadmap.ParseRef(missionRef); ok {
		in.MissionProject = ref.Project
		in.Missions, in.MissionsFound = loadDebriefMissions(byName, ref.Project, registry.RoadmapSourceFor)
	}
	return in, nil
}

// loadDebriefMissions reads a project's Missions where `commandem roadmap`
// reads them: its live commandem.toml (uncommitted edits included), layered
// over a shared roadmap base. The registry entry's copy is only a materialized
// snapshot and is often stale or empty, which made Debrief claim a listed
// Mission "no longer exists". found is false whenever any part of that read
// fails (project missing, manifest unreadable, shared base unreadable), so the
// Debrief says "could not be resolved" rather than claiming removal.
func loadDebriefMissions(byName func(string) *registry.ProjectConfig, project string,
	sourceFor func(string) (string, bool, error)) (missions []registry.Mission, found bool) {
	p := byName(project)
	if p == nil || p.WorkingDir == "" {
		return nil, false
	}
	mcfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		return nil, false
	}
	missions = mcfg.Missions
	src, shared, serr := sourceFor(p.Name)
	if serr != nil {
		return nil, false
	}
	if shared {
		sp := byName(src)
		if sp == nil || sp.WorkingDir == "" {
			return nil, false
		}
		scfg, e := registry.LoadManifest(sp.WorkingDir)
		if e != nil {
			return nil, false
		}
		missions = mergeSharedMissions(scfg.Missions, missions)
	}
	return missions, true
}
