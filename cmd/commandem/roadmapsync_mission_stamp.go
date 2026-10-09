package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Called only after the legacy owner accepted outcomes and wrote them locally.
// Preview has no path to this seam. Failed capture leaves the prior baseline.
func recordAcceptedRoadmapMissionStamps(ctx context.Context, wd, project string, accepted []registry.Mission,
	store *collabsync.OperationsStore, executor githubadapter.CLICommandExecutor) error {
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || state.SchemaVersion != collabsync.OperationsStoreSchemaVersion {
		return errors.New("accepted Mission baseline state is unreadable")
	}
	var candidates []struct {
		mission registry.Mission
		binding collabsync.CapabilityBinding
	}
	for _, mission := range accepted {
		if mission.Id == "" || mission.Issue <= 0 {
			continue
		}
		var matches []collabsync.CapabilityBinding
		for _, binding := range state.CapabilityBindings {
			if binding.Capability != planningsync.RuntimeCapability || binding.Provider != githubadapter.Provider || binding.LocalProject != project {
				continue
			}
			var contract githubadapter.MissionReconciliationContract
			if json.Unmarshal(binding.Contract, &contract) != nil || contract.RemoteObject == nil {
				continue
			}
			remote := contract.RemoteObject
			if remote.Source == (planningsync.ObjectRef{Project: project, Kind: planningsync.KindMission, ID: mission.Id}) &&
				remote.RemoteKind == "issue" && remote.RemoteID == strconv.Itoa(mission.Issue) {
				matches = append(matches, binding)
			}
		}
		if len(matches) > 1 {
			return errors.New("accepted Mission baseline ownership is ambiguous")
		}
		if len(matches) == 1 {
			var contract githubadapter.MissionReconciliationContract
			_ = json.Unmarshal(matches[0].Contract, &contract)
			mapping := contract.Mapping.Kinds[planningsync.KindMission]
			if mapping.Fields[planningsync.FieldTitle] != "title" || mapping.Fields[planningsync.FieldStatus] != "state" {
				continue
			}
			candidates = append(candidates, struct {
				mission registry.Mission
				binding collabsync.CapabilityBinding
			}{mission, matches[0]})
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// Legacy Issue commands resolve their repository from wd. Verify that same
	// repository, rather than stamping a different repo with the same number.
	result, err := executor.Run(ctx, githubadapter.CLICommand{Args: []string{"repo", "view", "--json", "nameWithOwner,url"}})
	if err != nil || result.ExitCode != 0 || len(result.Stdout) > 4096 {
		return errors.New("accepted Mission repository could not be verified")
	}
	var ownerRepository struct {
		Name string `json:"nameWithOwner"`
		URL  string `json:"url"`
	}
	if json.Unmarshal(result.Stdout, &ownerRepository) != nil || ownerRepository.Name == "" ||
		!strings.EqualFold(ownerRepository.URL, "https://github.com/"+ownerRepository.Name) {
		return errors.New("accepted Mission owner did not resolve a github.com repository")
	}
	repository := ownerRepository.Name
	for _, candidate := range candidates {
		binding := candidate.binding
		var contract githubadapter.MissionReconciliationContract
		if json.Unmarshal(binding.Contract, &contract) != nil || contract.RemoteObject == nil ||
			contract.Authority != planningsync.AuthorityLocalPrimary || !strings.EqualFold(binding.RemoteContainer, repository) {
			return errors.New("accepted Mission repository or authority differs from the binding")
		}
		manifest, err := registry.LoadManifest(wd)
		if err != nil {
			return errors.New("accepted Mission source could not be re-read")
		}
		projection, err := roadmapsource.ProjectMission(project, candidate.mission, manifest.Campaigns)
		if err != nil {
			return errors.New("accepted Mission source is invalid")
		}
		target := githubadapter.MissionPollTarget{Binding: binding, Source: projection.Source}
		// Validate mapping/envelope/stamp before any Issue read. Missing field
		// mappings on migrated legacy bindings stay unknown, never inferred.
		request, err := githubadapter.ValidateMissionPollTarget(target)
		if err != nil {
			return err
		}
		reader, err := githubadapter.NewCLIIssueReader(executor, githubadapter.CLIIdentity{
			Account: binding.Account, Profile: binding.Profile, Login: binding.Account})
		if err != nil {
			return err
		}
		remote, err := reader.ReadIssue(ctx, request)
		if err != nil {
			return err
		}
		updated, err := githubadapter.PrepareAcceptedMissionStamp(target, remote)
		if err != nil {
			return err
		}
		fresh, err := registry.LoadManifest(wd)
		if err != nil {
			return errors.New("accepted Mission source could not be checked")
		}
		var matches []registry.Mission
		for _, mission := range fresh.Missions {
			if mission.Id == candidate.mission.Id {
				matches = append(matches, mission)
			}
		}
		if len(matches) != 1 || matches[0].Issue != candidate.mission.Issue {
			return errors.New("accepted Mission identity changed before baseline capture")
		}
		current, err := roadmapsource.ProjectMission(project, matches[0], fresh.Campaigns)
		if err != nil || current.Source.Revision != projection.Source.Revision {
			return errors.New("accepted Mission source changed before baseline capture")
		}
		if err := store.UpdateCapabilityBindingContractExact(binding, updated); err != nil {
			return err
		}
	}
	return nil
}

type roadmapSyncCLIExecutor struct{ workingDir string }

func (e roadmapSyncCLIExecutor) Run(ctx context.Context, command githubadapter.CLICommand) (githubadapter.CLICommandResult, error) {
	cmd := exec.CommandContext(ctx, "gh", command.Args...)
	cmd.Dir = e.workingDir
	cmd.Stdin = bytes.NewReader(command.Stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := githubadapter.CLICommandResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return result, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.ExitCode = exit.ExitCode()
		return result, nil
	}
	return githubadapter.CLICommandResult{}, errors.New("accepted Mission verification command failed")
}
