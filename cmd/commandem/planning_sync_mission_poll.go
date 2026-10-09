package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const missionPollFlag = "preview-mission-poll"

type missionPollRequest struct {
	SchemaVersion       int      `json:"schema_version"`
	LocalProject        string   `json:"local_project"`
	BindingIDs          []string `json:"binding_ids"`
	Limit               int      `json:"limit,omitempty"`
	ExpectedGitHubLogin string   `json:"expected_github_login"`
}

type missionPollResponse struct {
	SchemaVersion int                              `json:"schema_version"`
	Action        string                           `json:"action"`
	Preview       githubadapter.MissionPollPreview `json:"preview"`
}

// Detect even an empty mode flag before startup cleanup, migration or plugins.
// Only sync invocations are intercepted; the handler refuses wrong targets.
// Flag text in an unrelated message stays text.
func missionPollRequested(args []string) bool {
	if len(args) < 2 {
		return false
	}
	requested := false
	for _, arg := range args {
		if arg == "--"+missionPollFlag || strings.HasPrefix(arg, "--"+missionPollFlag+"=") {
			requested = true
		}
	}
	if !requested {
		return false
	}
	first := 0
	if args[0] != "sync" {
		// Invalid prefix-flag syntax must also fail without startup cleanup.
		// Skip known flag values so a message/path containing "sync" is not
		// mistaken for the verb. Cobra still owns syntax validation.
		root := newRootCmd()
		syncCmd, _, err := root.Find([]string{"sync"})
		if err != nil {
			return false
		}
		for first < len(args) && strings.HasPrefix(args[first], "-") {
			arg := args[first]
			first++
			if arg == "--" {
				break
			}
			name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
			flag := syncCmd.Flags().Lookup(name)
			if !hasValue && flag != nil && flag.NoOptDefVal == "" && first < len(args) {
				first++
			}
		}
	}
	return first < len(args) && args[first] == "sync"
}

func executeMissionPoll(args []string) int {
	root := newRootCmd()
	root.SilenceErrors, root.SilenceUsage = true, true
	syncCmd, _, err := root.Find([]string{"sync"})
	if err != nil {
		return 2
	}
	for _, command := range root.Commands() {
		if command != syncCmd {
			root.RemoveCommand(command)
		}
	}
	syncCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed(missionPollFlag) {
			fmt.Fprintln(os.Stderr, "commandem: Mission polling mode flag is required")
			return &exitErr{code: 2}
		}
		return nil
	}
	root.SetArgs(args)
	err = root.Execute()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exitErr); ok {
		return exit.code
	}
	fmt.Fprintln(os.Stderr, "commandem: invalid Mission polling invocation")
	return 2
}

func cmdMissionPoll(cmd *cobra.Command, args []string) int {
	if len(args) != 1 || args[0] != "planning" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-mission-poll is only used with sync planning")
		return 2
	}
	invalid := false
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != missionPollFlag && flag.Name != "dry-run" && flag.Name != "json" {
			invalid = true
		}
	})
	path, _ := cmd.Flags().GetString(missionPollFlag)
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if invalid || strings.TrimSpace(path) == "" || !dryRun || !jsonOutput {
		fmt.Fprintln(os.Stderr, "commandem: Mission polling requires a request, --dry-run and --json; other flags are refused")
		return 2
	}
	var request missionPollRequest
	if decodePlanningSyncInput(path, &request) != nil {
		fmt.Fprintln(os.Stderr, "commandem: Mission polling request is unreadable or invalid")
		return 1
	}
	store := collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil)
	preview, err := previewSavedMissionPoll(cmd.Context(), store, request, githubadapter.ExecCLICommandExecutor{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: Mission polling refused; check the exact project, binding, baseline and GitHub account/repository evidence")
		return 1
	}
	if json.NewEncoder(os.Stdout).Encode(missionPollResponse{SchemaVersion: 1, Action: "preview_mission_poll", Preview: preview}) != nil {
		fmt.Fprintln(os.Stderr, "commandem: Mission polling response could not be encoded")
		return 1
	}
	return 0
}

func previewSavedMissionPoll(ctx context.Context, store *collabsync.OperationsStore, request missionPollRequest, executor githubadapter.CLICommandExecutor) (githubadapter.MissionPollPreview, error) {
	var zero githubadapter.MissionPollPreview
	limit := request.Limit
	if limit == 0 {
		limit = githubadapter.MissionPollDefaultLimit
	}
	if request.SchemaVersion != 1 || limit < 1 || limit > githubadapter.MissionPollMaxLimit ||
		len(request.BindingIDs) == 0 || len(request.BindingIDs) > 1000 || store == nil {
		return zero, errors.New("invalid bounded Mission polling request")
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || state.SchemaVersion != collabsync.OperationsStoreSchemaVersion {
		return zero, errors.New("Mission polling operations state is unreadable")
	}
	targets := make([]githubadapter.MissionPollTarget, 0, min(limit, len(request.BindingIDs)))
	for _, id := range request.BindingIDs[:min(limit, len(request.BindingIDs))] {
		var matches []collabsync.CapabilityBinding
		for _, binding := range state.CapabilityBindings {
			if binding.Capability == planningsync.RuntimeCapability && binding.ID == id {
				matches = append(matches, binding)
			}
		}
		if len(matches) != 1 || matches[0].Provider != githubadapter.Provider || matches[0].LocalProject != request.LocalProject ||
			matches[0].Account != request.ExpectedGitHubLogin {
			return zero, errors.New("Mission polling requires one exact saved project/account binding")
		}
		if _, err := githubadapter.NewCLIIssueReader(executor, githubadapter.CLIIdentity{
			Account: matches[0].Account, Profile: matches[0].Profile, Login: request.ExpectedGitHubLogin}); err != nil {
			return zero, errors.New("Mission polling account/login or Profile is invalid")
		}
		var contract githubadapter.MissionReconciliationContract
		if json.Unmarshal(matches[0].Contract, &contract) != nil || contract.RemoteObject == nil {
			return zero, errors.New("Mission polling contract has no exact source identity")
		}
		manifest, mission, err := readRegisteredPlanningMission(request.LocalProject, contract.RemoteObject.Source.ID)
		if err != nil {
			return zero, errors.New("Mission polling authored source is unavailable")
		}
		projection, err := roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
		if err != nil {
			return zero, errors.New("Mission polling authored source is invalid")
		}
		targets = append(targets, githubadapter.MissionPollTarget{Binding: matches[0], Source: projection.Source})
	}
	// Each binding carries its exact Profile. The reader also verifies the
	// active login, never changes it and cannot accept a mutation request.
	reader := missionPollCLIReader{executor: executor, login: request.ExpectedGitHubLogin}
	preview, err := githubadapter.PreviewMissionPoll(ctx, reader, targets, limit)
	preview.HasMore = len(request.BindingIDs) > len(targets)
	return preview, err
}

type missionPollCLIReader struct {
	executor githubadapter.CLICommandExecutor
	login    string
}

func (r missionPollCLIReader) ReadIssue(ctx context.Context, request githubadapter.IssueReadRequest) (githubadapter.IssueObservation, error) {
	reader, err := githubadapter.NewCLIIssueReader(r.executor, githubadapter.CLIIdentity{
		Account: request.Connection.Account, Profile: request.Connection.Profile, Login: r.login})
	if err != nil {
		return githubadapter.IssueObservation{}, err
	}
	return reader.ReadIssue(ctx, request)
}
