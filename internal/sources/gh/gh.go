// Package gh contributes per-project GitHub state (open PRs, MyOpenPRs,
// AwaitingMyReview) to polaris's project view. Operates as an
// augmentation source over the beacon-provided working_dir list. Each
// directory is inspected in its own goroutine; non-github repos or
// auth failures are silently skipped so one bad repo doesn't kill the
// fan-out.
package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

// Fetch inspects each working_dir; for those that are GitHub-hosted
// git repos, runs `gh pr list --state=open --json ...` and returns the
// parsed state keyed by working_dir. Pass the current gh user (from
// CurrentUser) so per-PR author + reviewer counts can be tallied.
//
// Per-repo errors are logged to stderr and skipped, not returned, so
// a single broken repo doesn't kill the whole fan-out.
func Fetch(ctx context.Context, workingDirs []string, currentUser string) map[string]project.GHStatus {
	results := make(map[string]project.GHStatus, len(workingDirs))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, dir := range workingDirs {
		wg.Add(1)
		go func(d string) {
			defer wg.Done()
			gs, ok := inspect(ctx, d, currentUser)
			if !ok {
				return
			}
			mu.Lock()
			results[d] = gs
			mu.Unlock()
		}(dir)
	}
	wg.Wait()
	return results
}

// Available reports whether `gh` is on PATH and currently authenticated.
// Used by main.go to decide whether to add gh to the source fan-out.
func Available() bool {
	if _, err := exec.LookPath("gh"); err != nil {
		return false
	}
	cmd := exec.Command("gh", "auth", "status")
	cmd.Stderr = nil
	cmd.Stdout = nil
	return cmd.Run() == nil
}

// CurrentUser returns the gh-authenticated user login (e.g., "Scarcrux"),
// or "" if gh isn't authed or the call fails. Cheaper than a full
// `gh auth status` parse: one API call returning a single field.
func CurrentUser(ctx context.Context) string {
	cmd := exec.CommandContext(ctx, "gh", "api", "user", "--jq", ".login")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type prRow struct {
	Number         int            `json:"number"`
	Title          string         `json:"title"`
	Author         ghUserOrTeam   `json:"author"`
	ReviewRequests []ghUserOrTeam `json:"reviewRequests"`
}

type ghUserOrTeam struct {
	Login string `json:"login"`
}

func inspect(ctx context.Context, dir, me string) (project.GHStatus, bool) {
	cmd := exec.CommandContext(ctx, "gh", "pr", "list",
		"--state=open",
		"--json", "number,title,author,reviewRequests",
		"--limit", "50")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		// Most common reasons: not a github repo, no remote, auth scope
		// missing. Silently skip — polaris doesn't want to spam stderr
		// for every non-github project in the working set.
		return project.GHStatus{}, false
	}
	var rows []prRow
	if err := json.Unmarshal(out, &rows); err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: gh source: %s: parse error: %v\n", dir, err)
		return project.GHStatus{}, false
	}
	gs := project.GHStatus{FetchedAt: time.Now()}
	for _, pr := range rows {
		gs.OpenPRs++
		if me != "" && pr.Author.Login == me {
			gs.MyOpenPRs++
		}
		if me != "" {
			for _, rr := range pr.ReviewRequests {
				if rr.Login == me {
					gs.AwaitingMyReview++
					break
				}
			}
		}
	}
	return gs, true
}
