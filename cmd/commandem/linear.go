package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

const linearAPIURL = "https://api.linear.app/graphql"

// cmdLinearSync pushes project attention state to Linear issues.
// Creates issues for projects in attention; marks them done when they
// leave. Deduplicates by title prefix. Called via `commandem sync linear`.
func cmdLinearSync(args []string) int {
	flagSet := flag.NewFlagSet("sync linear", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: commandem sync linear --api-key-file <path> [--dry-run]")
		fmt.Fprintln(flagSet.Output(),
			"  One-way push of attention state to Linear issues.")
		fmt.Fprintln(flagSet.Output(),
			"  Creates issues for projects in attention; marks done when resolved.")
		fmt.Fprintln(flagSet.Output(),
			"  Team ID from COMMANDEM_LINEAR_TEAM_ID env or `commandem prefs linear_team_id <id>`.")
		flagSet.PrintDefaults()
	}
	apiKeyFile := flagSet.String("api-key-file", "",
		"Path to a file containing the Linear API key.")
	dryRun := flagSet.Bool("dry-run", false,
		"Show what would be synced without making API calls.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	apiKey, err := resolveLinearAPIKey(*apiKeyFile)
	if err != nil && !*dryRun {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	teamID := resolveLinearTeamID()
	if teamID == "" && !*dryRun {
		fmt.Fprintln(os.Stderr,
			"commandem: Linear team ID required. Set COMMANDEM_LINEAR_TEAM_ID or"+
				" `commandem prefs linear_team_id <id>`.")
		return 1
	}

	ctx := context.Background()
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	state, serr := loadState()
	if serr != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: state load failed; ack/snooze muting disabled: %v\n", serr)
	}
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()

	attn := attentionSet(snap.Projects, state, now)
	projects := projectMap(snap.Projects)

	if *dryRun {
		if len(attn) == 0 {
			fmt.Println("commandem: dry-run - no projects in attention. Nothing to sync.")
			return 0
		}
		fmt.Printf("commandem: dry-run - %d project(s) would be synced to Linear:\n", len(attn))
		for name := range attn {
			reason := notifyReason(projects, name)
			fmt.Printf("  create/update: %s\n", linearIssueTitle(name))
			fmt.Printf("    description: %s\n", reason)
		}
		return 0
	}

	cl := &http.Client{Timeout: 20 * time.Second}
	lcfg := linearConfig{APIKey: apiKey, TeamID: teamID}

	var created, updated, failed int
	for name := range attn {
		reason := notifyReason(projects, name)
		suggestion := ""
		if p, ok := projects[name]; ok {
			suggestion = rules.Suggest(p)
		}
		title := linearIssueTitle(name)
		desc := linearIssueDescription(name, reason, suggestion)

		// Check for existing issue with this title (dedup).
		existingID, err := linearFindIssue(ctx, cl, lcfg, title)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: linear query %q failed: %v\n", name, err)
			failed++
			continue
		}
		if existingID != "" {
			if err := linearUpdateIssue(ctx, cl, lcfg, existingID, desc); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: linear update %q failed: %v\n", name, err)
				failed++
				continue
			}
			updated++
		} else {
			if err := linearCreateIssue(ctx, cl, lcfg, title, desc); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: linear create %q failed: %v\n", name, err)
				failed++
				continue
			}
			created++
		}
	}

	fmt.Printf("commandem: linear sync done - %d created, %d updated, %d failed.\n",
		created, updated, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

// linearConfig holds the Linear API key and target team.
type linearConfig struct {
	APIKey string
	TeamID string
}

// resolveLinearAPIKey reads the API key from the given file path, or
// from the COMMANDEM_LINEAR_API_KEY environment variable.
func resolveLinearAPIKey(filePath string) (string, error) {
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("read linear api-key-file: %w", err)
		}
		key := strings.TrimSpace(string(data))
		if key == "" {
			return "", errors.New("linear api-key-file is empty")
		}
		return key, nil
	}
	key := os.Getenv("COMMANDEM_LINEAR_API_KEY")
	if key == "" {
		return "", errors.New(
			"Linear API key required: use --api-key-file or set COMMANDEM_LINEAR_API_KEY")
	}
	return key, nil
}

// resolveLinearTeamID reads the team ID from environment.
func resolveLinearTeamID() string {
	if id := os.Getenv("COMMANDEM_LINEAR_TEAM_ID"); id != "" {
		return id
	}
	if prefs, err := support.LoadPreferences(); err == nil {
		return prefs.LinearTeamID
	}
	return ""
}

