package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

type gateCLIResult struct {
	SchemaVersion    int                           `json:"schema_version"`
	Action           string                        `json:"action"`
	Project          string                        `json:"project"`
	WorkingDirectory string                        `json:"working_directory"`
	Path             string                        `json:"path"`
	Readiness        gatecontract.Readiness        `json:"readiness,omitempty"`
	Contract         *gatecontract.GateContract    `json:"contract,omitempty"`
	Preflight        *gatecontract.GatePreflight   `json:"preflight,omitempty"`
	Issues           gatecontract.ValidationIssues `json:"issues"`
	Written          bool                          `json:"written"`
}

type gateCatalogResult struct {
	SchemaVersion int             `json:"schema_version"`
	Project       string          `json:"project"`
	Contracts     []gateCLIResult `json:"contracts"`
}

// gateDraftInput is deliberately the small first Composer slice: one claim,
// one evidence requirement, and one deterministic command. The resulting file
// is a visible unreviewed draft; neither this command nor Plan can arm it.
type gateDraftInput struct {
	Title               string                        `json:"title"`
	Goal                string                        `json:"goal"`
	MissionRef          string                        `json:"mission_ref,omitempty"`
	Claim               string                        `json:"claim"`
	EvidenceDescription string                        `json:"evidence_description"`
	EvidencePath        string                        `json:"evidence_path,omitempty"`
	Command             string                        `json:"command"`
	TimeoutSeconds      int                           `json:"timeout_seconds"`
	ProtectedInputs     []gatecontract.ProtectedInput `json:"protected_inputs,omitempty"`
	MutationPolicy      gatecontract.MutationPolicy   `json:"mutation_policy"`
	Limitation          string                        `json:"limitation"`
	FailurePolicy       gatecontract.FailureAction    `json:"failure_policy"`
}

func cmdGate(cmd *cobra.Command, args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem gate <list|draft|show|validate|resolve|preflight|chat-create|chat-check|chat-debrief> <project> [--id ID|--file PATH]")
		return 2
	}
	action := args[0]
	if strings.HasPrefix(action, "chat-") {
		for _, flag := range []string{"file", "apply", "no-write", "max-age", "execution"} {
			if cmd.Flags().Changed(flag) {
				fmt.Fprintln(os.Stderr, "commandem: chat checks use their exact Mission attachment and fixed 24-hour preflight ceiling; catalog flags are not accepted")
				return 2
			}
		}
		if action != "chat-create" && (cmd.Flags().Changed("agent") || cmd.Flags().Changed("account")) {
			fmt.Fprintln(os.Stderr, "commandem: provider and Profile belong to the existing chat epoch; select them with chat-create")
			return 2
		}
		id, _ := cmd.Flags().GetString("id")
		operation := strings.TrimPrefix(action, "chat-")
		request := []string{operation, args[1], id}
		if operation == "create" {
			provider, _ := cmd.Flags().GetString("agent")
			account, _ := cmd.Flags().GetString("account")
			request = append(request, provider, account)
		}
		return cmdChatCheck(cmd, request)
	}
	if action != "list" && action != "draft" && action != "show" && action != "validate" && action != "resolve" && action != "preflight" {
		fmt.Fprintf(os.Stderr, "commandem: unknown gate operation %q (want list|draft|show|validate|resolve|preflight).\n", action)
		return 2
	}
	project, code := resolveProject(args[1])
	if code != 0 {
		return code
	}
	if action == "list" {
		return listGates(cmd, project.Name, project.WorkingDir)
	}
	id, _ := cmd.Flags().GetString("id")
	explicit, _ := cmd.Flags().GetString("file")
	path, err := gatecontract.ContractPath(project.WorkingDir, id, explicit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: gate:", err)
		return 1
	}
	if action == "draft" {
		return draftGate(cmd, project.Name, project.WorkingDir, path, id)
	}
	if action == "show" {
		return showGate(cmd, project.Name, project.WorkingDir, path)
	}
	contract, err := gatecontract.Load(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gate: read %s: %v\n", displayGatePath(project.WorkingDir, path), err)
		return 1
	}
	issues := gatecontract.ValidateContract(contract)
	if contract.Project != project.Name {
		issues = append(issues, gatecontract.ValidationIssue{
			Path: "/project", Code: "mismatch",
			Message: fmt.Sprintf("contract belongs to %q, selected project is %q", contract.Project, project.Name),
		})
	}
	maxAge, _ := cmd.Flags().GetDuration("max-age")
	result := gateCLIResult{
		SchemaVersion: 1, Action: action, Project: project.Name, WorkingDirectory: project.WorkingDir,
		Path: displayGatePath(project.WorkingDir, path), Readiness: contract.Readiness(time.Now(), maxAge),
		Contract: &contract, Issues: issues,
	}
	switch action {
	case "validate":
		return emitGateResult(cmd, result, len(issues) == 0)
	case "resolve":
		if len(result.Issues) != 0 {
			return emitGateResult(cmd, result, false)
		}
		resolved, resolveErr := contract.WithRevision()
		if resolveErr != nil {
			result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/revision", Code: "unavailable", Message: resolveErr.Error()})
			return emitGateResult(cmd, result, false)
		}
		result.Contract = &resolved
		result.Readiness = resolved.Readiness(time.Now(), maxAge)
		return emitGateResult(cmd, result, true)
	case "preflight":
		noWrite, _ := cmd.Flags().GetBool("no-write")
		apply, _ := cmd.Flags().GetBool("apply")
		if cmd.Flags().Changed("no-write") {
			fmt.Fprintln(os.Stderr, "commandem: --no-write is deprecated; preflight now defaults to no writes (use --apply to save evidence).")
		}
		if !contract.Provenance.Reviewed {
			result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/provenance/reviewed", Code: "needs_review", Message: "review the contract before preflight"})
		}
		if len(result.Issues) != 0 {
			return emitGateResult(cmd, result, false)
		}
		resolved, resolveErr := contract.WithRevision()
		if resolveErr != nil {
			result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/revision", Code: "unavailable", Message: resolveErr.Error()})
			return emitGateResult(cmd, result, false)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var preflight gatecontract.GatePreflight
		if withExecution, _ := cmd.Flags().GetBool("execution"); withExecution {
			preflight = gatecontract.PreflightWithExecution(ctx, resolved, project.WorkingDir, time.Now(), nil)
		} else {
			preflight = gatecontract.Preflight(ctx, resolved, project.WorkingDir, time.Now(), nil)
		}
		resolved.Preflight = &preflight
		result.Contract = &resolved
		result.Preflight = &preflight
		result.Readiness = resolved.Readiness(time.Now(), maxAge)
		if apply && !noWrite {
			if saveErr := gatecontract.SavePreflight(path, resolved); saveErr != nil {
				result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/", Code: "write", Message: saveErr.Error()})
				return emitGateResult(cmd, result, false)
			}
			result.Written = true
		}
		return emitGateResult(cmd, result, preflight.Status == gatecontract.PreflightPassed)
	}
	return 2
}

