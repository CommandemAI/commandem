package main

// audit (phase 416): the committee audit -- one structured audit prompt
// fanned out to a PANEL of independent model judges (one per agent family
// you select), then a synthesis that names consensus, disagreements and
// per-judge unique findings. Dry-run by default (--execute spends tokens,
// the review/eval doctrine); local/apple judges are free. The Home panel is
// the phase's next leg and shells this verb.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// auditJudgeNames maps panel labels to llm.Resolve names. "codex" is the
// panel's label for the OpenAI family (the agent the owner knows it as).
var auditJudgeNames = map[string]string{
	"claude": "claude", "codex": "openai",
	"gemini": "gemini", "antigravity": "antigravity", "local": "local", "apple": "apple",
}

func cmdAudit(cmd *cobra.Command, args []string) int {
	judgesCSV, _ := cmd.Flags().GetString("judges")
	agentsCSV, _ := cmd.Flags().GetString("agents")
	modelRaw, _ := cmd.Flags().GetString("model")
	effortRaw, _ := cmd.Flags().GetString("effort")
	thinkingRaw, _ := cmd.Flags().GetString("thinking")
	claudeModel, _ := cmd.Flags().GetString("claude-model")
	question, _ := cmd.Flags().GetString("question")
	execute, _ := cmd.Flags().GetBool("execute")
	jsonOut, _ := cmd.Flags().GetBool("json")
	minConfidence, _ := cmd.Flags().GetInt("min-confidence")
	lensFlag, _ := cmd.Flags().GetString("lens")
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: commandem audit <pattern> [--agents claude,codex] [--model agent=value] [--effort agent=value] [--thinking agent=value] [--question ...] [--execute] [--min-confidence N] [--lens silent-failure]")
		return 2
	}
	if lensFlag != "" && lensFlag != lensSilentFailure {
		fmt.Fprintf(os.Stderr, "commandem: unknown --lens %q (supported: %s)\n", lensFlag, lensSilentFailure)
		return 2
	}
	// Validate explicit panel options before project/material checks so usage
	// errors remain exit 2 even when the repository has nothing to audit.
	if cmd.Flags().Changed("agents") {
		if cmd.Flags().Changed("judges") {
			fmt.Fprintln(os.Stderr, "commandem: use --agents or --judges, not both.")
			return 2
		}
		judgesCSV = agentsCSV
	}
	labels, err := auditAgentLabels(judgesCSV)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	models, err := auditOptionMap(modelRaw, labels, "model")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	// Material: the uncommitted diff, else the last commit (the analysis-verb
	// convention). A question alone is not enough to audit against nothing.
	material, materialKind := auditMaterial(cfg.WorkingDir)
	if material == "" {
		fmt.Fprintf(os.Stderr, "commandem: nothing to audit in %s (no uncommitted diff and no last commit).\n", cfg.Name)
		return 1
	}
	super := resolveRunRole(*cfg, resolveTaskRole(*cfg, "review"), "", "")
	if modelRaw == "" && claudeModel == "" && !cmd.Flags().Changed("agents") && !cmd.Flags().Changed("judges") {
		super = reviewRole(*cfg, material, explicitCommandRole(cmd))
	}
	if modelRaw == "" && claudeModel == "" && !cmd.Flags().Changed("agents") && !cmd.Flags().Changed("judges") {
		labels, err = auditAgentLabels(super.Agent)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
	}
	efforts, err := auditOptionMap(effortRaw, labels, "effort")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	thinkings, err := auditOptionMap(thinkingRaw, labels, "thinking")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if strings.TrimSpace(claudeModel) != "" {
		if !auditContainsLabel(labels, "claude") {
			fmt.Fprintln(os.Stderr, "commandem: --claude-model requires claude in --agents.")
			return 2
		}
		if current := models["claude"]; current != "" && current != claudeModel {
			fmt.Fprintln(os.Stderr, "commandem: --claude-model conflicts with --model claude=...")
			return 2
		}
		models["claude"] = claudeModel
	}

	// The panel: label -> provider, availability honest per seat.
	type seat struct {
		label     string
		resolved  string
		options   llm.QueryOptions
		p         llm.Provider
		available bool
	}
	// The local provider's Available() reads COMMANDEM_LOCAL_LLM_URL only (a
	// deliberate hot-path economy in Route); a panel invocation can afford
	// ONE discovery probe so a running ollama/LM Studio seats the free judge
	// with zero config (the dry run's own smoke caught this gap).
	if auditContainsLabel(labels, "local") {
		ctx, cancel := context.WithTimeout(cmd.Context(), 3*time.Second)
		if os.Getenv("COMMANDEM_LOCAL_LLM_URL") == "" {
			if base, err := localchat.ResolveServer(ctx); err == nil {
				os.Setenv("COMMANDEM_LOCAL_LLM_URL", base)
			}
		}
		// The provider's model default is a placeholder; seat the judge with
		// the server's first real model when none is configured.
		if base := os.Getenv("COMMANDEM_LOCAL_LLM_URL"); base != "" &&
			os.Getenv("COMMANDEM_LOCAL_LLM_MODEL") == "" {
			if models, err := llm.ListLocalModels(ctx, base); err == nil && len(models) > 0 {
				os.Setenv("COMMANDEM_LOCAL_LLM_MODEL", models[0])
			}
		}
		cancel()
	}

	var panel []seat
	for _, label := range labels {
		resolved := auditJudgeNames[label]
		opts := llm.QueryOptions{Model: models[label], Effort: efforts[label], Thinking: thinkings[label]}
		if opts.Model == "" || opts.Effort == "" {
			binding := resolveRunRole(*cfg, resolveTaskRole(*cfg, "review"), label, opts.Model)
			if modelRaw == "" && claudeModel == "" && !cmd.Flags().Changed("agents") && !cmd.Flags().Changed("judges") {
				binding = super
			}
			discloseRole(binding)
			opts.Model = binding.Model
			if opts.Effort == "" {
				opts.Effort = binding.Effort
			}
		}
		p, err := llm.ResolveConfigured(resolved, opts)
		if super.Role == roles.Trivial && modelRaw == "" && claudeModel == "" && !cmd.Flags().Changed("agents") && !cmd.Flags().Changed("judges") {
			p, err = configuredRoleProvider(super)
			if err == nil {
				resolved = p.Name()
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s seat: %v\n", label, err)
			return 2
		}
		panel = append(panel, seat{label: label, resolved: resolved, options: opts, p: p, available: p.Available()})
	}

	subject := fmt.Sprintf("%s of project %s", materialKind, cfg.Name)

	// Budget the material to the SMALLEST window on the panel (a 4k-window
	// local judge must see the same capped material, not error).
	budget := 0
	for _, s := range panel {
		if !s.available {
			continue
		}
		if b := llm.InputCharBudget(s.p, 1600); budget == 0 || b < budget {
			budget = b
		}
	}
	if budget > 0 && len(material) > budget {
		material = material[:budget] + "\n... (material truncated to fit the smallest judge's context window)"
	}

	if !execute {
		fmt.Printf("commandem: committee audit (dry run) -- %s\n", subject)
		for _, s := range panel {
			state := "ready"
			if !s.available {
				state = "UNAVAILABLE (will be skipped)"
			}
			cost := "free"
			if c := s.p.CostPerMillionTokens(); c > 0 {
				cost = fmt.Sprintf("~$%.2f/M tokens", c)
			}
			fmt.Printf("  agent %-13s %-30s %s  model=%s effort=%s thinking=%s\n",
				s.label, state, cost, auditOptionDisplay(s.options.Model), auditOptionDisplay(s.options.Effort), auditOptionDisplay(s.options.Thinking))
		}
		fmt.Printf("  material: %d chars (%s)\n", len(material), materialKind)
		if question != "" {
			fmt.Printf("  question: %s\n", question)
		}
		fmt.Printf("  min-confidence: %d (findings scored lower are hidden by default, never dropped from --json; 0 shows everything)\n", minConfidence)
		lensDesc := lensFlag
		if lensDesc == "" {
			lensDesc = "(default: silent-failure runs automatically only when a free judge is seated)"
		}
		fmt.Printf("  lens: %s\n", lensDesc)
		fmt.Println("commandem: run with --execute to spend the panel's tokens (local/apple judges are free).")
		return 0
	}

	var judges []audit.Judge
	var cheapest llm.Provider
	for _, s := range panel {
		if !s.available {
			fmt.Fprintf(os.Stderr, "commandem: judge %s is unavailable; the panel proceeds without it.\n", s.label)
			continue
		}
		judges = append(judges, audit.Judge{Name: s.label, Q: s.p})
		if cheapest == nil || s.p.CostPerMillionTokens() < cheapest.CostPerMillionTokens() {
			cheapest = s.p
		}
	}
	if len(judges) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no selected judge is available.")
		return 1
	}
	fmt.Fprintf(os.Stderr, "commandem: auditing with %d judge(s)...\n", len(judges))
	verdicts := audit.Run(judges, audit.Prompt(subject, question, material))

	// Confidence pass (Mission 841): split each judge's raw findings and
	// score them 0-100 against a false-positive rubric, via the cheapest
	// available judge (reused, not a fresh provider resolution -- the
	// scoring call stays "cheap" by riding the panel's cheapest seat). A
	// finding below minConfidence is marked Hidden, never removed -- the
	// raw per-judge text printed below still carries it, and --json marks
	// every finding so nothing silently shrinks unexplained.
	scoredFindings, filteredCount := audit.ApplyConfidence(verdicts, cheapest, minConfidence)
	synthesisVerdicts := filterVerdictsForSynthesis(verdicts, scoredFindings)

	synthesis := ""
	if len(judges) > 1 {
		if out, err := cheapest.Query(audit.SynthesisPrompt(subject, synthesisVerdicts), 1200); err == nil {
			synthesis = strings.TrimSpace(out)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: synthesis failed (%v); the per-judge verdicts below stand alone.\n", err)
		}
	}

	// Silent-failure lens (Mission 842): a named review focus folded into
	// the default panel ONLY when a free judge is seated ("if cheap");
	// --lens silent-failure forces it on the cheapest available judge
	// regardless. The deterministic pre-pass always runs (it's free) even
	// when no judge can verify it, so candidates are never silently lost.
	var lensResult *SilentFailureReview
	wantLens := lensFlag == lensSilentFailure
	var lensQuerier llm.Provider
	var lensProviderName string
	for _, s := range panel {
		if s.available && s.p.CostPerMillionTokens() == 0 {
			lensQuerier = s.p
			lensProviderName = s.label
			break
		}
	}
	if lensFlag == "" && lensQuerier != nil {
		wantLens = true
	}
	if wantLens {
		q, name := lensQuerier, lensProviderName
		if q == nil {
			q, name = cheapest, "cheapest available judge"
		}
		result := runSilentFailureLens(cfg.WorkingDir, material, q, name)
		result.Project = cfg.Name
		lensResult = &result
	} else if lensFlag == "" {
		fmt.Fprintln(os.Stderr, "commandem: silent-failure lens skipped (no free judge seated in the panel; add local/apple or pass --lens silent-failure to force).")
	}

	// Durable record, append-only (audits.jsonl under the support dir).
	judgeModels := make(map[string]string, len(panel))
	judgeConfig := make(map[string]any, len(panel))
	for _, s := range panel {
		legacyModel := s.options.Model
		if legacyModel == "" {
			legacyModel = s.resolved
		}
		judgeModels[s.label] = legacyModel
		judgeConfig[s.label] = map[string]string{
			"agent": s.label, "model": auditOptionDisplay(s.options.Model),
			"effort": auditOptionDisplay(s.options.Effort), "thinking": auditOptionDisplay(s.options.Thinking),
		}
	}
	rec := map[string]any{
		"ts": time.Now().UTC().Format(time.RFC3339), "project": cfg.Name,
		"subject": subject, "question": question,
		"judge_models": judgeModels, "judge_config": judgeConfig, "verdicts": verdicts, "synthesis": synthesis,
		// scored_findings carries EVERY finding, visible or hidden, marked --
		// never silently dropped. findings is the final filtered view (the
		// nitpick a low-confidence score hides from here still appears above
		// in raw "verdicts" AND in scored_findings with hidden=true).
		"min_confidence": minConfidence, "filtered_count": filteredCount,
		"scored_findings": scoredFindings, "findings": visibleFindings(scoredFindings),
	}
	if lensResult != nil {
		rec["silent_failure"] = lensResult
	}
	if line, err := json.Marshal(rec); err == nil {
		_ = store.AppendLine(support.Path("audits.jsonl"), line, 0o600)
	}

	if jsonOut {
		return emitJSON(rec)
	}
	for _, v := range verdicts {
		fmt.Printf("\n== judge %s ==\n", v.Judge)
		if v.Err != "" {
			fmt.Printf("abstained: %s\n", v.Err)
			continue
		}
		total, shown := 0, 0
		for _, sf := range scoredFindings {
			if sf.Judge != v.Judge {
				continue
			}
			total++
			if sf.Hidden {
				continue
			}
			fmt.Println(sf.Text)
			shown++
		}
		if total == 0 {
			fmt.Println(v.Findings)
		} else if shown == 0 {
			fmt.Println("  (all findings scored below the confidence threshold; --min-confidence 0 to show)")
		}
	}
	if filteredCount > 0 {
		fmt.Printf("\n%d low-confidence finding(s) hidden, --min-confidence 0 to show.\n", filteredCount)
	}
	if lensResult != nil {
		fmt.Printf("\n== silent-failure lens (%s) ==\n", lensResult.Provider)
		printSilentFailureReview(*lensResult)
	}
	if synthesis != "" {
		fmt.Printf("\n== committee report ==\n%s\n", synthesis)
	}
	return 0
}

