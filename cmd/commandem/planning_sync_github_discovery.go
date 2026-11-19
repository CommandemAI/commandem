package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
)

type githubDiscoveryResponse struct {
	SchemaVersion int                     `json:"schema_version"`
	Action        string                  `json:"action"`
	Project       string                  `json:"project"`
	Discovery     githubadapter.Discovery `json:"discovery"`
}

func cmdGitHubPlanningDiscovery(projectPattern, repository, account, profile, login string, jsonOutput bool) int {
	project, code := resolveProject(projectPattern)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var runner githubadapter.Runner = githubadapter.GHCLI{}
	if login = strings.TrimSpace(login); login != "" {
		var err error
		runner, err = githubadapter.NewAccountGHCLI(ctx, login)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: select GitHub planning discovery account:", err)
			return 1
		}
	}
	response, err := runGitHubPlanningDiscovery(ctx, runner, project.Name, repository, account, profile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: GitHub planning discovery:", err)
		return 1
	}
	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode GitHub planning discovery:", err)
			return 1
		}
		return 0
	}
	printGitHubPlanningDiscovery(response)
	return 0
}

func runGitHubPlanningDiscovery(ctx context.Context, runner githubadapter.Runner, project, repository, account, profile string) (githubDiscoveryResponse, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return githubDiscoveryResponse{}, fmt.Errorf("project identity is required")
	}
	discovery, err := githubadapter.Discover(ctx, runner, repository, account, profile)
	if err != nil {
		return githubDiscoveryResponse{}, err
	}
	return githubDiscoveryResponse{SchemaVersion: githubadapter.DiscoverySchemaVersion, Action: "discover", Project: project, Discovery: discovery}, nil
}

func printGitHubPlanningDiscovery(response githubDiscoveryResponse) {
	discovery := response.Discovery
	state := "complete"
	if discovery.Partial {
		state = "partial"
	}
	fmt.Printf("GitHub planning discovery %s for %s -> %s: %d milestones, %d linked Projects.\n", state, response.Project, discovery.Repository, len(discovery.Milestones), len(discovery.ProjectsV2))
	fmt.Printf("  Connection %s/%s; authenticated gh login %s.\n", discovery.Account, discovery.Profile, discovery.AuthenticatedLogin)
	fmt.Printf("  Issues read=%s write=%s; Milestones read=%s write=%s; Projects read=%s write=%s.\n", discovery.Issues.Read, discovery.Issues.Update, discovery.MilestoneOperations.Read, discovery.MilestoneOperations.Update, discovery.ProjectV2Operations.Read, discovery.ProjectV2Operations.Update)
	if len(discovery.Limits) > 0 {
		fmt.Printf("  Limits: %s.\n", strings.Join(discovery.Limits, ", "))
	}
	fmt.Println("Read discovery never proves write permission; unavailable Projects are not offered as Campaign destinations.")
}
