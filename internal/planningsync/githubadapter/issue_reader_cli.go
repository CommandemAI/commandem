package githubadapter

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

// CLIIssueReader has no mutation method. Account must name the expected login;
// an arbitrary Connection alias cannot prove which active gh account it means.
type CLIIssueReader struct {
	executor CLICommandExecutor
	identity CLIIdentity
}

func NewCLIIssueReader(executor CLICommandExecutor, identity CLIIdentity) (*CLIIssueReader, error) {
	if executor == nil || identity.Account == "" || identity.Profile == "" || identity.Profile != strings.TrimSpace(identity.Profile) ||
		!validGitHubPathPart(identity.Login) || identity.Account != identity.Login {
		return nil, errors.New("Mission polling requires an exact account/login and Profile")
	}
	return &CLIIssueReader{executor: executor, identity: identity}, nil
}

// Only this reader's final resource GET can produce request-bound evidence.
// The process result cannot establish deletion, HTTP status or access cause.
// Neither error retains transport text, response bytes or an underlying cause.
var errMissionGETProcessFailed = errors.New("Mission polling GitHub GET failed")

// errMissionRateLimited is get()'s OWN classification of a failed GET,
// parallel to errMissionGETProcessFailed: a more specific, evidence-based
// signal that stays request-UNbound until the caller (ReadIssue) wraps it,
// exactly like errMissionGETProcessFailed is today. It applies uniformly to
// all three bounded GETs (login/repository/issue), not only the final one.
var errMissionRateLimited = errors.New("Mission polling GitHub GET rate limited")

// missionPollRateLimited mirrors classifyCLIResult's rate-limit substrings
// (github_cli_runner.go, the already-reviewed mutation-path classifier) for
// the read path. Only a CLASSIFICATION crosses this boundary -- the raw
// stderr text itself never becomes part of any sentinel or diagnostic.
func missionPollRateLimited(stderr []byte) bool {
	message := strings.ToLower(string(stderr))
	return strings.Contains(message, "rate limit") || strings.Contains(message, "http 429") || strings.Contains(message, "secondary rate")
}

type issueReadUnavailableError struct {
	request IssueReadRequest
}

func (*issueReadUnavailableError) Error() string { return ErrMissionIssueReadUnavailable.Error() }

// missionRepositoryForkError is request-bound like issueReadUnavailableError
// (see PreviewMissionPoll): only this reader's own successful repository
// decode for THIS exact request can produce it, so a differently-targeted
// or fabricated claim cannot be admitted as fork evidence. It is a disclosed
// POLICY refusal, not resource-unavailable or identity evidence, and it
// carries no remote field values.
type missionRepositoryForkError struct {
	request IssueReadRequest
}

func (*missionRepositoryForkError) Error() string { return ErrMissionRepositoryIsFork.Error() }

const missionRepositoryReadQuery = `{full_name:.full_name,private:.private,fork:.fork,has_issues:.has_issues}`
const missionIssueReadQuery = `{number:.number,node_id:.node_id,url:.url,title:.title,state:.state,updated_at:.updated_at,is_pull_request:has("pull_request")}`

