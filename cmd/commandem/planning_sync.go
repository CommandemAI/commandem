package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

const planningSyncInputLimit = 2 << 20

type planningSyncResponse struct {
	SchemaVersion   int                               `json:"schema_version"`
	Action          planningsync.SurfaceAction        `json:"action"`
	PlanningSync    *planningsync.SurfaceSnapshot     `json:"planning_sync,omitempty"`
	Preview         *planningsync.Preview             `json:"preview,omitempty"`
	Operation       *planningsync.OperationDraft      `json:"operation,omitempty"`
	Binding         *collabsync.CapabilityBinding     `json:"binding,omitempty"`
	Review          *collabsync.CapabilityReview      `json:"review,omitempty"`
	Queued          *collabsync.CapabilityOperation   `json:"queued,omitempty"`
	Created         *bool                             `json:"created,omitempty"`
	CampaignBinding *planningsync.SaveBindingRequest  `json:"campaign_binding,omitempty"`
	MissionSource   *roadmapsource.MissionProjection  `json:"mission_source,omitempty"`
	CampaignSource  *roadmapsource.CampaignProjection `json:"campaign_source,omitempty"`
	TaskSource      *taskPlanningSource               `json:"task_source,omitempty"`
	MissionPlan     *missionPlanningPlan              `json:"mission_plan,omitempty"`
}