func listGates(cmd *cobra.Command, project, workingDir string) int {
	paths, err := gatecontract.ContractPaths(workingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: gate list:", err)
		return 1
	}
	result := gateCatalogResult{SchemaVersion: 1, Project: project, Contracts: []gateCLIResult{}}
	now := time.Now()
	maxAge, _ := cmd.Flags().GetDuration("max-age")
	for _, path := range paths {
		row := gateCLIResult{SchemaVersion: 1, Action: "list", Project: project,
			WorkingDirectory: workingDir, Path: displayGatePath(workingDir, path)}
		contract, loadErr := gatecontract.Load(path)
		if loadErr != nil {
			row.Readiness = gatecontract.ReadinessFailed
			row.Issues = gatecontract.ValidationIssues{{Path: "/", Code: "decode", Message: loadErr.Error()}}
		} else {
			row.Contract = &contract
			row.Readiness = contract.Readiness(now, maxAge)
			row.Issues = gatecontract.ValidateContract(contract)
			if contract.Project != project {
				row.Issues = append(row.Issues, gatecontract.ValidationIssue{Path: "/project", Code: "mismatch", Message: fmt.Sprintf("contract belongs to %q, selected project is %q", contract.Project, project)})
				row.Readiness = gatecontract.ReadinessFailed
			}
		}
		result.Contracts = append(result.Contracts, row)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(result)
	}
	fmt.Printf("Gates for %s: %d\n", project, len(result.Contracts))
	for _, row := range result.Contracts {
		id := strings.TrimSuffix(filepath.Base(row.Path), filepath.Ext(row.Path))
		if row.Contract != nil {
			id = row.Contract.ID
		}
		fmt.Printf("  %-24s %s\n", id, row.Readiness)
	}
	return 0
}

