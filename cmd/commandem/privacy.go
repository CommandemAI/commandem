package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/incognito"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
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
	// Effective states what the gate will do, and why (additive; `show` only).
	Effective *privacyEffective `json:"effective,omitempty"`
	// Categories are the finding kinds of a labelled owner message (evaluate).
	Categories []string `json:"categories,omitempty"`
}

type privacyRuleLine struct {
	Rule   string `json:"rule"`
	Source string `json:"source,omitempty"`
	Why    string `json:"why"`
}

type privacyEffective struct {
	OwnerMessages   privacyRuleLine `json:"owner_messages"`
	InsertedContent privacyRuleLine `json:"inserted_content"`
	NonOwnerContent privacyRuleLine `json:"non_owner_content"`
	UnattendedRuns  privacyRuleLine `json:"unattended_runs"`
	Credentials     privacyRuleLine `json:"credentials"`
	NotCovered      string          `json:"not_covered"`
	// Additive: the rule and its source for personal data per authorship
	// (contract/vocab.json chat_privacy_authorship), in a watched chat.
	Authorship map[string]privacyRuleLine `json:"authorship,omitempty"`
	// Additive: what is refused whatever the two settings say.
	AlwaysRefused []string `json:"always_refused,omitempty"`
}

// effectivePrivacy states what the gate does with personal data in this
// project. Default (owner decision 2026-11-13): log only, for every
// authorship, watched or unattended. The two settings only make it stricter.
func effectivePrivacy(project string, policy privacydata.ProjectPolicy) *privacyEffective {
	sourceWhy := func(key, source string) string {
		return map[string]string{
			privacygate.SourceDefault: "built-in default; no setting",
			privacygate.SourceGlobal:  "global setting " + key,
			privacygate.SourceProject: "this project's setting (commandem prefs " + key + " <value> <project>)",
		}[source]
	}
	meaning := map[string]string{
		privacygate.RuleLabel: "sent, with a label and a receipt",
		privacygate.RuleAsk:   "refused until you acknowledge it once",
		privacygate.RuleBlock: "refused",
	}
	owner, ownerSource := support.ReadOwnerMessagesRule(project)
	other, otherSource := support.ReadOtherMessagesRule(project)
	ownerWhy := meaning[owner] + "; " + sourceWhy("privacy_owner_messages", ownerSource)
	otherWhy := meaning[other] + "; " + sourceWhy("privacy_other_messages", otherSource)
	unattended := privacyRuleLine{Rule: other, Source: otherSource, Why: otherWhy}
	if other == privacygate.RuleAsk {
		unattended.Rule = "refuse"
		unattended.Why = "refused: the setting is ask and no one is there to answer; " + sourceWhy("privacy_other_messages", otherSource)
	}
	e := &privacyEffective{
		OwnerMessages:   privacyRuleLine{Rule: owner, Source: ownerSource, Why: ownerWhy},
		InsertedContent: privacyRuleLine{Rule: owner, Source: ownerSource, Why: "text something else placed in the composer that you sent counts as yours, labelled 'includes inserted content'"},
		NonOwnerContent: privacyRuleLine{Rule: other, Source: otherSource, Why: "relayed notes, automatic turns, agents and unknown clients: " + otherWhy},
		UnattendedRuns:  unattended,
		Credentials:     privacyRuleLine{Rule: "refuse", Why: "credential-like material is always blocked"},
		NotCovered:      "files an agent reads after launch and where it sends them; see autopilot --sandbox and the egress allow-list",
		Authorship:      map[string]privacyRuleLine{},
		AlwaysRefused: []string{
			"credentials",
			"confidential or restricted projects, an explicit minimum posture and restricted paths, when the provider posture does not satisfy them",
			"strict mode with a provider that is neither local nor no-training",
			"your configured sensitive patterns and declared data categories (acknowledge in the app, in a watched chat)",
		},
	}
	for _, a := range privacygate.AuthorshipValues {
		line := privacyRuleLine{Rule: other, Source: otherSource, Why: otherWhy}
		if a == privacygate.AuthorOwnerComposed || a == privacygate.AuthorOwnerRelayed {
			line = privacyRuleLine{Rule: owner, Source: ownerSource, Why: ownerWhy}
		}
		e.Authorship[string(a)] = line
	}
	switch c := policy.EffectiveClassification(); {
	case c == privacydata.ClassificationConfidential || c == privacydata.ClassificationRestricted:
		// The two settings never apply here: the gate decides on the provider
		// posture alone (privacy.EvaluateProject), then labels what it sends
		// (privacygate.RowPostureLabel). Report that, not the settings.
		classified := func(key, rule, source string) privacyRuleLine {
			why := "this project is " + string(c) + ": the provider posture decides. When it satisfies the project, personal data is sent with a label and a receipt; when it does not, everything is refused. "
			if source == privacygate.SourceDefault {
				why += key + " is not applied here"
			} else {
				why += "your " + key + " = " + rule + " is not applied here"
			}
			return privacyRuleLine{Rule: privacygate.RuleLabel, Source: privacygate.SourceClassification, Why: why}
		}
		ownerLine := classified("privacy_owner_messages", owner, ownerSource)
		otherLine := classified("privacy_other_messages", other, otherSource)
		e.OwnerMessages, e.InsertedContent = ownerLine, ownerLine
		e.NonOwnerContent, e.UnattendedRuns = otherLine, otherLine
		for _, a := range privacygate.AuthorshipValues {
			if a == privacygate.AuthorOwnerComposed || a == privacygate.AuthorOwnerRelayed {
				e.Authorship[string(a)] = ownerLine
			} else {
				e.Authorship[string(a)] = otherLine
			}
		}
	case len(policy.Categories) > 0:
		e.OwnerMessages.Why += "; declared data categories still require acknowledgement"
	}
	return e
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
		result.Effective = effectivePrivacy(cfg.Name, cfg.Privacy)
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
		// The preview consumes the SAME inputs the send does. Given the draft
		// (--text-file, or - for stdin) it scans that text with the declared
		// authorship; without it, the prompt is empty and the result says so.
		var prompt string
		textFile, _ := cmd.Flags().GetString("text-file")
		if textFile != "" {
			var raw []byte
			var rerr error
			if textFile == "-" {
				raw, rerr = io.ReadAll(io.LimitReader(os.Stdin, 1<<20+1))
			} else {
				raw, rerr = os.ReadFile(textFile)
			}
			if rerr != nil || len(raw) > 1<<20 {
				fmt.Fprintln(os.Stderr, "commandem: privacy evaluate: could not read the text (max 1 MiB)")
				return 2
			}
			prompt = string(raw)
		}
		authorship, _ := cmd.Flags().GetString("authorship")
		decideMode := func(m privacydata.Mode) (privacygate.Result, error) {
			return privacygate.Decide(privacygate.Request{
				Project:         cfg.Name,
				WorkingDir:      cfg.WorkingDir,
				Provider:        agent,
				Account:         account,
				Prompt:          prompt,
				Authorship:      authorship,
				PrivacyMode:     string(m),
				OpaqueWorkspace: opaqueWorkspace,
			})
		}
		decided, err := decideMode(privacydata.ModeStandard)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", err)
			return 1
		}
		scan := decided.Scan
		result.ModeDecisions = make(map[string]privacydata.Decision, 3)
		var chosen privacygate.Result
		for _, candidate := range []privacydata.Mode{privacydata.ModeStandard, privacydata.ModeIncognito, privacydata.ModeStrict} {
			candidateResult, decideErr := decideMode(candidate)
			if decideErr != nil {
				fmt.Fprintln(os.Stderr, "commandem: privacy evaluate:", decideErr)
				return 2
			}
			result.ModeDecisions[string(candidate)] = candidateResult.Decision
			if candidate == parsedMode {
				chosen = candidateResult
			}
		}
		result.Categories = chosen.Categories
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
	if e := result.Effective; e != nil {
		fmt.Println("\nEffective rule")
		fmt.Printf("  Owner-written messages  %-8s (%s)\n", e.OwnerMessages.Rule, e.OwnerMessages.Why)
		fmt.Printf("  Inserted or relayed     %-8s (%s)\n", e.InsertedContent.Rule, e.InsertedContent.Why)
		fmt.Printf("  Text you did not write  %-8s (%s)\n", e.NonOwnerContent.Rule, e.NonOwnerContent.Why)
		fmt.Printf("  Unattended runs         %-8s (%s)\n", e.UnattendedRuns.Rule, e.UnattendedRuns.Why)
		fmt.Printf("  Credentials             %-8s (%s)\n", e.Credentials.Rule, e.Credentials.Why)
		fmt.Printf("  Not covered             %s\n", e.NotCovered)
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
		if result.Decision.Labelled {
			fmt.Printf("  Label           sent with a label (%s; rule %s, %s)\n", strings.Join(result.Categories, ", "), result.Decision.RuleID, result.Decision.RuleSource)
		}
	}
	if result.Retention != nil {
		fmt.Printf("  Retention       %s · %s\n", result.Retention.Level, result.Retention.Reason)
	}
	if len(result.Unknowns) > 0 {
		fmt.Printf("  Unknowns        %s\n", strings.Join(result.Unknowns, ", "))
	}
	return 0
}
