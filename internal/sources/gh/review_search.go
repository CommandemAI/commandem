package gh

import (
	"context"
	"encoding/json"
	"os/exec"

	"github.com/CommandemAI/commandem/internal/sources"
	"golang.org/x/sync/semaphore"
)

// ReviewPR is a row from a GitHub CLI PR search.
type ReviewPR struct {
	Number      int                    `json:"number"`
	Title       string                 `json:"title"`
	URL         string                 `json:"url"`
	Author      struct{ Login string } `json:"author"`
	CreatedAt   string                 `json:"createdAt"`
	HeadRefName string                 `json:"headRefName"`
	BaseRefName string                 `json:"baseRefName"`
}

// ReviewLookupState distinguishes an unavailable source from a healthy empty
// result, including checkouts without a GitHub remote.
type ReviewLookupState int

const (
	ReviewLookupOK ReviewLookupState = iota
	ReviewLookupNotGitHub
	ReviewLookupFailed
	ReviewLookupCanceled
)

// A project uses two simultaneous searches, but across projects the number
// of active gh subprocesses stays within the shared source fan-out limit.
var reviewSearchSlots = semaphore.NewWeighted(int64(sources.FanoutLimit))

type reviewSearchResult struct {
	rows  []ReviewPR
	state ReviewLookupState
}

// SearchReviewPRs overlaps the two independent gh lookups. It retains the
// review-requested results first so duplicate rows are resolved identically
// regardless of which lookup finishes first. A failed leg means the project's
// result is incomplete, and callers report that state instead of showing zero.
func SearchReviewPRs(ctx context.Context, workingDir string) ([]ReviewPR, ReviewLookupState) {
	searchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	assigned := make(chan reviewSearchResult, 1)
	go func() {
		assigned <- searchReviewPRs(searchCtx, workingDir, "assignee:@me")
	}()
	requested := searchReviewPRs(searchCtx, workingDir, "review-requested:@me")
	if requested.state != ReviewLookupOK {
		cancel()
	}
	assignment := <-assigned
	if requested.state != ReviewLookupOK {
		return nil, requested.state
	}
	if assignment.state != ReviewLookupOK {
		return nil, assignment.state
	}
	return append(requested.rows, assignment.rows...), ReviewLookupOK
}

func searchReviewPRs(ctx context.Context, dir, query string) reviewSearchResult {
	if err := reviewSearchSlots.Acquire(ctx, 1); err != nil {
		return reviewSearchResult{state: ReviewLookupCanceled}
	}
	defer reviewSearchSlots.Release(1)

	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--search", query,
		"--json", "number,title,url,author,createdAt,headRefName,baseRefName", "--limit", "50")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return reviewSearchResult{state: ReviewLookupCanceled}
		}
		if noGitHubRemote(err) {
			return reviewSearchResult{state: ReviewLookupNotGitHub}
		}
		return reviewSearchResult{state: ReviewLookupFailed}
	}
	var rows []ReviewPR
	if json.Unmarshal(out, &rows) != nil {
		return reviewSearchResult{state: ReviewLookupFailed}
	}
	return reviewSearchResult{rows: rows, state: ReviewLookupOK}
}