func (r *CLIIssueReader) ReadIssue(ctx context.Context, request IssueReadRequest) (IssueObservation, error) {
	var zero IssueObservation
	owner, name, err := splitRepository(request.Repository)
	number, numberErr := strconv.Atoi(request.Object.RemoteID)
	if r == nil || r.executor == nil || err != nil || !validGitHubPathPart(owner) || !validGitHubPathPart(name) ||
		numberErr != nil || number < 1 || strconv.Itoa(number) != request.Object.RemoteID ||
		request.Connection.Provider != Provider || request.Connection.Endpoint != "" ||
		request.Connection.Account != r.identity.Account || request.Connection.Profile != r.identity.Profile ||
		request.Object.RemoteKind != "issue" || request.Object.Source.Kind != planningsync.KindMission ||
		request.Object.Source.Project == "" || request.Object.Source.ID == "" {
		return zero, errors.New("Mission polling Issue read identity is invalid")
	}
	login, err := r.get(ctx, "user", ".login")
	if err != nil {
		if err == errMissionRateLimited {
			return zero, &missionRateLimitedError{request: request}
		}
		return zero, errors.New("Mission polling could not verify the active GitHub login")
	}
	// The GET itself succeeded: a reported login that disagrees with the
	// saved account is a genuine, request-bound identity disagreement, not
	// process-failure evidence.
	if strings.TrimSpace(string(login)) != r.identity.Login {
		return zero, &loginMismatchError{request: request}
	}
	raw, err := r.get(ctx, "repos/"+request.Repository, missionRepositoryReadQuery)
	if err != nil {
		if err == errMissionRateLimited {
			return zero, &missionRateLimitedError{request: request}
		}
		return zero, err
	}
	var repository struct {
		FullName  string `json:"full_name"`
		Private   *bool  `json:"private"`
		Fork      *bool  `json:"fork"`
		HasIssues *bool  `json:"has_issues"`
	}
	// Visibility is deliberately NOT restricted here: this reader only GETs
	// already-remote-visible fields back for comparison, so unlike the
	// mutation path (github_cli_runner.go, which writes local Mission content
	// outward and must not downgrade a private source to a public destination)
	// a read carries no privacy/visibility-downgrade risk. Both private and
	// public repositories are therefore eligible for polling.
	if decodeMissionReadProjection(raw, &repository, "full_name", "private", "fork", "has_issues") != nil || !strings.EqualFold(repository.FullName, request.Repository) ||
		repository.Private == nil || repository.Fork == nil || repository.HasIssues == nil || !*repository.HasIssues {
		return zero, errors.New("Mission polling requires the exact Issues-enabled repository")
	}
	// A fork's Issues can be a tracker fully disconnected from the repository
	// the binding's owner actually intends (GitHub disables Issues on most
	// forks by default; an enabled fork tracker still is not the canonical
	// upstream everyone else sees). Refuse it, but as its own disclosed
	// reason distinct from "wrong repository" -- a policy refusal, not
	// resource-unavailable or identity evidence, and it carries no remote
	// field values.
	if *repository.Fork {
		return zero, &missionRepositoryForkError{request: request}
	}
	raw, err = r.get(ctx, "repos/"+request.Repository+"/issues/"+strconv.Itoa(number), missionIssueReadQuery)
	if err != nil {
		if err == errMissionRateLimited {
			return zero, &missionRateLimitedError{request: request}
		}
		if err == errMissionGETProcessFailed {
			return zero, &issueReadUnavailableError{request: request}
		}
		return zero, err
	}
	var issue struct {
		Number        int    `json:"number"`
		NodeID        string `json:"node_id"`
		URL           string `json:"url"`
		Title         string `json:"title"`
		State         string `json:"state"`
		UpdatedAt     string `json:"updated_at"`
		IsPullRequest *bool  `json:"is_pull_request"`
	}
	// The requested endpoint can redirect. A stable node/number is insufficient
	// evidence of the repository that actually returned this resource.
	expectedURL := "https://api.github.com/repos/" + request.Repository + "/issues/" + strconv.Itoa(number)
	if decodeMissionReadProjection(raw, &issue, "number", "node_id", "url", "title", "state", "updated_at", "is_pull_request") != nil || issue.Number != number || issue.IsPullRequest == nil || *issue.IsPullRequest ||
		!strings.EqualFold(issue.URL, expectedURL) {
		return zero, errors.New("Mission polling response is not the exact existing Issue")
	}
	remote := IssueObservation{IssueReadRequest: request, NodeID: issue.NodeID, Revision: issue.UpdatedAt,
		Title: issue.Title, State: issue.State}
	if err := validateIssueObservation(request, remote); err != nil {
		return zero, err
	}
	return remote, nil
}

func (r *CLIIssueReader) get(ctx context.Context, path, query string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, errors.New("Mission polling read interrupted")
	}
	// Empty Connection.Endpoint denotes github.com. An inherited GH_HOST
	// must not retarget this exact saved identity to an enterprise server.
	result, err := r.executor.Run(ctx, CLICommand{Args: []string{"api", "--hostname", "github.com", "--method", "GET", path, "--jq", query}})
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCLIReadCaptureIncomplete) {
		return nil, errors.New("Mission polling read interrupted")
	}
	// Size/identity uncertainty must not become resource unavailability, even
	// when the same process also failed. Reject oversized captured streams.
	if errors.Is(err, ErrCLIReadOutputTooLarge) || len(result.Stdout) > 1<<20 || len(result.Stderr) > 1<<20 {
		return nil, errors.New("Mission polling GitHub GET output is oversized")
	}
	if err != nil || result.ExitCode != 0 {
		if missionPollRateLimited(result.Stderr) {
			return nil, errMissionRateLimited
		}
		return nil, errMissionGETProcessFailed
	}
	return result.Stdout, nil
}
