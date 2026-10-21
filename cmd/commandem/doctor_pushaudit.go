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

// sweepPushAudit runs pushaudit.Check (default origin/main) across every
// registered project with a git repo, returning one finding per project
// where the instrument is ACTIVELY watching: push-audit.log exists there
// (Installed) and the ref has reflog history to compare against
// (ReflogAvailable). A project that has neither is skipped silently --
// the same "skip, don't nag" discipline doctor already applies to an
// optional tool that's simply never been set up.
func sweepPushAudit(projects []registry.ProjectConfig) []pushAuditFinding {
	var all []pushAuditFinding
	for _, p := range projects {
		wd := p.WorkingDir
		if wd == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(wd, ".git")); err != nil {
			continue
		}
		report, err := pushaudit.Check(wd)
		if err != nil || !report.Installed || !report.ReflogAvailable {
			continue
		}
		all = append(all, pushAuditFinding{
			Project:    p.Name,
			Ref:        report.Ref,
			FirstAudit: report.FirstAudit,
			Considered: report.Considered,
			IgnoredOld: report.IgnoredOld,
			Flagged:    report.Flagged,
		})
	}
	return all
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
