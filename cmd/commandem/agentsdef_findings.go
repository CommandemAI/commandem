package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/agentdef/findings"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const agentFindingsMaxInputBytes = 1024 * 1024

type agentFindingLocation struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Valid  bool   `json:"valid"`
	Reason string `json:"reason,omitempty"`
}

type agentFindingsCheck struct {
	AllValid bool                   `json:"all_valid"`
	Results  []agentFindingLocation `json:"results"`
	Limits   []string               `json:"limits"`
}

// This consumer retains at most 1 MiB plus a one-byte overflow probe. That
// byte cap does not bound a blocking reader's duration or underlying traffic.
// Errors return no result: prefixes from failed Git operations are not proof.
func checkAgentFindings(ctx context.Context, workingDir string, input io.Reader) (agentFindingsCheck, string, error) {
	data, err := io.ReadAll(io.LimitReader(input, int64(agentFindingsMaxInputBytes)+1))
	if err != nil {
		return agentFindingsCheck{}, "invalid findings report", fmt.Errorf("could not read bounded stdin")
	}
	if len(data) > agentFindingsMaxInputBytes {
		return agentFindingsCheck{}, "invalid findings report", fmt.Errorf("stdin exceeds 1 MiB")
	}
	parsed, err := findings.Parse(data)
	if err != nil {
		// Parse errors can quote submitted grades or malformed scalar text.
		// Report the category without turning rejected input into diagnostics.
		return agentFindingsCheck{}, "invalid findings report", fmt.Errorf("report structure or fields invalid")
	}
	rows, err := findings.ValidateAtHEAD(ctx, workingDir, parsed)
	if err != nil {
		return agentFindingsCheck{}, "findings evidence unavailable", fmt.Errorf("Git location evidence could not be obtained")
	}
	result := agentFindingsCheck{AllValid: true, Results: []agentFindingLocation{}, Limits: []string{
		fmt.Sprintf("Input: at most 1 MiB plus one overflow-detection byte; at most %d findings under the existing parser.", findings.MaxFindings),
		"Checks cited regular-file locations at one internally observed HEAD, not bug truth or submitted grades.",
		"The observed commit ID is not returned; continued HEAD stability is not checked.",
		"Existing findings-validator Git resource and cancellation limits apply; stdin byte limits do not bound elapsed time or supervise descendants.",
	}}
	for _, row := range rows {
		result.Results = append(result.Results, agentFindingLocation{File: row.Finding.File, Line: row.Finding.Line, Valid: row.Valid, Reason: row.Reason})
		if !row.Valid {
			result.AllValid = false
		}
	}
	return result, "", nil
}

func printAgentFindingsCheck(out io.Writer, result agentFindingsCheck) error {
	if _, err := fmt.Fprintf(out, "Findings location check: all_valid=%t.\n", result.AllValid); err != nil {
		return err
	}
	for _, row := range result.Results {
		if _, err := fmt.Fprintf(out, "  %q:%d: valid=%t (reason=%q).\n", row.File, row.Line, row.Valid, row.Reason); err != nil {
			return err
		}
	}
	for _, limit := range result.Limits {
		if _, err := fmt.Fprintf(out, "  Limit: %s\n", limit); err != nil {
			return err
		}
	}
	return nil
}

// runAgentFindingsCheck takes selected project state and explicit streams so
// fixture tests need no global registry, HOME or os.Stdin mutation.
func runAgentFindingsCheck(ctx context.Context, workingDir string, input io.Reader, output, errorOutput io.Writer, machine bool) int {
	result, prefix, err := checkAgentFindings(ctx, workingDir, input)
	if err != nil {
		fmt.Fprintf(errorOutput, "commandem: %s: %q\n", prefix, err.Error())
		return 1
	}
	if machine {
		err = json.NewEncoder(output).Encode(map[string]any{"findings": result})
	} else {
		err = printAgentFindingsCheck(output, result)
	}
	if err != nil {
		fmt.Fprintln(errorOutput, "commandem: write findings check failed")
		return 1
	}
	if !result.AllValid {
		return 1
	}
	return 0
}

// InspectionPath and LoadFromCollect deliberately bypass registry.Load/Dir:
// a read-only findings check must not migrate the legacy support directory.
func resolveAgentFindingsWorkingDir(cmd *cobra.Command, pattern string) (string, int) {
	root := support.InspectionPath()
	if root == "" {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: findings check cannot resolve support directory")
		return "", 1
	}
	configs, invalid, err := registry.LoadFromCollect(filepath.Join(root, "projects"))
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: findings check cannot read registry")
		return "", 1
	}
	// A malformed declaration could hide an otherwise ambiguous project;
	// do not silently select from a partial registry for evidence checks.
	if len(invalid) != 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: findings check cannot select from registry with %d invalid project declaration(s)\n", len(invalid))
		return "", 1
	}
	hit := matchProject(pattern, registry.ToProjects(configs))
	if hit == nil {
		return "", 1
	}
	return hit.WorkingDir, 0
}

func cmdAgentsFindingsCheck(cmd *cobra.Command, args []string) int {
	var unsupported string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if f.Name != "check-findings" && f.Name != "json" && unsupported == "" {
			unsupported = f.Name
		}
	})
	if unsupported != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: findings check does not support --%s; stdin-only location check, no writes.\n", unsupported)
		return 2
	}
	source, _ := cmd.Flags().GetString("check-findings")
	if len(args) != 1 || source != "-" {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: commandem agents <project> --check-findings - [--json] (stdin only)")
		return 2
	}
	workingDir, code := resolveAgentFindingsWorkingDir(cmd, args[0])
	if code != 0 {
		return code
	}
	machine, _ := cmd.Flags().GetBool("json")
	ctx := cmd.Context()
	// Early inspection deliberately does not call Cobra Execute, which would
	// normally install the default context before invoking a command handler.
	if ctx == nil {
		ctx = context.Background()
	}
	return runAgentFindingsCheck(ctx, workingDir, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), machine)
}