func cmdPlanningSync(cmd *cobra.Command, _ []string) int {
	jsonOutput, _ := cmd.Flags().GetBool("json")
	previewPath, _ := cmd.Flags().GetString("preview")
	missionPath, _ := cmd.Flags().GetString("preview-mission")
	missionPlanPath, _ := cmd.Flags().GetString("preview-mission-plan")
	campaignPreviewPath, _ := cmd.Flags().GetString("preview-campaign")
	taskPath, _ := cmd.Flags().GetString("preview-task")
	applyPath, _ := cmd.Flags().GetString("prepare-apply")
	pullPath, _ := cmd.Flags().GetString("prepare-pull")
	saveBindingPath, _ := cmd.Flags().GetString("save-binding")
	saveReviewPath, _ := cmd.Flags().GetString("save-review")
	enqueueReviewPath, _ := cmd.Flags().GetString("enqueue-review")
	migrateGitHub, _ := cmd.Flags().GetString("migrate-github")
	discoverGitHub, _ := cmd.Flags().GetString("discover-github")
	githubRepository, _ := cmd.Flags().GetString("github-repository")
	githubLogin, _ := cmd.Flags().GetString("github-login")
	applyMigration, _ := cmd.Flags().GetBool("apply-migration")
	connectionAccount, _ := cmd.Flags().GetString("connection-account")
	connectionProfile, _ := cmd.Flags().GetString("connection-profile")
	credentialRef, _ := cmd.Flags().GetString("credential-ref")
	campaignPath, _ := cmd.Flags().GetString("prepare-github-campaign")
	observeHealthPath, _ := cmd.Flags().GetString("observe-mission-poll-health")
	if cmd.Flags().Changed("observe-mission-poll-health") && strings.TrimSpace(observeHealthPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --observe-mission-poll-health requires a request file or - for stdin")
		return 2
	}
	if cmd.Flags().Changed("preview-mission") && strings.TrimSpace(missionPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-mission requires a request file or - for stdin")
		return 2
	}
	if cmd.Flags().Changed("preview-mission-plan") && strings.TrimSpace(missionPlanPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-mission-plan requires a request file or - for stdin")
		return 2
	}
	if cmd.Flags().Changed("preview-campaign") && strings.TrimSpace(campaignPreviewPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-campaign requires a request file or - for stdin")
		return 2
	}
	if cmd.Flags().Changed("preview-task") && strings.TrimSpace(taskPath) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --preview-task requires a request file or - for stdin")
		return 2
	}

	modes := 0
	for _, value := range []string{previewPath, missionPath, missionPlanPath, campaignPreviewPath, taskPath, applyPath, pullPath, saveBindingPath, saveReviewPath, enqueueReviewPath, migrateGitHub, discoverGitHub, campaignPath, observeHealthPath} {
		if strings.TrimSpace(value) != "" {
			modes++
		}
	}
	if modes > 1 {
		fmt.Fprintln(os.Stderr, "commandem: choose only one planning sync operation")
		return 2
	}
	if cmd.Flags().Changed("github-login") && (strings.TrimSpace(discoverGitHub) == "" || strings.TrimSpace(githubLogin) == "") {
		fmt.Fprintln(os.Stderr, "commandem: a non-empty --github-login is only used with --discover-github PROJECT")
		return 2
	}
	if applyMigration && strings.TrimSpace(migrateGitHub) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply-migration requires --migrate-github PROJECT")
		return 2
	}
	if strings.TrimSpace(discoverGitHub) != "" && cmd.Flags().Changed("credential-ref") {
		fmt.Fprintln(os.Stderr, "commandem: --credential-ref is only used by --migrate-github apply; discovery resolves gh authentication without receiving a credential")
		return 2
	}
	if strings.TrimSpace(migrateGitHub) == "" && strings.TrimSpace(discoverGitHub) == "" {
		for _, name := range []string{"github-repository", "connection-account", "connection-profile", "credential-ref"} {
			if cmd.Flags().Changed(name) {
				fmt.Fprintf(os.Stderr, "commandem: --%s requires --migrate-github or --discover-github PROJECT\n", name)
				return 2
			}
		}
	}
	if migrateGitHub != "" {
		return cmdGitHubPlanningMigration(migrateGitHub, githubRepository, connectionAccount, connectionProfile, credentialRef, applyMigration, jsonOutput)
	}
	if discoverGitHub != "" {
		return cmdGitHubPlanningDiscovery(discoverGitHub, githubRepository, connectionAccount, connectionProfile, githubLogin, jsonOutput)
	}
	if observeHealthPath != "" {
		return cmdObserveMissionPollHealth(observeHealthPath, jsonOutput)
	}

	response := planningSyncResponse{SchemaVersion: planningsync.SurfaceSchemaVersion}
	switch {
	case taskPath != "":
		var request taskPlanningPreviewRequest
		if err := decodePlanningSyncInput(taskPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Task planning preview:", err)
			return 1
		}
		projection, preview, err := previewRegisteredTask(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Task planning preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.TaskSource = &projection
		response.Preview = &preview
	case campaignPreviewPath != "":
		var request campaignPlanningPreviewRequest
		if err := decodePlanningSyncInput(campaignPreviewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Campaign planning preview:", err)
			return 1
		}
		projection, preview, err := previewRegisteredCampaign(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Campaign planning preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.CampaignSource = &projection
		response.Preview = &preview
	case missionPath != "":
		var request missionPlanningPreviewRequest
		if err := decodePlanningSyncInput(missionPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission planning preview:", err)
			return 1
		}
		projection, preview, err := previewRegisteredMission(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission planning preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.MissionSource = &projection
		response.Preview = &preview
	case missionPlanPath != "":
		var request missionPlanningPlanRequest
		if err := decodePlanningSyncInput(missionPlanPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission plan preview:", err)
			return 1
		}
		plan, err := previewRegisteredMissionPlan(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission plan preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.MissionPlan = &plan
	case campaignPath != "":
		var request githubadapter.CampaignBindingRequest
		if err := decodePlanningSyncInput(campaignPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: prepare Campaign binding:", err)
			return 1
		}
		project, code := resolveProject(request.LocalProject)
		if code != 0 {
			return code
		}
		if project.Name != request.LocalProject {
			fmt.Fprintln(os.Stderr, "commandem: Campaign binding requires the exact registered project identity")
			return 1
		}
		manifest, err := registry.LoadManifest(project.WorkingDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: read Campaign identity:", err)
			return 1
		}
		found := 0
		for _, campaign := range manifest.Campaigns {
			if campaign.Id == request.Mapping.CampaignID {
				found++
			}
		}
		if found != 1 {
			fmt.Fprintln(os.Stderr, "commandem: Campaign identity is absent or ambiguous in the registered project; no binding prepared")
			return 1
		}
		prepared, err := githubadapter.PrepareCampaignBinding(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: prepare Campaign binding:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.CampaignBinding = &prepared
	case previewPath != "":
		var request planningsync.PreviewRequest
		if err := decodePlanningSyncInput(previewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		preview, err := planningsync.PreviewProjection(request.Source, request.Binding, request.Capabilities, request.Operation)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.Preview = &preview
	case applyPath != "":
		var request planningsync.ApplyRequest
		if err := decodePlanningSyncInput(applyPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		draft, err := planningsync.PrepareApply(request.Preview, request.ApprovedDigest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		response.Action = planningsync.SurfaceApply
		response.Operation = &draft
	case pullPath != "":
		var request planningsync.PullRequest
		if err := decodePlanningSyncInput(pullPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		draft, err := planningsync.PreparePull(request.Binding)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		response.Action = planningsync.SurfacePull
		response.Operation = &draft
	case saveBindingPath != "":
		var request planningsync.SaveBindingRequest
		if err := decodePlanningSyncInput(saveBindingPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: save planning binding:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: save planning binding:", err)
			return 1
		}
		binding, err := planningsync.DefaultRuntime().SaveBinding(request.Setup)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: save planning binding:", err)
			return 1
		}
		response.Action = planningsync.SurfaceBindings
		response.Binding = &binding
	case saveReviewPath != "":
		var request planningsync.SaveReviewRequest
		if err := decodePlanningSyncInput(saveReviewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: save planning review:", err)
			return 1
		}
		review, created, err := planningsync.DefaultRuntime().SaveOutboundReview(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: save planning review:", err)
			return 1
		}
		response.Action, response.Review, response.Created = planningsync.SurfaceApply, &review, &created
	case enqueueReviewPath != "":
		var request planningsync.EnqueueReviewRequest
		if err := decodePlanningSyncInput(enqueueReviewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: enqueue planning review:", err)
			return 1
		}
		queued, created, err := planningsync.DefaultRuntime().EnqueueOutbound(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: enqueue planning review:", err)
			return 1
		}
		response.Action, response.Queued, response.Created = planningsync.SurfaceApply, &queued, &created
	default:
		snapshot, err := planningsync.DefaultRuntime().Snapshot()
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: load planning sync runtime:", err)
			return 1
		}
		response.Action = "contract"
		response.PlanningSync = &snapshot
	}

	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode planning sync response:", err)
			return 1
		}
		return 0
	}
	printPlanningSyncResponse(response)
	return 0
}

func decodePlanningSyncInput(path string, target any) error {
	var reader io.Reader
	var file *os.File
	if path == "-" {
		reader = os.Stdin
	} else {
		opened, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open input: %w", err)
		}
		file = opened
		defer file.Close()
		reader = file
	}
	raw, err := io.ReadAll(io.LimitReader(reader, planningSyncInputLimit+1))
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if len(raw) > planningSyncInputLimit {
		return fmt.Errorf("input exceeds %d bytes", planningSyncInputLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode input: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return fmt.Errorf("decode input: expected one JSON object")
	}
	return nil
}

func printPlanningSyncResponse(response planningSyncResponse) {
	switch {
	case response.PlanningSync != nil:
		fmt.Println("Planning Sync contract")
		for _, availability := range response.PlanningSync.Availability {
			state := "available"
			if !availability.Available {
				state = "unavailable"
			}
			fmt.Printf("  %-10s %s", availability.Action, state)
			if availability.Reason != "" {
				fmt.Printf(" (%s)", availability.Reason)
			}
			fmt.Println()
		}
	case response.MissionPlan != nil:
		plan := response.MissionPlan
		fmt.Printf("Mission plan %s@%s: Mission %s (%d writes, %d relations, %d losses)", plan.MissionSource.Source.Ref.Project, plan.MissionSource.Source.Ref.ID, plan.Mission.Digest, len(plan.Mission.Writes), len(plan.Mission.Relations), len(plan.Mission.Losses))
		if plan.Blocked {
			fmt.Print(" (blocked)")
		}
		fmt.Println()
		if plan.TasksRouted {
			fmt.Printf("Routed %d identified Task(s) through the common preview:\n", len(plan.Tasks))
			for _, task := range plan.Tasks {
				fmt.Printf("  Task %s: %s (%d writes, %d losses)", task.Source.ID, task.Preview.Digest, len(task.Preview.Writes), len(task.Preview.Losses))
				if task.Preview.Blocked {
					fmt.Print(" (blocked)")
				}
				fmt.Println()
			}
		} else {
			fmt.Printf("Tasks deferred: %s\n", plan.TasksDeferred)
		}
		for _, omission := range plan.MissionSource.Omissions {
			fmt.Printf("  Omitted %s (%d): %s\n", omission.Kind, omission.Count, omission.Reason)
		}
		fmt.Println("Read-only projection. No roadmap change, binding save, queued operation or provider call.")
	case response.Preview != nil:
		fmt.Printf("Planning preview %s: %d writes, %d relations, %d losses", response.Preview.Digest, len(response.Preview.Writes), len(response.Preview.Relations), len(response.Preview.Losses))
		if response.Preview.Blocked {
			fmt.Print(" (blocked)")
		}
		fmt.Println()
		if response.TaskSource != nil {
			source := response.TaskSource
			fmt.Printf("Source %s@%s: authored Task in parent %s@%s (not applied).\n", source.Source.Ref.Project, source.Source.Ref.ID, source.Parent.Project, source.Parent.ID)
			fmt.Printf("Parent revision %s is a local read guard, not common Task digest coverage or an apply-time reread.\n", source.ParentRevision)
			for _, omission := range source.ParentOmissions {
				fmt.Printf("  Parent omitted %s (%d): %s\n", omission.Kind, omission.Count, omission.Reason)
			}
			fmt.Println("Read-only projection with caller-supplied target/capability evidence, not saved or live permission. No roadmap change, binding save, queued operation or provider call.")
		}
		if response.MissionSource != nil {
			fmt.Printf("Source %s@%s: %d identified Task sources (not applied).\n", response.MissionSource.Source.Ref.Project, response.MissionSource.Source.Ref.ID, len(response.MissionSource.Tasks))
			for _, omission := range response.MissionSource.Omissions {
				fmt.Printf("  Omitted %s (%d): %s\n", omission.Kind, omission.Count, omission.Reason)
			}
			fmt.Println("Read-only projection. No roadmap change, binding save, queued operation or provider call.")
		}
		if response.CampaignSource != nil {
			fmt.Printf("Source %s@%s: authored Campaign only (not applied).\n", response.CampaignSource.Source.Ref.Project, response.CampaignSource.Source.Ref.ID)
			for _, omission := range response.CampaignSource.Omissions {
				fmt.Printf("  Omitted %s (%d): %s\n", omission.Kind, omission.Count, omission.Reason)
			}
			fmt.Println("Read-only projection. No roadmap change, binding save, queued operation or provider call. Separate privacy review and approval are required before synchronization.")
		}
	case response.CampaignBinding != nil:
		binding := response.CampaignBinding.Setup.Binding
		fmt.Printf("Campaign binding prepared: %s -> %s %s in %s.\n", binding.RemoteObject.Source.ID, binding.RemoteObject.RemoteKind, binding.RemoteObject.RemoteID, binding.RemoteContainer)
		fmt.Println("Import-only metadata. No state was saved, no provider call was made and no synchronization worker was activated. Use --json to inspect the exact shared --save-binding request; write permissions remain unproven.")
	case response.Operation != nil:
		fmt.Printf("Planning %s preflight prepared for binding %s. No provider request was made.\n", response.Operation.Action, response.Operation.BindingID)
	case response.Binding != nil:
		fmt.Printf("Saved planning binding %s for %s/%s (%s).\n", response.Binding.ID, response.Binding.Provider, response.Binding.Account, response.Binding.Profile)
	case response.Review != nil:
		fmt.Printf("Saved planning review %s (%s).\n", response.Review.ID, response.Review.State)
	case response.Queued != nil:
		fmt.Printf("Queued planning operation %s (%s).\n", response.Queued.ID, response.Queued.State)
	}
}
