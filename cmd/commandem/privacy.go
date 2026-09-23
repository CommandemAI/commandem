package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

type privacyCLIResult struct {
	SchemaVersion int                       `json:"schema_version"`
	Project       string                    `json:"project"`
	Policy        privacydata.ProjectPolicy `json:"policy"`
	Agent         string                    `json:"agent,omitempty"`
	Account       string                    `json:"account,omitempty"`
	Posture       *privacydata.Posture      `json:"posture,omitempty"`
	Scan          *privacydata.ScanResult   `json:"scan,omitempty"`
	Decision      *privacydata.Decision     `json:"decision,omitempty"`
}

func cmdPrivacy(cmd *cobra.Command, args []string) int {
	mode := "show"
	if len(args) > 0 && (args[0] == "show" || args[0] == "scan" || args[0] == "evaluate") {
		mode, args = args[0], args[1:]
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem privacy [show|scan|evaluate] <project>")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	cfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: privacy:", err)
		return 1
	}
	if err := privacydata.ValidateProjectPolicy(cfg.Privacy); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: privacy:", err)
		return 2
	}
	result := privacyCLIResult{SchemaVersion: 1, Project: cfg.Name, Policy: cfg.Privacy}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if mode == "show" {
		return printPrivacyResult(result, jsonOut)
	}
	paths, _ := cmd.Flags().GetStringSlice("path")
	maxFiles, _ := cmd.Flags().GetInt("max-files")
	maxMB, _ := cmd.Flags().GetInt64("max-mb")
	scan, err := privacydata.ScanProject(cfg.WorkingDir, cfg.Privacy, privacydata.ScanOptions{
		Paths: paths, MaxFiles: maxFiles, MaxBytes: maxMB << 20,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: privacy scan:", err)
		return 1
	}
	result.Scan = &scan
	if mode == "scan" {
		return printPrivacyResult(result, jsonOut)
	}
	agent, _ := cmd.Flags().GetString("agent")
	if strings.TrimSpace(agent) == "" {
		agent = strings.TrimSpace(cfg.Agent)
	}
	if agent == "" {
		agent = "claude"
	}
	account, _ := cmd.Flags().GetString("account")
	if account == "" {
		account = agentaccount.DefaultName
	}
	profile, err := agentaccount.Resolve(agent, account)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", err)
		return 2
	}
	posture := agentaccount.EffectiveDataUse(agent, profile, time.Now())
	decision := privacydata.EvaluateProject(cfg.Privacy, posture.Status, scan)
	result.Agent, result.Account, result.Posture, result.Decision = agent, profile.Name, &posture, &decision
	code = printPrivacyResult(result, jsonOut)
	if code == 0 && decision.Decision == privacydata.DecisionBlock {
		return 3
	}
	return code
}

func printPrivacyResult(result privacyCLIResult, jsonOut bool) int {
	if jsonOut {
		return emitJSON(result)
	}
	policy := result.Policy
	fmt.Printf("Privacy · %s\n", result.Project)
	fmt.Printf("  classification  %s\n", policy.EffectiveClassification())
	fmt.Printf("  minimum posture %s\n", policy.EffectiveMinimumPosture())
	if len(policy.RestrictedPaths) > 0 {
		fmt.Printf("  restricted      %s\n", strings.Join(policy.RestrictedPaths, ", "))
	}
	if len(policy.Categories) > 0 {
		fmt.Printf("  categories      %s\n", strings.Join(policy.Categories, ", "))
	}
	if result.Scan != nil {
		fmt.Printf("\nLocal scan · %d files · %d findings", result.Scan.FilesScanned, len(result.Scan.Findings))
		if result.Scan.Truncated {
			fmt.Print(" · truncated at configured cap")
		}
		fmt.Println()
		for _, finding := range result.Scan.Findings {
			location := finding.Path
			if finding.Line > 0 {
				location += fmt.Sprintf(":%d", finding.Line)
			}
			fmt.Printf("  %-8s %-18s %-20s %s\n", finding.Severity, finding.Category, finding.Kind, location)
		}
	}
	if result.Decision != nil {
		fmt.Printf("\nDecision · %s\n", result.Decision.Decision)
		fmt.Printf("  Profile         %s/%s (%s)\n", result.Agent, result.Account, result.Decision.ObservedPosture)
		fmt.Printf("  Why             %s\n", result.Decision.Reason)
	}
	return 0
}
