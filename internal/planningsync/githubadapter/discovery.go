// Package githubadapter implements GitHub-specific discovery and mapping at
// the edge of the provider-neutral Planning Sync contract.
package githubadapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

const DiscoverySchemaVersion = 1

type Support string

const (
	Supported   Support = "supported"
	Unavailable Support = "unavailable"
	Unknown     Support = "unknown"
)

type Operations struct {
	Read   Support `json:"read"`
	Create Support `json:"create"`
	Update Support `json:"update"`
	Delete Support `json:"delete"`
	Reason string  `json:"reason,omitempty"`
}

type Milestone struct {
	Number int    `json:"number"`
	NodeID string `json:"node_id"`
	Title  string `json:"title"`
	State  string `json:"state"`
	URL    string `json:"url,omitempty"`
}

type ProjectV2 struct {
	NodeID string `json:"node_id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Owner  string `json:"owner"`
	Public bool   `json:"public"`
	URL    string `json:"url,omitempty"`
}

type CampaignDestination struct {
	Kind      string `json:"kind"`
	RemoteID  string `json:"remote_id,omitempty"`
	Title     string `json:"title"`
	Container string `json:"container,omitempty"`
}

type Discovery struct {
	SchemaVersion        int                   `json:"schema_version"`
	Provider             string                `json:"provider"`
	Repository           string                `json:"repository"`
	Account              string                `json:"account"`
	Profile              string                `json:"profile"`
	AuthenticationSource string                `json:"authentication_source"`
	AuthenticatedLogin   string                `json:"authenticated_login"`
	Private              *bool                 `json:"private,omitempty"`
	IssuesEnabled        *bool                 `json:"issues_enabled,omitempty"`
	Issues               Operations            `json:"issues"`
	MilestoneOperations  Operations            `json:"milestone_operations"`
	ProjectV2Operations  Operations            `json:"project_v2_operations"`
	Milestones           []Milestone           `json:"milestones"`
	ProjectsV2           []ProjectV2           `json:"projects_v2"`
	CampaignDestinations []CampaignDestination `json:"campaign_destinations"`
	Partial              bool                  `json:"partial"`
	Limits               []string              `json:"limits"`
	EvidenceRevision     string                `json:"evidence_revision"`
}

type CampaignMapping struct {
	CampaignID       string `json:"campaign_id"`
	DestinationKind  string `json:"destination_kind"`
	RemoteID         string `json:"remote_id,omitempty"`
	EvidenceRevision string `json:"evidence_revision"`
}

type Runner interface {
	Run(context.Context, ...string) ([]byte, error)
}

type GHCLI struct{}

func (GHCLI) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("GitHub capability query failed")
	}
	return out, nil
}

const projectQuery = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){nameWithOwner isPrivate hasIssuesEnabled projectsV2(first:100,minPermissionLevel:READ){nodes{id number title url public owner{... on Organization{login} ... on User{login}}} pageInfo{hasNextPage}}}}`

func Discover(ctx context.Context, runner Runner, repository, account, profile string) (Discovery, error) {
	if runner == nil {
		return Discovery{}, errors.New("GitHub discovery runner is required")
	}
	owner, name, err := splitRepository(repository)
	if err != nil {
		return Discovery{}, err
	}
	account, profile = strings.TrimSpace(account), strings.TrimSpace(profile)
	if account == "" || profile == "" {
		return Discovery{}, errors.New("GitHub account and Profile are required")
	}
	report := Discovery{
		SchemaVersion: DiscoverySchemaVersion, Provider: "github", Repository: repository,
		Account: account, Profile: profile, AuthenticationSource: "gh_cli_current", Milestones: []Milestone{}, ProjectsV2: []ProjectV2{}, Limits: []string{},
		Issues:              Operations{Read: Unknown, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "repository discovery unavailable"},
		MilestoneOperations: Operations{Read: Unavailable, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "milestone discovery unavailable"},
		ProjectV2Operations: Operations{Read: Unavailable, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "Projects query unavailable"},
	}
	identityRaw, identityErr := runner.Run(ctx, "api", "user", "--jq", ".login")
	if identityErr != nil || strings.TrimSpace(string(identityRaw)) == "" {
		return Discovery{}, errors.New("GitHub CLI authentication identity is unavailable")
	}
	report.AuthenticatedLogin = strings.TrimSpace(string(identityRaw))
	if bound, ok := runner.(interface{ verifiedGitHubLogin() string }); ok {
		if !strings.EqualFold(report.AuthenticatedLogin, bound.verifiedGitHubLogin()) {
			return Discovery{}, errors.New("GitHub discovery identity does not match the selected stored account")
		}
		report.AuthenticationSource = "gh_cli_stored_account"
	}

	projectRaw, projectErr := runner.Run(ctx, "api", "graphql", "-F", "owner="+owner, "-F", "name="+name, "-f", "query="+projectQuery)
	if projectErr != nil {
		report.Partial = true
		report.Limits = append(report.Limits, "projects_v2_discovery_failed")
	} else if err := decodeProjects(projectRaw, repository, &report); err != nil {
		report.Partial = true
		report.Limits = append(report.Limits, "projects_v2_response_invalid")
	}

	milestoneRaw, milestoneErr := runner.Run(ctx, "api", "repos/"+repository+"/milestones?state=all&per_page=100")
	if milestoneErr != nil {
		report.Partial = true
		report.Limits = append(report.Limits, "milestone_discovery_failed")
	} else if err := decodeMilestones(milestoneRaw, &report); err != nil {
		report.Partial = true
		report.Limits = append(report.Limits, "milestone_response_invalid")
	}

	buildDestinations(&report)
	report.EvidenceRevision = discoveryDigest(report)
	return report, nil
}

func decodeProjects(raw []byte, repository string, report *Discovery) error {
	var payload struct {
		Errors []json.RawMessage `json:"errors"`
		Data   struct {
			Repository *struct {
				NameWithOwner    string `json:"nameWithOwner"`
				IsPrivate        *bool  `json:"isPrivate"`
				HasIssuesEnabled *bool  `json:"hasIssuesEnabled"`
				ProjectsV2       *struct {
					Nodes []struct {
						ID     string `json:"id"`
						Number int    `json:"number"`
						Title  string `json:"title"`
						URL    string `json:"url"`
						Public *bool  `json:"public"`
						Owner  struct {
							Login string `json:"login"`
						} `json:"owner"`
					} `json:"nodes"`
					PageInfo *struct {
						HasNextPage *bool `json:"hasNextPage"`
					} `json:"pageInfo"`
				} `json:"projectsV2"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload.Errors) != 0 || payload.Data.Repository == nil || !strings.EqualFold(payload.Data.Repository.NameWithOwner, repository) {
		return errors.New("invalid repository Projects response")
	}
	repo := payload.Data.Repository
	if repo.IsPrivate == nil || repo.HasIssuesEnabled == nil || repo.ProjectsV2 == nil || repo.ProjectsV2.Nodes == nil || len(repo.ProjectsV2.Nodes) > 100 || repo.ProjectsV2.PageInfo == nil || repo.ProjectsV2.PageInfo.HasNextPage == nil {
		return errors.New("incomplete repository Projects evidence")
	}
	// Publish only after every selected field and row has been validated.
	// Otherwise a malformed trailing row leaves earlier destinations marked
	// readable, even though Discover records this response as invalid.
	projects := make([]ProjectV2, 0, len(repo.ProjectsV2.Nodes))
	seenIDs, seenNumbers := map[string]bool{}, map[string]bool{}
	for _, item := range repo.ProjectsV2.Nodes {
		numberKey := strings.ToLower(item.Owner.Login) + "/" + strconv.Itoa(item.Number)
		if strings.TrimSpace(item.ID) == "" || item.Number <= 0 || strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Owner.Login) == "" || item.Public == nil || seenIDs[item.ID] || seenNumbers[numberKey] {
			return errors.New("invalid or duplicate linked Project identity")
		}
		seenIDs[item.ID], seenNumbers[numberKey] = true, true
		projects = append(projects, ProjectV2{NodeID: item.ID, Number: item.Number, Title: item.Title, Owner: item.Owner.Login, Public: *item.Public, URL: item.URL})
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].NodeID < projects[j].NodeID })
	report.Private = boolPtr(*repo.IsPrivate)
	report.IssuesEnabled = boolPtr(*repo.HasIssuesEnabled)
	if *repo.HasIssuesEnabled {
		report.Issues = Operations{Read: Supported, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "read observed; write permission not proven by discovery"}
	} else {
		report.Issues = Operations{Read: Unavailable, Create: Unavailable, Update: Unavailable, Delete: Unavailable, Reason: "repository has Issues disabled"}
	}
	report.ProjectV2Operations = Operations{Read: Supported, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "linked Projects readable; write permission not proven by discovery"}
	report.ProjectsV2 = projects
	if *repo.ProjectsV2.PageInfo.HasNextPage {
		report.Partial = true
		report.Limits = append(report.Limits, "projects_v2_truncated_at_100")
	}
	return nil
}

func decodeMilestones(raw []byte, report *Discovery) error {
	var rows []struct {
		Number int    `json:"number"`
		NodeID string `json:"node_id"`
		Title  string `json:"title"`
		State  string `json:"state"`
		URL    string `json:"html_url"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	if rows == nil || len(rows) > 100 {
		return errors.New("incomplete or oversized milestone page")
	}
	milestones := make([]Milestone, 0, len(rows))
	seenIDs, seenNumbers := map[string]bool{}, map[int]bool{}
	for _, row := range rows {
		if row.Number <= 0 || strings.TrimSpace(row.NodeID) == "" || strings.TrimSpace(row.Title) == "" || row.State != "open" && row.State != "closed" || seenIDs[row.NodeID] || seenNumbers[row.Number] {
			return errors.New("invalid milestone identity")
		}
		seenIDs[row.NodeID], seenNumbers[row.Number] = true, true
		milestones = append(milestones, Milestone{Number: row.Number, NodeID: row.NodeID, Title: row.Title, State: row.State, URL: row.URL})
	}
	sort.Slice(milestones, func(i, j int) bool { return milestones[i].Number < milestones[j].Number })
	report.Milestones = milestones
	report.MilestoneOperations = Operations{Read: Supported, Create: Unknown, Update: Unknown, Delete: Unknown, Reason: "read observed; write permission not proven by discovery"}
	if len(rows) == 100 {
		report.Partial = true
		report.Limits = append(report.Limits, "milestones_may_be_truncated_at_100")
	}
	return nil
}

func buildDestinations(report *Discovery) {
	report.CampaignDestinations = []CampaignDestination{{Kind: "local_only", Title: "Local only"}}
	if report.MilestoneOperations.Read == Supported {
		for _, item := range report.Milestones {
			report.CampaignDestinations = append(report.CampaignDestinations, CampaignDestination{Kind: "milestone", RemoteID: strconv.Itoa(item.Number), Title: item.Title, Container: report.Repository})
		}
	}
	if report.ProjectV2Operations.Read == Supported {
		for _, item := range report.ProjectsV2 {
			report.CampaignDestinations = append(report.CampaignDestinations, CampaignDestination{Kind: "project_v2", RemoteID: item.NodeID, Title: item.Title, Container: item.Owner})
		}
	}
	sort.SliceStable(report.CampaignDestinations[1:], func(i, j int) bool {
		left, right := report.CampaignDestinations[i+1], report.CampaignDestinations[j+1]
		return left.Kind+"\x00"+left.Title+"\x00"+left.RemoteID < right.Kind+"\x00"+right.Title+"\x00"+right.RemoteID
	})
	sort.Strings(report.Limits)
}

func ValidateCampaignMapping(discovery Discovery, mapping CampaignMapping) error {
	if strings.TrimSpace(mapping.CampaignID) == "" || mapping.EvidenceRevision == "" || mapping.EvidenceRevision != discovery.EvidenceRevision || mapping.EvidenceRevision != discoveryDigest(discovery) {
		return errors.New("Campaign mapping does not match the exact discovery evidence")
	}
	for _, option := range discovery.CampaignDestinations {
		if option.Kind == mapping.DestinationKind && option.RemoteID == mapping.RemoteID {
			return nil
		}
	}
	return fmt.Errorf("Campaign destination %q is not available in the discovered capability set", mapping.DestinationKind)
}

func discoveryDigest(report Discovery) string {
	report.EvidenceRevision = ""
	raw, _ := json.Marshal(report)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func splitRepository(repository string) (string, string, error) {
	repository = strings.TrimSpace(repository)
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repository, " \t\r\n") || strings.HasSuffix(repository, ".git") {
		return "", "", errors.New("GitHub repository must be the exact owner/repo identity")
	}
	return parts[0], parts[1], nil
}

func boolPtr(value bool) *bool { return &value }