// filterVerdictsForSynthesis rebuilds each verdict's Findings text from
// only the VISIBLE (non-hidden) scored findings, so the committee
// synthesis names consensus/disagreement over confident findings only
// (Mission 841: "the synthesis step drops sub-80 findings before
// consensus/disagreement naming"). The raw, unfiltered verdicts and the
// full scored list passed to the caller still carry every finding -- only
// the text fed to the synthesis prompt is narrowed.
func filterVerdictsForSynthesis(verdicts []audit.Verdict, scored []audit.ScoredFinding) []audit.Verdict {
	out := make([]audit.Verdict, len(verdicts))
	for i, v := range verdicts {
		out[i] = v
		if v.Err != "" {
			continue
		}
		var visible []string
		for _, sf := range scored {
			if sf.Judge == v.Judge && !sf.Hidden {
				visible = append(visible, sf.Text)
			}
		}
		if len(visible) == 0 {
			out[i].Findings = "NO FINDINGS ABOVE THE CONFIDENCE THRESHOLD"
		} else {
			out[i].Findings = strings.Join(visible, "\n")
		}
	}
	return out
}

// visibleFindings returns only the non-hidden scored findings -- the
// "final" filtered view the JSON "findings" key exposes, distinct from
// "scored_findings" (everything, marked) so a consumer that just wants
// the confident result set doesn't have to filter Hidden itself.
func visibleFindings(scored []audit.ScoredFinding) []audit.ScoredFinding {
	out := make([]audit.ScoredFinding, 0, len(scored))
	for _, sf := range scored {
		if !sf.Hidden {
			out = append(out, sf)
		}
	}
	return out
}

