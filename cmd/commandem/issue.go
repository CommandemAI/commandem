package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
)

// cmdIssue turns a GitHub issue (or a failing CI run) into a queued AgentRun.
// The pattern selects the project; the second positional arg is either the
// issue number or (with --check) the GitHub Actions run ID.
//
// Examples:
//
//	commandem issue beacon 123              # fix issue #123 in beacon
//	commandem issue beacon --check 9876543  # fix the failing CI run
func cmdIssue(cmd *cobra.Command, args []string) int {
	checkRunID, _ := cmd.Flags().GetString("check")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	force, _ := cmd.Flags().GetBool("force")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	mode := resolveModeCobra(cmd, "plan")

	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr, "commandem: invalid --mode %q (%s).\n", mode, agents.ModesHelp())
		return 2
	}

	if checkRunID != "" {
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem issue [flags] <pattern> --check <run-id>")
			return 2
		}
	} else {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem issue [flags] <pattern> <issue-number>\n"+
				"       commandem issue [flags] <pattern> --check <run-id>")
			return 2
		}
	}

	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var task string
	var err error

	if checkRunID != "" {
		task, err = taskFromCIRun(ctx, cfg.WorkingDir, checkRunID)
	} else {
		task, err = taskFromIssue(ctx, cfg.WorkingDir, args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	agentStore, serr := agents.LoadStore()
	if serr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", serr)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       task,
		Mode:       mode,
		Model:      model,
		Effort:     effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
		VerifyCmd:  verifyCmd,
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: queued for %s (mode %s, run %s):\n  %s\n",
		cfg.Name, mode, r.RunID, shorten(task, 80))
	fmt.Println("commandem: inspect with `commandem queue`; nothing runs until `commandem runner`.")
	return 0
}

// taskFromIssue fetches a GitHub issue by number and builds an agent task from
// it. Runs gh in the project's working dir so it picks up the repo automatically.
func taskFromIssue(ctx context.Context, workingDir, issueArg string) (string, error) {
	out, err := exec.CommandContext(ctx, "gh", "issue", "view", issueArg,
		"--json", "number,title,body,url").
		CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gh issue view %s: %s", issueArg, strings.TrimSpace(string(out)))
	}
	var issue struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		URL    string `json:"url"`
	}
	if jerr := json.Unmarshal(out, &issue); jerr != nil {
		return "", fmt.Errorf("parse gh output: %w", jerr)
	}
	body := strings.TrimSpace(issue.Body)
	if len(body) > 2000 {
		body = body[:2000] + "\n...(truncated)"
	}
	task := fmt.Sprintf("Fix GitHub issue #%d: %s", issue.Number, issue.Title)
	if body != "" {
		task += "\n\n" + body
	}
	if issue.URL != "" {
		task += "\n\nRef: " + issue.URL
	}
	return task, nil
}

// taskFromCIRun fetches a failing GitHub Actions run by ID and builds an agent
// task from it. Lists the names of failed jobs so the agent knows where to look.
func taskFromCIRun(ctx context.Context, workingDir, runID string) (string, error) {
	// Fetch top-level run metadata.
	out, err := exec.CommandContext(ctx, "gh", "run", "view", runID,
		"--json", "databaseId,displayTitle,name,conclusion,url").
		CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gh run view %s: %s", runID, strings.TrimSpace(string(out)))
	}
	var run struct {
		DatabaseID   int    `json:"databaseId"`
		DisplayTitle string `json:"displayTitle"`
		Name         string `json:"name"`
		Conclusion   string `json:"conclusion"`
		URL          string `json:"url"`
	}
	if jerr := json.Unmarshal(out, &run); jerr != nil {
		return "", fmt.Errorf("parse gh run output: %w", jerr)
	}

	// Fetch per-job outcomes to list the failing ones by name.
	jobsOut, _ := exec.CommandContext(ctx, "gh", "run", "view", runID,
		"--json", "jobs").Output()
	var jobsResp struct {
		Jobs []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
		} `json:"jobs"`
	}
	var failedJobs []string
	if json.Unmarshal(jobsOut, &jobsResp) == nil {
		for _, j := range jobsResp.Jobs {
			if j.Conclusion == "failure" {
				failedJobs = append(failedJobs, j.Name)
			}
		}
	}

	title := run.DisplayTitle
	if title == "" {
		title = run.Name
	}
	task := fmt.Sprintf("Fix failing CI run '%s' (#%d, workflow: %s).",
		title, run.DatabaseID, run.Name)
	if len(failedJobs) > 0 {
		task += "\nFailed jobs: " + strings.Join(failedJobs, ", ") + "."
	}
	task += fmt.Sprintf("\nConclusion: %s.", run.Conclusion)
	task += "\nInvestigate the root cause and fix it so the CI run passes."
	if run.URL != "" {
		task += "\nRef: " + run.URL
	}
	return task, nil
}
