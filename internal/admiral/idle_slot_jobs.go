package admiral

import (
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// IdleSlotJobOwners returns exact live addresses for active jobs. A request
// made by a known lane takes precedence over a workbench inference.
func IdleSlotJobOwners(jobs []buildslot.Job, lanes []chatlanes.Entry, boards []*squadron.Squadron, workbenches map[string]string,
	processMatches func(int, string) bool) map[string]bool {
	owners := make(map[string]bool)
	byAddress := make(map[string]string)
	sessions := make(map[string]string)
	byWorkbench := make(map[string]map[string]bool)
	addWorkbench := func(dir, address string) {
		if !filepath.IsAbs(dir) {
			return
		}
		dir = filepath.Clean(dir)
		if byWorkbench[dir] == nil {
			byWorkbench[dir] = make(map[string]bool)
		}
		byWorkbench[dir][address] = true
	}
	for _, lane := range lanes {
		if lane.Project == nil || lane.Address == nil || *lane.Address == "" || !laneid.MatchesProcess(lane, processMatches) {
			continue
		}
		project, address := *lane.Project, *lane.Address
		byAddress[address] = project
		if lane.SessionID != nil {
			sessions[address] = *lane.SessionID
		}
		addWorkbench(workbenches[project], address)
	}
	for _, board := range boards {
		if board == nil || board.Closed() {
			continue
		}
		for _, member := range board.Members {
			if !member.Dismissed && member.Live() && member.SessionID != "" && sessions[member.ChatAddress] == member.SessionID {
				addWorkbench(member.WorkbenchDir, member.ChatAddress)
			}
		}
	}
	for _, job := range jobs {
		if job.State != buildslot.JobQueued && job.State != buildslot.JobRunning {
			continue
		}
		if job.NotifyAddress != "" {
			if project, live := byAddress[job.NotifyAddress]; live && (job.NotifyProject == "" || job.NotifyProject == project) {
				owners[job.NotifyAddress] = true
			}
			continue
		}
		if !filepath.IsAbs(job.CWD) {
			continue
		}
		for dir := filepath.Clean(job.CWD); ; dir = filepath.Dir(dir) {
			if addresses, found := byWorkbench[dir]; found {
				if len(addresses) == 1 {
					for address := range addresses {
						owners[address] = true
					}
				}
				break
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return owners
}