func draftGate(cmd *cobra.Command, project, workingDir, path, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "commandem: gate draft requires --id so the project filename is explicit")
		return 2
	}
	body, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: gate draft: read input:", err)
		return 1
	}
	var input gateDraftInput
	if err := json.Unmarshal(body, &input); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: gate draft: decode input:", err)
		return 2
	}
	if input.TimeoutSeconds == 0 {
		input.TimeoutSeconds = 600
	}
	if input.FailurePolicy == "" {
		input.FailurePolicy = gatecontract.FailureStop
	}
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: id, Title: input.Title, Project: project, MissionRef: input.MissionRef, Goal: input.Goal,
		Claims: []gatecontract.CompletionClaim{{
			ID: "completion", Statement: input.Claim,
			Evidence: []gatecontract.EvidenceRequirement{{ID: "proof", Kind: gatecontract.EvidenceTest, Path: input.EvidencePath, Description: input.EvidenceDescription}},
			Checks:   []gatecontract.GateCheck{{ID: "verify", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"proof"}, Command: input.Command, WorkingDirectory: ".", TimeoutSeconds: input.TimeoutSeconds, Expected: gatecontract.CheckExpectation{ExitCode: &exit}}},
		}},
		ProtectedInputs: input.ProtectedInputs, MutationPolicy: input.MutationPolicy,
		Aggregation: gatecontract.AggregateAll, FailurePolicy: input.FailurePolicy,
		Limitations: []string{input.Limitation},
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: false},
	}
	issues := gatecontract.ValidateContract(contract)
	result := gateCLIResult{SchemaVersion: 1, Action: "draft", Project: project,
		WorkingDirectory: workingDir, Path: displayGatePath(workingDir, path), Readiness: contract.Readiness(time.Now(), 24*time.Hour), Contract: &contract, Issues: issues}
	if len(issues) != 0 {
		return emitGateResult(cmd, result, false)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/", Code: "exists", Message: "contract already exists; edit the project-owned file rather than replacing it implicitly"})
		return emitGateResult(cmd, result, false)
	} else if !os.IsNotExist(statErr) {
		result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/", Code: "stat", Message: statErr.Error()})
		return emitGateResult(cmd, result, false)
	}
	apply, _ := cmd.Flags().GetBool("apply")
	if apply {
		if err := gatecontract.Save(path, contract); err != nil {
			result.Issues = append(result.Issues, gatecontract.ValidationIssue{Path: "/", Code: "write", Message: err.Error()})
			return emitGateResult(cmd, result, false)
		}
		result.Written = true
	}
	return emitGateResult(cmd, result, true)
}

func showGate(cmd *cobra.Command, project, workingDir, path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gate: read %s: %v\n", displayGatePath(workingDir, path), err)
		return 1
	}
	if _, err := gatecontract.DecodeContract(data); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gate: decode %s: %v\n", displayGatePath(workingDir, path), err)
		return 1
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		_, _ = os.Stdout.Write(data)
		if len(data) == 0 || data[len(data)-1] != '\n' {
			fmt.Println()
		}
		return 0
	}
	var pretty any
	if json.Unmarshal(data, &pretty) != nil {
		return 1
	}
	formatted, _ := json.MarshalIndent(pretty, "", "  ")
	printfGateHeading(project, workingDir, path)
	fmt.Println(string(formatted))
	return 0
}

func emitGateResult(cmd *cobra.Command, result gateCLIResult, ok bool) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		if code := emitJSON(result); code != 0 {
			return code
		}
	} else {
		printfGateHeading(result.Project, result.WorkingDirectory, filepath.Join(result.WorkingDirectory, result.Path))
		if result.Contract != nil {
			fmt.Printf("  %s  %s  %d claim(s)  readiness=%s\n", result.Contract.ID, result.Contract.Revision,
				len(result.Contract.Claims), result.Readiness)
		}
		if result.Preflight != nil {
			fmt.Printf("  preflight=%s  checks=%d  protected-inputs=%d\n",
				result.Preflight.Status, len(result.Preflight.Checks), len(result.Preflight.ProtectedInputs))
			for _, diagnostic := range result.Preflight.Diagnostics {
				where := diagnostic.Path
				if diagnostic.ClaimID != "" {
					where = diagnostic.ClaimID + "/" + diagnostic.CheckID
				}
				fmt.Printf("  - %s: %s (%s)\n", diagnostic.Code, diagnostic.Message, where)
			}
			if result.Written {
				fmt.Println("  saved preflight evidence")
			}
		}
		if result.Action == "preflight" && !result.Written {
			fmt.Println("  nothing was written; use --apply to save preflight evidence")
		}
		for _, validation := range result.Issues {
			fmt.Printf("  - %s: %s [%s]\n", validation.Path, validation.Message, validation.Code)
		}
		if len(result.Issues) == 0 && result.Preflight == nil {
			fmt.Println("  valid")
		}
	}
	if !ok {
		return 1
	}
	return 0
}

func displayGatePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(relative)
	}
	return path
}

func printfGateHeading(project, workingDir, path string) {
	fmt.Printf("Gate for %s (%s)\n", project, displayGatePath(workingDir, path))
}
