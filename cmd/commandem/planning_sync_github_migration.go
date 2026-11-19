package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githublegacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

const githubMigrationSchemaVersion = 1

type githubMigrationResponse struct {
	SchemaVersion int                       `json:"schema_version"`
	Action        string                    `json:"action"`
	Plan          githublegacy.Plan         `json:"plan"`
	Applied       *githublegacy.ApplyReport `json:"applied,omitempty"`
}

// cmdGitHubPlanningMigration imports only the shipped Mission-to-Issue
// identity and reconciliation stamps into the shared Planning store. Preview
// is the default and performs no write. Apply changes only local binding state;
// it never contacts GitHub or changes commandem.toml.
func cmdGitHubPlanningMigration(projectPattern, repository, account, profile, credentialRef string, apply, jsonOutput bool) int {
	project, code := resolveProject(projectPattern)
	if code != 0 {
		return code
	}
	response, err := runGitHubPlanningMigration(project.Name, project.WorkingDir, repository, account, profile, credentialRef, apply, collabsync.DefaultOperationsStore())
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: GitHub planning migration:", err)
		return 1
	}
	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode GitHub planning migration:", err)
			return 1
		}
		return 0
	}
	printGitHubPlanningMigration(response)
	return 0
}

func runGitHubPlanningMigration(project, workingDir, repository, account, profile, credentialRef string, apply bool, store *collabsync.OperationsStore) (githubMigrationResponse, error) {
	project = strings.TrimSpace(project)
	repository = strings.TrimSpace(repository)
	account = strings.TrimSpace(account)
	profile = strings.TrimSpace(profile)
	credentialRef = strings.TrimSpace(credentialRef)
	if project == "" || strings.TrimSpace(workingDir) == "" {
		return githubMigrationResponse{}, fmt.Errorf("project identity and working directory are required")
	}
	if repository == "" {
		return githubMigrationResponse{}, fmt.Errorf("--github-repository owner/repo is required because legacy Issue numbers are not globally unique")
	}
	if account == "" || profile == "" {
		return githubMigrationResponse{}, fmt.Errorf("GitHub connection account and Profile are required")
	}
	if store == nil {
		return githubMigrationResponse{}, fmt.Errorf("shared Connections operations store is required")
	}

	manifest, err := registry.LoadManifest(workingDir)
	if err != nil {
		return githubMigrationResponse{}, err
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil {
		return githubMigrationResponse{}, fmt.Errorf("load shared Connections state: %w", err)
	}
	if state.SchemaVersion > collabsync.OperationsStoreSchemaVersion {
		return githubMigrationResponse{}, fmt.Errorf("shared Connections state uses newer schema v%d; run commandem update before migration", state.SchemaVersion)
	}
	existing, err := githublegacy.ExistingBindings(state.CapabilityBindings, project, repository)
	if err != nil {
		return githubMigrationResponse{}, err
	}
	plan, err := githublegacy.BuildPlan(project, repository, manifest.Missions, existing)
	if err != nil {
		return githubMigrationResponse{}, err
	}
	response := githubMigrationResponse{SchemaVersion: githubMigrationSchemaVersion, Action: "preview", Plan: plan}
	if !apply {
		return response, nil
	}
	if plan.Blocked {
		return githubMigrationResponse{}, fmt.Errorf("migration plan is blocked; resolve every identity conflict before applying")
	}
	report, err := githublegacy.ApplyPlan(store, plan, githublegacy.ApplyOptions{
		Connection: planningsync.ConnectionRef{Provider: githublegacy.Provider, Account: account, Profile: profile},
		Credential: collabsync.CredentialReference{Profile: profile, Reference: credentialRef},
	})
	if err != nil {
		return githubMigrationResponse{}, err
	}
	response.Action = "apply"
	response.Applied = &report
	return response, nil
}

func printGitHubPlanningMigration(response githubMigrationResponse) {
	created, reused, skipped, conflicts := 0, 0, 0, 0
	for _, entry := range response.Plan.Entries {
		switch entry.Disposition {
		case githublegacy.DispositionCreate:
			created++
		case githublegacy.DispositionReuse:
			reused++
		case githublegacy.DispositionSkip:
			skipped++
		case githublegacy.DispositionConflict:
			conflicts++
		}
	}
	state := "ready"
	if response.Plan.Blocked {
		state = "blocked"
	}
	fmt.Printf("GitHub planning migration %s for %s -> %s: %d create, %d reuse, %d skip, %d conflict.\n", state, response.Plan.Project, response.Plan.RemoteContainer, created, reused, skipped, conflicts)
	for _, entry := range response.Plan.Entries {
		if entry.Disposition == githublegacy.DispositionConflict {
			fmt.Printf("  Mission %d: %s\n", entry.MissionIndex, entry.Reason)
		}
	}
	if response.Applied == nil {
		fmt.Println("Preview only; no GitHub request or local write was made. Use --apply-migration to import this exact identity plan locally.")
		return
	}
	fmt.Printf("Imported local bindings: %d created, %d reused, %d skipped. No GitHub request was made.\n", response.Applied.Created, response.Applied.Reused, response.Applied.Skipped)
}