// linearIssueTitle builds the canonical issue title for dedup.
func linearIssueTitle(projectName string) string {
	return fmt.Sprintf("Commandem: %s needs attention", projectName)
}

// linearIssueDescription builds the issue body with reason + suggestion.
func linearIssueDescription(projectName, reason, suggestion string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Project: %s\n", projectName))
	sb.WriteString(fmt.Sprintf("Status: %s\n", reason))
	if suggestion != "" && suggestion != "no action suggested" {
		sb.WriteString(fmt.Sprintf("Suggested action: %s\n", suggestion))
	}
	sb.WriteString(fmt.Sprintf("\nSynced by commandem at %s", time.Now().UTC().Format(time.RFC3339)))
	return sb.String()
}

// linearGraphQL executes a GraphQL query against the Linear API.
func linearGraphQL(ctx context.Context, cl *http.Client, cfg linearConfig, query string, variables map[string]any) (map[string]any, error) {
	payload := map[string]any{"query": query}
	if variables != nil {
		payload["variables"] = variables
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal graphql: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, linearAPIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", cfg.APIKey)

	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("linear request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("linear HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("linear response parse: %w", err)
	}
	if errs, ok := result["errors"]; ok {
		return nil, fmt.Errorf("linear graphql errors: %v", errs)
	}
	return result, nil
}

// linearFindIssue searches for an existing issue with the given title
// in the configured team. Returns the issue ID or "" if not found.
func linearFindIssue(ctx context.Context, cl *http.Client, cfg linearConfig, title string) (string, error) {
	query := `query($filter: IssueFilter) {
		issues(filter: $filter, first: 1) {
			nodes { id title }
		}
	}`
	variables := map[string]any{
		"filter": map[string]any{
			"title":  map[string]any{"eq": title},
			"team":   map[string]any{"id": map[string]any{"eq": cfg.TeamID}},
			"labels": map[string]any{"name": map[string]any{"eq": "polaris"}},
		},
	}
	result, err := linearGraphQL(ctx, cl, cfg, query, variables)
	if err != nil {
		return "", err
	}
	data, _ := result["data"].(map[string]any)
	if data == nil {
		return "", nil
	}
	issues, _ := data["issues"].(map[string]any)
	if issues == nil {
		return "", nil
	}
	nodes, _ := issues["nodes"].([]any)
	if len(nodes) == 0 {
		return "", nil
	}
	first, _ := nodes[0].(map[string]any)
	id, _ := first["id"].(string)
	return id, nil
}

// linearCreateIssue creates a new issue in the configured team with
// the "commandem" label.
func linearCreateIssue(ctx context.Context, cl *http.Client, cfg linearConfig, title, description string) error {
	query := `mutation($input: IssueCreateInput!) {
		issueCreate(input: $input) {
			success
			issue { id }
		}
	}`
	variables := map[string]any{
		"input": map[string]any{
			"title":       title,
			"description": description,
			"teamId":      cfg.TeamID,
		},
	}
	result, err := linearGraphQL(ctx, cl, cfg, query, variables)
	if err != nil {
		return err
	}
	data, _ := result["data"].(map[string]any)
	if data == nil {
		return errors.New("linear: no data in create response")
	}
	create, _ := data["issueCreate"].(map[string]any)
	if create == nil {
		return errors.New("linear: no issueCreate in response")
	}
	success, _ := create["success"].(bool)
	if !success {
		return errors.New("linear: issueCreate returned success=false")
	}
	return nil
}

// linearUpdateIssue updates an existing issue's description.
func linearUpdateIssue(ctx context.Context, cl *http.Client, cfg linearConfig, issueID, description string) error {
	query := `mutation($id: String!, $input: IssueUpdateInput!) {
		issueUpdate(id: $id, input: $input) {
			success
		}
	}`
	variables := map[string]any{
		"id": issueID,
		"input": map[string]any{
			"description": description,
		},
	}
	result, err := linearGraphQL(ctx, cl, cfg, query, variables)
	if err != nil {
		return err
	}
	data, _ := result["data"].(map[string]any)
	if data == nil {
		return errors.New("linear: no data in update response")
	}
	update, _ := data["issueUpdate"].(map[string]any)
	if update == nil {
		return errors.New("linear: no issueUpdate in response")
	}
	success, _ := update["success"].(bool)
	if !success {
		return errors.New("linear: issueUpdate returned success=false")
	}
	return nil
}
