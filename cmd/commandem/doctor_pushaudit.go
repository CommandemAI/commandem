package main

// Fleet-wide wiring for internal/pushaudit: `commandem doctor` reports,
// as a non-failing signal (same posture as the idle-workbench and
// stale-fleet-node rows), any registered project whose origin/main
// advanced with no local push on record -- the exact shape of the
// 2026-10-15 / 2026-10-20 "who pushed this" mystery (CLAUDE.md).
//
// Never touches the network: pushaudit.Check reads only local history
// already produced by a previous fetch (the reflog) and the pre-push
// hook (push-audit.log).

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/pushaudit"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// pushAuditFinding is one instrumented project's push-audit result.
// ABSENCE from the list returned by sweepPushAudit is never "verified
// clean" -- it just means the instrument isn't watching that project yet
// (the hook never ran there, or the ref has no reflog). Only a PRESENT
// entry with an empty Flagged carries that claim.
type pushAuditFinding struct {
	Project    string              `json:"project"`
	Ref        string              `json:"ref"`
	FirstAudit time.Time           `json:"first_audit"`
	Considered int                 `json:"considered"`
	IgnoredOld int                 `json:"ignored_old"`
	Flagged    []pushaudit.Flagged `json:"flagged"`
}

// sweepPushAudit runs pushaudit.Check (default origin/main) once per
// PHYSICAL repo across every registered project with a git repo,
// returning one finding per repo where the instrument is ACTIVELY
// watching: push-audit.log exists there (Installed) and the ref has
// reflog history to compare against (ReflogAvailable). A repo that has
// neither is skipped silently -- the same "skip, don't nag" discipline
// doctor already applies to an optional tool that's simply never been
// set up.
//
// DEDUP (2026-10-20): every `commandem workbench` lane of a base project
// is a separate linked worktree sharing that base's git COMMON dir (a
// worktree's own .git is a FILE pointing at it, per `git worktree`'s
// design) -- so it shares the identical push-audit.log and reflog too.
// Before this dedup, sweepPushAudit ran pushaudit.Check once PER
// REGISTERED PROJECT, so a base project with N open workbench lanes
// produced N+1 near-identical findings for the one underlying repo, each
// under a different lane project name. Grouping by GitCommonDir first --
// and checking once per group -- fixes both the noise (one row per repo,
// not per lane) and the redundant git subprocess work (reflog walk +
// audit-log parse, previously repeated once per lane).
func sweepPushAudit(projects []registry.ProjectConfig) []pushAuditFinding {
	type group struct {
		commonDir string
		members   []registry.ProjectConfig
	}
	order := make([]string, 0, len(projects))
	groups := make(map[string]*group, len(projects))
	for _, p := range projects {
		wd := p.WorkingDir
		if wd == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(wd, ".git")); err != nil {
			continue
		}
		commonDir, err := pushaudit.GitCommonDir(wd)
		if err != nil || commonDir == "" {
			continue
		}
		g, ok := groups[commonDir]
		if !ok {
			g = &group{commonDir: commonDir}
			groups[commonDir] = g
			order = append(order, commonDir)
		}
		g.members = append(g.members, p)
	}

	var all []pushAuditFinding
	for _, commonDir := range order {
		base := basePushAuditProject(groups[commonDir].members)
		report, err := pushaudit.Check(base.WorkingDir)
		if err != nil || !report.Installed || !report.ReflogAvailable {
			continue
		}
		all = append(all, pushAuditFinding{
			Project:    base.Name,
			Ref:        report.Ref,
			FirstAudit: report.FirstAudit,
			Considered: report.Considered,
			IgnoredOld: report.IgnoredOld,
			Flagged:    report.Flagged,
		})
	}
	return all
}

// basePushAuditProject picks the representative project for a group of
// registered projects that share one git common dir (typically a base
// project plus zero or more of its `commandem workbench` lanes): the
// first NON-lane project (workbench.IsLaneProject), in registration
// order, so the reported name is the base repo's own registered name,
// never an agent lane's. Falls back to the first member in the group
// when every member looks like a lane (e.g. the base was unregistered
// while its lanes remain) -- a group is never dropped for want of an
// unambiguous base.
func basePushAuditProject(members []registry.ProjectConfig) registry.ProjectConfig {
	for _, p := range members {
		if !workbench.IsLaneProject(p.Tags, p.WorkingDir) {
			return p
		}
	}
	return members[0]
}

// printPushAuditFindings prints the text-mode section, but only the rows
// that actually name an uncovered advance -- an instrumented-and-clean
// project stays quiet here, matching the idle-workbench section's "only
// speak up when there's something worth clearing" posture. Disclosure of
// the clean/not-installed states lives in --json (sweepPushAudit's return
// value, nested under "push_audit"), not in this noisy default view.
func printPushAuditFindings(findings []pushAuditFinding) {
	var flagged []pushAuditFinding
	for _, f := range findings {
		if len(f.Flagged) > 0 {
			flagged = append(flagged, f)
		}
	}
	if len(flagged) == 0 {
		return
	}
	fmt.Println()
	fmt.Printf("Unaudited remote advance(s) (%d project(s)): the ref moved with no local push on record:\n", len(flagged))
	for _, f := range flagged {
		fmt.Printf("!  %-26s  %s\n", f.Project, f.Ref)
		for _, fl := range f.Flagged {
			sha := fl.SHA
			if len(sha) > 8 {
				sha = sha[:8]
			}
			fmt.Printf("   %s  %s  %s\n", fl.Time.Format(time.RFC3339), sha, fl.Subject)
			fmt.Printf("     %s\n", fl.Reason)
		}
	}
}
