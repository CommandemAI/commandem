package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/incognito"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/registry"
)

type privacyCLIResult struct {
	SchemaVersion int                             `json:"schema_version"`
	Project       string                          `json:"project"`
	Policy        privacydata.ProjectPolicy       `json:"policy"`
	Agent         string                          `json:"agent,omitempty"`
	Account       string                          `json:"account,omitempty"`
	Scope         string                          `json:"scope,omitempty"`
	Posture       *privacydata.Posture            `json:"posture,omitempty"`
	Scan          *privacydata.ScanResult         `json:"scan,omitempty"`
	Decision      *privacydata.Decision           `json:"decision,omitempty"`
	ModeDecisions map[string]privacydata.Decision `json:"mode_decisions,omitempty"`
	PrivacyMode   string                          `json:"privacy_mode,omitempty"`
	Retention     *incognito.Support              `json:"retention,omitempty"`
	Unknowns      []string                        `json:"unknowns,omitempty"`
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
	if mode == "evaluate" {
		privacyMode, _ := cmd.Flags().GetString("mode")
		parsedMode, err := privacydata.ParseMode(privacyMode)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", err)
			return 2
		}
		// The preview calls the SAME decision function the launch seam calls.
		// Previously it ran its own unbounded workspace walk while the gate
		// scanned only the prompt, so `evaluate` could report block on a project
		// every real launch allowed (the 2026-09-23 audit defect).
		if _, err := agentaccount.Resolve(agent, account); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", err)
			return 2
		}
		opaqueWorkspace := agent != "local"
		decided, err := privacygate.Decide(privacygate.Request{
			Project:         cfg.Name,
			WorkingDir:      cfg.WorkingDir,
			Provider:        agent,
			Account:         account,
			PrivacyMode:     string(privacydata.ModeStandard),
			OpaqueWorkspace: opaqueWorkspace,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", err)
			return 1
		}
		scan := decided.Scan
		result.ModeDecisions = make(map[string]privacydata.Decision, 3)
		for _, candidate := range []privacydata.Mode{privacydata.ModeStandard, privacydata.ModeIncognito, privacydata.ModeStrict} {
			candidateDecision, applyErr := privacydata.ApplyMode(decided.Decision, candidate)
			if applyErr != nil {
				fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", applyErr)
				return 2
			}
			result.ModeDecisions[string(candidate)] = candidateDecision
		}
		decision := result.ModeDecisions[string(parsedMode)]
		posture := decided.Posture
		result.Scan, result.Decision, result.Posture = &scan, &decision, &posture
		result.Agent, result.Account, result.Scope = agent, decided.Account, string(decided.Scope)
		result.PrivacyMode = string(parsedMode)
		retention := incognito.ProviderSupport(agent)
		result.Retention = &retention
		if posture.Status == privacydata.StatusUnknown {
			result.Unknowns = append(result.Unknowns, "provider_data_use_unknown")
		}
		if opaqueWorkspace {
			result.Unknowns = append(result.Unknowns, "provider_native_workspace_reads_not_fully_observable")
		}
		if scan.Truncated {
			result.Unknowns = append(result.Unknowns, "workspace_scan_truncated_at_cap")
		}
		retentionBlocked := parsedMode != privacydata.ModeStandard && retention.Level != "supported"
		if retentionBlocked {
			result.Unknowns = append(result.Unknowns, "provider_ephemeral_retention_unverified")
		}
		code = printPrivacyResult(result, jsonOut)
		if code == 0 && (decision.Decision == privacydata.DecisionBlock || retentionBlocked) {
			return 3
		}
		return code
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
	result.Scope = string(privacygate.ScopeWorkspace)
	return printPrivacyResult(result, jsonOut)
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
		fmt.Printf("\nDecision · %s (scope %s, mode %s)\n", result.Decision.Decision, result.Scope, result.PrivacyMode)
		fmt.Printf("  Profile         %s/%s (%s)\n", result.Agent, result.Account, result.Decision.ObservedPosture)
		fmt.Printf("  Why             %s\n", result.Decision.Reason)
	}
	if result.Retention != nil {
		fmt.Printf("  Retention       %s · %s\n", result.Retention.Level, result.Retention.Reason)
	}
	if len(result.Unknowns) > 0 {
		fmt.Printf("  Unknowns        %s\n", strings.Join(result.Unknowns, ", "))
	}
	return 0
}
