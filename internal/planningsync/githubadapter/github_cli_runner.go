package githubadapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

const maxIssueBodyBytes = 1 << 20

// CLICommand is one argv/stdin-only gh invocation. Keeping it typed makes the
// provider boundary testable without a shell, a credential value, or a live
// GitHub request.
type CLICommand struct {
	Args  []string
	Stdin []byte
}

type CLICommandResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

type CLICommandExecutor interface {
	Run(context.Context, CLICommand) (CLICommandResult, error)
}

// ExecCLICommandExecutor is the concrete gh process boundary. It is not wired
// into capability discovery: production writes remain disabled until the live
// private-repository gates explicitly promote write evidence.
type ExecCLICommandExecutor struct{}

func (ExecCLICommandExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	cmd := exec.CommandContext(ctx, "gh", command.Args...)
	cmd.Stdin = bytes.NewReader(command.Stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := CLICommandResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return result, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	return CLICommandResult{}, err
}

// CLIIdentity binds a non-secret Connection label to the login that gh must
// actually report. Profile is a Commandem Connection identity, not a token or
// configuration directory.
type CLIIdentity struct {
	Account string
	Profile string
	Login   string
}

// CLIMutationRunner updates only an existing Issue selected by an exact
// reviewed RemoteObjectRef. Construction alone grants no capability; callers
// still need separately proven write evidence to construct Adapter.
type CLIMutationRunner struct {
	executor CLICommandExecutor
	identity CLIIdentity
}

func NewCLIMutationRunner(executor CLICommandExecutor, identity CLIIdentity) (*CLIMutationRunner, error) {
	identity.Account = strings.TrimSpace(identity.Account)
	identity.Profile = strings.TrimSpace(identity.Profile)
	identity.Login = strings.TrimSpace(identity.Login)
	if executor == nil {
		return nil, errors.New("GitHub CLI command executor is required")
	}
	if identity.Account == "" || identity.Profile == "" || identity.Login == "" {
		return nil, errors.New("GitHub CLI account, Profile, and expected login are required")
	}
	return &CLIMutationRunner{executor: executor, identity: identity}, nil
}

type repositoryDocument struct {
	FullName  string `json:"full_name"`
	Private   bool   `json:"private"`
	HasIssues bool   `json:"has_issues"`
}

type issueDocument struct {
	Number        int    `json:"number"`
	NodeID        string `json:"node_id"`
	Body          string `json:"body"`
	UpdatedAt     string `json:"updated_at"`
	IsPullRequest bool   `json:"is_pull_request"`
}

type issuePatch struct {
	Title *string `json:"title,omitempty"`
	State *string `json:"state,omitempty"`
	Body  *string `json:"body,omitempty"`
}

func (r *CLIMutationRunner) RunMutation(ctx context.Context, request MutationRequest) (MutationResult, error) {
	issueNumber, err := r.validateRequest(request)
	if err != nil {
		return MutationResult{}, mutationPermanent("invalid_request", err)
	}
	login, err := r.runText(ctx, CLICommand{Args: []string{"api", "user", "--jq", ".login"}})
	if err != nil {
		return MutationResult{}, err
	}
	if login != r.identity.Login {
		return MutationResult{}, mutationPermanent("login_mismatch", errors.New("active GitHub login does not match the reviewed Connection"))
	}

	repositoryRaw, err := r.run(ctx, CLICommand{Args: []string{"api", "repos/" + request.Repository, "--jq", `{full_name:.full_name,private:.private,has_issues:.has_issues}`}})
	if err != nil {
		return MutationResult{}, err
	}
	var repository repositoryDocument
	if json.Unmarshal(repositoryRaw, &repository) != nil || !strings.EqualFold(repository.FullName, request.Repository) || !repository.Private || !repository.HasIssues {
		return MutationResult{}, mutationPermanent("repository_not_eligible", errors.New("reviewed GitHub repository is not the exact private Issues repository"))
	}

	issuePath := "repos/" + request.Repository + "/issues/" + strconv.Itoa(issueNumber)
	issueRaw, err := r.run(ctx, CLICommand{Args: []string{"api", issuePath, "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}})
	if err != nil {
		return MutationResult{}, err
	}
	issue, err := decodeExactIssue(issueRaw, issueNumber, "")
	if err != nil || issue.IsPullRequest || len(issue.Body) > maxIssueBodyBytes {
		return MutationResult{}, mutationPermanent("invalid_issue", errors.New("reviewed GitHub target is not an eligible existing Issue"))
	}

	patch, marker, err := buildIssuePatch(request, issue.Body)
	if err != nil {
		return MutationResult{}, mutationPermanent("invalid_reviewed_fields", err)
	}
	if strings.Contains(issue.Body, marker) {
		return mutationResult(issue), nil
	}
	payload, err := json.Marshal(patch)
	if err != nil {
		return MutationResult{}, mutationPermanent("invalid_patch", errors.New("GitHub Issue patch is not encodable"))
	}
	updatedRaw, err := r.run(ctx, CLICommand{Args: []string{"api", "--method", "PATCH", issuePath, "--input", "-", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, Stdin: payload})
	if err != nil {
		return MutationResult{}, err
	}
	updated, err := decodeExactIssue(updatedRaw, issueNumber, issue.NodeID)
	if err != nil || updated.IsPullRequest || !strings.Contains(updated.Body, marker) {
		return MutationResult{}, mutationPermanent("invalid_result", errors.New("GitHub CLI returned an inconsistent Issue identity"))
	}
	return mutationResult(updated), nil
}

func (r *CLIMutationRunner) validateRequest(request MutationRequest) (int, error) {
	if r == nil || r.executor == nil {
		return 0, errors.New("GitHub CLI mutation runner is required")
	}
	if request.Account != r.identity.Account || request.Profile != r.identity.Profile {
		return 0, errors.New("reviewed Connection does not match the configured GitHub CLI identity")
	}
	if request.Operation != planningsync.OperationUpdate {
		return 0, errors.New("GitHub CLI runner supports existing-Issue updates only")
	}
	owner, name, err := splitRepository(request.Repository)
	if err != nil {
		return 0, err
	}
	if !validGitHubPathPart(owner) || !validGitHubPathPart(name) {
		return 0, errors.New("GitHub repository contains unsupported path characters")
	}
	if request.SchemaVersion <= 0 || request.RemoteKind != "issue" || request.RemoteObject == nil || request.RemoteObject.RemoteKind != "issue" || request.RemoteObject.RemoteID == "" || request.RemoteObject.Source.Project == "" || request.RemoteObject.Source.ID == "" {
		return 0, errors.New("exact reviewed Issue identity is required")
	}
	issueNumber, err := strconv.Atoi(request.RemoteObject.RemoteID)
	if err != nil || issueNumber <= 0 || strconv.Itoa(issueNumber) != request.RemoteObject.RemoteID {
		return 0, errors.New("GitHub Issue identity must be a positive canonical number")
	}
	if request.Source.Project == "" || request.Source.ID == "" || request.SourceRevision == "" || request.PreviewDigest == "" || request.ReviewDigest == "" || request.IdempotencyKey == "" {
		return 0, errors.New("reviewed mutation proof is incomplete")
	}
	if len(request.Relations) != 0 {
		return 0, errors.New("GitHub Issue relation writes are not implemented")
	}
	switch request.ProjectionMode {
	case planningsync.ProjectionObject:
		if request.Source.Kind != planningsync.KindMission || request.RemoteObject.Source != request.Source || request.Container != nil || request.ContainerField != "" {
			return 0, errors.New("object projection does not target the exact reviewed Mission Issue")
		}
	case planningsync.ProjectionManagedBlock:
		if request.Source.Kind != planningsync.KindTask || request.Container == nil || request.RemoteObject.Source != *request.Container || request.ContainerField != "body" || request.Source.ID == request.Container.ID {
			return 0, errors.New("managed block does not target the exact reviewed parent Issue")
		}
	default:
		return 0, errors.New("GitHub CLI runner supports object and managed-block projections only")
	}
	return issueNumber, nil
}

func validGitHubPathPart(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func (r *CLIMutationRunner) runText(ctx context.Context, command CLICommand) (string, error) {
	raw, err := r.run(ctx, command)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(raw))
	if value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return "", mutationPermanent("invalid_response", errors.New("GitHub CLI returned an invalid scalar response"))
	}
	return value, nil
}

func (r *CLIMutationRunner) run(ctx context.Context, command CLICommand) ([]byte, error) {
	result, err := r.executor.Run(ctx, command)
	if err != nil {
		return nil, &MutationError{Kind: MutationFailureTransient, Code: "cli_unavailable", Cause: errors.New("GitHub CLI command could not start")}
	}
	if result.ExitCode != 0 {
		return nil, classifyCLIResult(result)
	}
	return append([]byte(nil), result.Stdout...), nil
}

func classifyCLIResult(result CLICommandResult) error {
	message := strings.ToLower(string(result.Stderr))
	mutation := &MutationError{Kind: MutationFailureTransient, Code: "cli_failed", Cause: errors.New("GitHub CLI command failed")}
	switch {
	case strings.Contains(message, "rate limit"), strings.Contains(message, "http 429"), strings.Contains(message, "secondary rate"):
		mutation.Kind, mutation.Code = MutationFailureRateLimit, "rate_limited"
	case strings.Contains(message, "http 401"), strings.Contains(message, "authentication"), strings.Contains(message, "not logged"):
		mutation.Kind, mutation.Code = MutationFailurePermanent, "authentication_failed"
	case strings.Contains(message, "http 403"), strings.Contains(message, "forbidden"):
		mutation.Kind, mutation.Code = MutationFailurePermanent, "permission_denied"
	case strings.Contains(message, "http 404"), strings.Contains(message, "not found"):
		mutation.Kind, mutation.Code = MutationFailurePermanent, "target_not_found"
	case strings.Contains(message, "http 409"), strings.Contains(message, "http 422"), strings.Contains(message, "validation failed"):
		mutation.Kind, mutation.Code = MutationFailurePermanent, "validation_failed"
	case strings.Contains(message, "http 500"), strings.Contains(message, "http 502"), strings.Contains(message, "http 503"), strings.Contains(message, "http 504"):
		mutation.Kind, mutation.Code = MutationFailureTransient, "server_error"
	}
	return mutation
}

func buildIssuePatch(request MutationRequest, body string) (issuePatch, string, error) {
	marker := operationMarker(request)
	if request.ProjectionMode == planningsync.ProjectionManagedBlock {
		updatedBody, err := upsertTaskManagedBlock(body, request, marker)
		if err != nil {
			return issuePatch{}, "", err
		}
		return issuePatch{Body: &updatedBody}, marker, nil
	}
	patch := issuePatch{}
	for _, write := range request.Writes {
		switch write.RemoteField {
		case "title":
			if patch.Title != nil || write.Value == "" || len(write.Value) > 256 || strings.ContainsAny(write.Value, "\r\n\x00") {
				return issuePatch{}, "", errors.New("reviewed Issue title is invalid or duplicated")
			}
			value := write.Value
			patch.Title = &value
		case "state":
			if patch.State != nil || write.Value != "open" && write.Value != "closed" {
				return issuePatch{}, "", errors.New("reviewed Issue state is invalid or duplicated")
			}
			value := write.Value
			patch.State = &value
		default:
			return issuePatch{}, "", errors.New("reviewed Issue field is not implemented")
		}
	}
	if patch.Title == nil && patch.State == nil {
		return issuePatch{}, "", errors.New("reviewed Issue update has no supported fields")
	}
	updatedBody, err := upsertOperationMarker(body, request, marker)
	if err != nil {
		return issuePatch{}, "", err
	}
	patch.Body = &updatedBody
	return patch, marker, nil
}

func upsertTaskManagedBlock(body string, request MutationRequest, marker string) (string, error) {
	var label, checked, order string
	seen := map[string]bool{}
	for _, write := range request.Writes {
		if seen[write.RemoteField] {
			return "", errors.New("reviewed Task field is duplicated")
		}
		seen[write.RemoteField] = true
		switch write.RemoteField {
		case "checklist_label":
			label = write.Value
		case "checked":
			checked = write.Value
		case "checklist_order":
			order = write.Value
		default:
			return "", errors.New("reviewed Task field is not implemented")
		}
	}
	if label == "" || len(label) > 1024 || strings.ContainsAny(label, "\r\n\x00") || strings.Contains(label, "<!--") {
		return "", errors.New("reviewed Task label is invalid")
	}
	orderValue, err := strconv.Atoi(order)
	if err != nil || orderValue <= 0 || strconv.Itoa(orderValue) != order {
		return "", errors.New("reviewed Task order is invalid")
	}
	box, stateMarker := "[ ]", ""
	switch checked {
	case "true", "done":
		box = "[x]"
	case "false", "pending":
	case "ask":
		stateMarker = " <!-- commandem:ask -->"
	case "skip":
		stateMarker = " <!-- commandem:skip -->"
	default:
		return "", errors.New("reviewed Task checked value is invalid")
	}
	token := sourceToken(request.Source)
	start := "<!-- >>> commandem planning task " + token + " >>> -->"
	end := "<!-- <<< commandem planning task " + token + " <<< -->"
	block := start + "\n- " + box + " " + label + stateMarker + "\n<!-- commandem planning order " + order + " -->\n" + marker + "\n" + end
	return upsertBoundedBlock(body, start, end, block)
}

func upsertOperationMarker(body string, request MutationRequest, marker string) (string, error) {
	prefix := "<!-- commandem planning mutation " + sourceToken(request.Source) + " "
	start := strings.Index(body, prefix)
	if start < 0 {
		return appendBodyBlock(body, marker), nil
	}
	if strings.Count(body, prefix) != 1 {
		return "", errors.New("Issue body has ambiguous Commandem mutation markers")
	}
	end := strings.Index(body[start:], " -->")
	if end < 0 {
		return "", errors.New("Issue body has a malformed Commandem mutation marker")
	}
	end = start + end + len(" -->")
	return body[:start] + marker + body[end:], nil
}

func upsertBoundedBlock(body, start, end, replacement string) (string, error) {
	startCount, endCount := strings.Count(body, start), strings.Count(body, end)
	if startCount == 0 && endCount == 0 {
		return appendBodyBlock(body, replacement), nil
	}
	if startCount != 1 || endCount != 1 {
		return "", errors.New("Issue body has ambiguous Commandem managed-block markers")
	}
	startAt, endAt := strings.Index(body, start), strings.Index(body, end)
	if startAt < 0 || endAt < startAt {
		return "", errors.New("Issue body has malformed Commandem managed-block markers")
	}
	endAt += len(end)
	return body[:startAt] + replacement + body[endAt:], nil
}

func appendBodyBlock(body, block string) string {
	if body == "" {
		return block
	}
	separator := "\n\n"
	if strings.HasSuffix(body, "\n\n") {
		separator = ""
	} else if strings.HasSuffix(body, "\n") {
		separator = "\n"
	}
	return body + separator + block
}

func operationMarker(request MutationRequest) string {
	digest := sha256.Sum256([]byte(request.IdempotencyKey))
	return "<!-- commandem planning mutation " + sourceToken(request.Source) + " sha256:" + hex.EncodeToString(digest[:]) + " -->"
}

func sourceToken(source planningsync.ObjectRef) string {
	digest := sha256.Sum256([]byte(source.Project + "\x00" + string(source.Kind) + "\x00" + source.ID))
	return hex.EncodeToString(digest[:12])
}

func decodeExactIssue(raw []byte, number int, nodeID string) (issueDocument, error) {
	var issue issueDocument
	if err := json.Unmarshal(raw, &issue); err != nil || issue.Number != number || issue.NodeID == "" || issue.UpdatedAt == "" || nodeID != "" && issue.NodeID != nodeID {
		return issueDocument{}, errors.New("GitHub CLI returned an invalid Issue response")
	}
	return issue, nil
}

func mutationResult(issue issueDocument) MutationResult {
	return MutationResult{RemoteID: strconv.Itoa(issue.Number), RemoteRevision: "github-issue:" + issue.NodeID + "@" + issue.UpdatedAt}
}

func mutationPermanent(code string, cause error) error {
	return &MutationError{Kind: MutationFailurePermanent, Code: code, Cause: cause}
}

var _ MutationRunner = (*CLIMutationRunner)(nil)
var _ CLICommandExecutor = ExecCLICommandExecutor{}