func auditAgentLabels(raw string) ([]string, error) {
	var labels []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		label := strings.ToLower(strings.TrimSpace(part))
		if label == "openai" {
			label = "codex"
		}
		if label == "" {
			continue
		}
		if _, ok := auditJudgeNames[label]; !ok {
			return nil, fmt.Errorf("unknown audit agent %q (agents: claude, codex, gemini, antigravity, local, apple)", label)
		}
		if seen[label] {
			return nil, fmt.Errorf("audit agent %q was selected more than once", label)
		}
		seen[label] = true
		labels = append(labels, label)
	}
	if len(labels) == 0 {
		return nil, fmt.Errorf("--agents named no agents")
	}
	return labels, nil
}

func auditOptionMap(raw string, labels []string, flag string) (map[string]string, error) {
	values := map[string]string{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return values, nil
	}
	if !strings.Contains(raw, "=") {
		if len(labels) != 1 {
			return nil, fmt.Errorf("--%s needs agent=value assignments when more than one agent is selected", flag)
		}
		values[labels[0]] = raw
		return values, nil
	}
	for _, assignment := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(assignment, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "openai" {
			key = "codex"
		}
		value = strings.TrimSpace(value)
		if !ok || key == "" || value == "" {
			return nil, fmt.Errorf("invalid --%s assignment %q (want agent=value)", flag, assignment)
		}
		if !auditContainsLabel(labels, key) {
			return nil, fmt.Errorf("--%s configures %q, which is not selected in --agents", flag, key)
		}
		if _, exists := values[key]; exists {
			return nil, fmt.Errorf("--%s configures %q more than once", flag, key)
		}
		values[key] = value
	}
	return values, nil
}

func auditContainsLabel(labels []string, want string) bool {
	for _, label := range labels {
		if label == want {
			return true
		}
	}
	return false
}

func auditOptionDisplay(value string) string {
	if strings.TrimSpace(value) == "" || strings.EqualFold(value, "default") {
		return "default"
	}
	return value
}

// auditMaterial returns the project's uncommitted diff, else its last
// commit's patch, with a label naming which it was.
func auditMaterial(dir string) (string, string) {
	if out, err := exec.Command("git", "-C", dir, "diff", "HEAD").Output(); err == nil &&
		len(strings.TrimSpace(string(out))) > 0 {
		return string(out), "uncommitted diff"
	}
	if out, err := exec.Command("git", "-C", dir, "show", "HEAD", "--stat", "--patch").Output(); err == nil &&
		len(strings.TrimSpace(string(out))) > 0 {
		return string(out), "last commit"
	}
	return "", ""
}
