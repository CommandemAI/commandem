package main

import (
	"context"
	"encoding/json"
	"fmt"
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

func cmdGate(cmd *cobra.Command, args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem gate <show|validate|resolve|preflight> <project> [--id ID|--file PATH]")
		return 2
	}
	action := args[0]
	if action != "show" && action != "validate" && action != "resolve" && action != "preflight" {
		fmt.Fprintf(os.Stderr, "commandem: unknown gate operation %q (want show|validate|resolve|preflight).\n", action)
		return 2
	}
	project, code := resolveProject(args[1])
	if code != 0 {
		return code
	}
	id, _ := cmd.Flags().GetString("id")
	explicit, _ := cmd.Flags().GetString("file")
	path, err := gatecontract.ContractPath(project.WorkingDir, id, explicit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: gate:", err)
		return 1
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
		preflight := gatecontract.Preflight(ctx, resolved, project.WorkingDir, time.Now(), nil)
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
