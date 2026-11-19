package main

// `commandem measure` -- the context-effectiveness harness (roadmap phase 51).
// A with/without A/B over the context commandem injects (standing directives,
// recipes, memory seeds) scored by DETERMINISTIC checkers (internal/ctxeval).
// Dry-run by default (the plan is free); --execute spends provider tokens
// (confirmed once); every result appends to measurements.jsonl so evidence
// ACCUMULATES across runs, summarized by --history. The defensive claim this
// backs: commandem's injected context is MEASURED, the inert gets pruned, and
// anyone can re-run the measurement on their own machine.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/skill"
	"github.com/CommandemAI/commandem/internal/support"
)

func measurementsPath() string { return support.Path("measurements.jsonl") }

// measureKind maps the positional subject to a ctxeval kind filter.
func measureKind(args []string) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	switch strings.ToLower(args[0]) {
	case "all":
		return "", true
	case "directives", "directive":
		return ctxeval.KindDirective, true
	case "recipes", "recipe":
		return ctxeval.KindRecipe, true
	case "seeds", "seed":
		return ctxeval.KindSeed, true
	case "brief", "project-brief":
		return "project-brief", true
	}
	return "", false
}

func cmdMeasure(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	execute, _ := cmd.Flags().GetBool("execute")
	yes, _ := cmd.Flags().GetBool("yes")
	trials, _ := cmd.Flags().GetInt("trials")
	skillRef, _ := cmd.Flags().GetString("skill")
	model, _ := cmd.Flags().GetString("model")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens")
	history, _ := cmd.Flags().GetBool("history")
	costs, _ := cmd.Flags().GetBool("costs")
	md, _ := cmd.Flags().GetBool("md")
	taskIDs, _ := cmd.Flags().GetStringSlice("task")
	maxCalls, _ := cmd.Flags().GetInt("max-calls")
	offlinePlan, _ := cmd.Flags().GetBool("offline-plan")
	privacyPreflight, _ := cmd.Flags().GetBool("privacy-preflight")
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: measure accepts at most one battery subject")
		return 2
	}
	if trials <= 0 || maxTokens <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: --trials and --max-tokens must be positive")
		return 2
	}
	if maxCalls < 0 || (cmd.Flags().Changed("max-calls") && maxCalls == 0) {
		fmt.Fprintln(os.Stderr, "commandem: an explicit --max-calls must be positive")
		return 2
	}
	if cmd.Flags().Changed("task") && len(taskIDs) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --task must select at least one exact task ID")
		return 2
	}
	if offlinePlan && (execute || history || costs || yes || md || cmd.Flags().Changed("post") || skillRef != "") {
		fmt.Fprintln(os.Stderr, "commandem: --offline-plan is preparation only; no execute, history, costs, skill, post, yes, or md")
		return 2
	}
	if privacyPreflight && (offlinePlan || execute || history || costs || yes || md || cmd.Flags().Changed("post") || skillRef != "") {
		fmt.Fprintln(os.Stderr, "commandem: --privacy-preflight is a read-only static preview; no execute, history, costs, skill, post, yes, md, or offline-plan")
		return 2
	}
	if privacyPreflight && model != "local" {
		fmt.Fprintln(os.Stderr, "commandem: --privacy-preflight currently requires explicit --model local")
		return 2
	}
	if (history || costs) && (cmd.Flags().Changed("task") || cmd.Flags().Changed("max-calls")) {
		fmt.Fprintln(os.Stderr, "commandem: --task and --max-calls apply only to plans and execution")
		return 2
	}

	kind, ok := measureKind(args)
	if !ok {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem measure [all|directives|recipes|seeds|brief] [--execute|--costs|--history]")
		return 2
	}
	var tasks []ctxeval.Task
	if kind == "project-brief" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve working directory: %v\n", err)
			return 1
		}
		tasks = ctxeval.ProjectBriefTasks(localchat.BuildSystemPrompt(wd, filepath.Base(wd)))
	} else {
		tasks = ctxeval.FilterKind(ctxeval.Battery(), kind)
	}
	// --skill <dir|project:name>: measure a SKILL PACKAGE via its declared
	// eval (eval.toml beside SKILL.md) instead of the built-in battery --
	// the protocol that makes third-party skills measurable at all. The
	// skill's cases run through the identical paired A/B + stats pipeline.
	post, _ := cmd.Flags().GetBool("post")
	var skillName string
	if skillRef != "" {
		skillDir, name, cleanup, err := resolveSkillSource(skillRef)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		defer cleanup()
		skillName = name
		tasks, err = ctxeval.LoadSkillTasks(skillDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}

	if costs {
		return measureCosts(jsonOut)
	}
	if history {
		return measureHistory(tasks, jsonOut, md)
	}
	var err error
	tasks, err = ctxeval.SelectTasks(tasks, taskIDs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	workload, err := ctxeval.PlanWorkload(tasks, trials)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if maxCalls > 0 && workload.Calls > maxCalls {
		fmt.Fprintf(os.Stderr, "commandem: plan needs up to %d Query calls, exceeding --max-calls %d; nothing executed\n", workload.Calls, maxCalls)
		return 2
	}

	if privacyPreflight {
		return measurePrivacyPreflight(tasks, jsonOut)
	}
	if !execute {
		return measurePlan(tasks, trials, model, jsonOut, offlinePlan, maxTokens, maxCalls)
	}

	provider, why, rerr := resolveMeasureProvider(model)
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
		return 1
	}
	calls := workload.Calls
	if !yes {
		identity := measureModelIdentity(provider)
		fmt.Fprintf(os.Stderr, "About to make up to %d Query calls to %s (%s). This spends that provider's tokens/quota. Proceed? [y/N] ",
			calls, identity, why)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted (nothing spent).")
			return 0
		}
	}

	// Progress to stderr so --json keeps a clean stdout.
	modelIdentity := measureModelIdentity(provider)
	evidence, err := newMeasureEvidence(modelIdentity, tasks, workload)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot establish measurement checkpoint before generation; nothing executed")
		return 1
	}
	defer evidence.journal.Close()
	queryCalls := 0
	query := func(prompt string, tokens int) (string, error) {
		if maxCalls > 0 && queryCalls >= maxCalls {
			return "", fmt.Errorf("Query call budget exhausted (%d)", maxCalls)
		}
		if err := evidence.queryStarted(queryCalls + 1); err != nil {
			return "", &ctxeval.StopError{Reason: ctxeval.StopCheckpointError, Cause: err}
		}
		queryCalls++
		response, err := provider.Query(prompt, tokens)
		if checkpointErr := evidence.queryFinished(); checkpointErr != nil {
			return "", &ctxeval.StopError{Reason: ctxeval.StopCheckpointError, Cause: checkpointErr}
		}
		if err != nil {
			// Provider errors can contain prompt/output fragments. Durable
			// measurement evidence records the infrastructure cause only.
			return "", fmt.Errorf("%s provider query failed; details withheld", provider.Name())
		}
		return response, nil
	}
	results, runErr := ctxeval.RunWithOptions(query, tasks, trials, modelIdentity, maxTokens, ctxeval.RunOptions{
		RunID: evidence.state.RunID, FailFast: true,
		OnResult:   func(result ctxeval.Result) error { return evidence.checkpoint(result, queryCalls) },
		OnProgress: func(line string) { fmt.Fprintln(os.Stderr, "  "+line) },
	})
	stopReason := ""
	if runErr != nil {
		stopReason = "run_error"
		var stopped *ctxeval.StopError
		if errors.As(runErr, &stopped) {
			stopReason = stopped.Reason
		}
	}
	if finishErr := evidence.finish(stopReason, queryCalls); finishErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: measurement %s terminal checkpoint failed; do not treat it as complete\n", evidence.state.RunID)
		return 1
	}
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: measurement %s stopped: %v; %d/%d outcomes checkpointed, no automatic retry\n", evidence.state.RunID, runErr, evidence.state.OutcomesCheckpointed, workload.Outcomes)
		return 1
	}
	sums := ctxeval.Summarize(results, tasks)
	calib := ctxeval.Calibrate(sums, modelIdentity)

	// --post: publish the measured verdict to the marketplace registry in the
	// same step (the operational half of the measured-DB: measure -> publish).
	if post && skillName != "" {
		postSkillVerdict(cmd, skillName, modelIdentity, sums)
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"model": modelIdentity, "trials": max(trials, 1),
			"results": results, "summary": sums, "calibration": calib,
			"planned_calls": calls, "query_calls": queryCalls,
			"run_id": evidence.state.RunID, "complete": true,
			"outcomes_checkpointed": evidence.state.OutcomesCheckpointed,
		})
	}
	fmt.Printf("\nContext measurement (%s, %d trial(s) per arm):\n\n", modelIdentity, max(trials, 1))
	printMeasureSummary(sums)
	printLadderCalibration(calib)
	errored := 0
	for _, r := range results {
		if r.Err != "" {
			errored++
		}
	}
	if errored > 0 {
		fmt.Printf("\n%d call(s) errored (excluded from the rates above).\n", errored)
	}
	fmt.Println("\nHonest caveats: single-turn proxy tasks, small n this run (directional, not")
	fmt.Println("an effect size). Evidence accumulates in measurements.jsonl; see the whole")
	fmt.Println("record with `commandem measure --history`. Methodology: docs/measurement.md.")
	return 0
}

func measureModelIdentity(provider llm.Provider) string {
	if provider.Name() == "local" {
		if model := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL")); model != "" {
			return "local/" + model
		}
	}
	return provider.Name()
}

// resolveMeasureProvider picks the provider under measurement. Default routes
// quality-first (the claim is about the agents people actually use).
// postSkillVerdict publishes a measured skill verdict to the marketplace
// registry (/v1/skills/{slug}/verdict, admin) -- the operational half of the
// measured skills database, so `measure --skill X --execute --post` both scores
// the skill AND ranks it on the live shelf in one step (what previously took a
// manual measure-then-curl).
func postSkillVerdict(cmd *cobra.Command, skillName, model string, sums []ctxeval.ArtifactSummary) {
	var st *ctxeval.ArtifactSummary
	for i := range sums {
		if sums[i].Artifact == "skill:"+skillName {
			st = &sums[i]
			break
		}
	}
	if st == nil {
		fmt.Fprintln(os.Stderr, "commandem: --post: no skill verdict to publish (no skill stat in the summary).")
		return
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: --post: %v\n", err)
		return
	}
	tokFile, _ := cmd.Flags().GetString("token-file")
	if strings.TrimSpace(tokFile) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --post needs --token-file (the registry admin token for the verdict endpoint).")
		return
	}
	tokBytes, rerr := os.ReadFile(tokFile)
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: --post: read token: %v\n", rerr)
		return
	}
	body := map[string]any{
		"model": model, "delta_pts": st.Delta, "verdict": st.Verdict,
		"pairs": st.Pairs, "ctx_tokens": st.ContextTokens,
	}
	if err := registryRequest("POST", base+"/v1/skills/"+skillName+"/verdict",
		strings.TrimSpace(string(tokBytes)), body, nil); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: --post: %v\n", err)
		return
	}
	fmt.Printf("commandem: published verdict for %q -> %s (%+.1fpt, %d pairs) to %s.\n",
		skillName, st.Verdict, st.Delta, st.Pairs, base)
}

func resolveMeasureProvider(model string) (llm.Provider, string, error) {
	if model == "" || strings.EqualFold(model, "auto") {
		return llm.Route(llm.RoutePref{})
	}
	p, err := llm.Resolve(model)
	if err != nil {
		return nil, "", err
	}
	if !p.Available() {
		return nil, "", fmt.Errorf("the %s provider isn't available (configure it, or pass a different --model)", p.Name())
	}
	return p, "explicit --model", nil
}

// measurePlan is the free dry-run: the battery, each artifact's token cost, and
// the exact command that would spend. Deterministic; Route reads only
// availability, so no tokens move.
func measurePlan(tasks []ctxeval.Task, trials int, model string, jsonOut, offline bool, maxTokens, maxCalls int) int {
	workload, err := ctxeval.PlanWorkload(tasks, trials)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	providerName, why := "(none available)", ""
	if offline {
		providerName, why = model, "availability not checked"
	} else if p, w, err := resolveMeasureProvider(model); err == nil {
		providerName, why = p.Name(), w
	}

	if jsonOut {
		return emitJSON(measurePlanPayloadOptions(tasks, trials, model, offline, maxTokens, maxCalls))
	}

	fmt.Println("Context measurement battery (with/without A/B, deterministic checkers):")
	fmt.Println()
	fmt.Printf("  %-12s %-19s %-26s %10s  %s\n", "KIND", "TASK", "ARTIFACT", "CTX TOKENS", "CHECK")
	for _, t := range tasks {
		fmt.Printf("  %-12s %-19s %-26s %10s  %s\n",
			t.Kind, t.ID, t.Artifact, fmt.Sprintf("~%d", ctxeval.EstTokens(t.Context)), t.CheckDoc)
	}
	fmt.Println()
	fmt.Printf("Plan: %d task(s) x 2 arms x %d trial(s) = %d scored outcomes; up to %d Query calls including follow-up turns (%s", len(tasks), trials, workload.Outcomes, workload.Calls, providerName)
	if why != "" {
		fmt.Printf(", %s", why)
	}
	fmt.Println(").")
	fmt.Println("Dry-run (free). Keep the same task/model/budget flags and add --execute; remove --offline-plan.")
	if !offline {
		if n := len(loadMeasurements()); n > 0 {
			fmt.Printf("Accumulated evidence: %d measurement(s) on file (commandem measure --history).\n", n)
		}
	}
	return 0
}

// measurePlanPayload is the --json/MCP shape of the free dry-run battery: each
// task's artifact, its context-token cost, and the checker doc, plus the call
// count and the provider that WOULD run (Route reads only availability, so no
// tokens move). Shared with the MCP tool.
func measurePlanPayload(tasks []ctxeval.Task, trials int, model string) map[string]any {
	return measurePlanPayloadOptions(tasks, max(trials, 1), model, false, 800, 0)
}

func measurePlanPayloadOptions(tasks []ctxeval.Task, trials int, model string, offline bool, maxTokens, maxCalls int) map[string]any {
	workload, err := ctxeval.PlanWorkload(tasks, trials)
	if err != nil {
		return map[string]any{"dry_run": true, "plan_error": err.Error()}
	}
	providerName := "(none available)"
	if offline {
		providerName = model
	} else if p, _, err := resolveMeasureProvider(model); err == nil {
		providerName = p.Name()
	}
	type planTask struct {
		Task             string `json:"task"`
		Kind             string `json:"kind"`
		Artifact         string `json:"artifact"`
		ContextTokens    int    `json:"context_tokens"`
		Check            string `json:"check"`
		Turns            int    `json:"turns"`
		Family           string `json:"family,omitempty"`
		Rung             int    `json:"rung,omitempty"`
		Relevance        string `json:"relevance,omitempty"`
		DefinitionDigest string `json:"definition_digest"`
	}
	plan := make([]planTask, 0, len(tasks))
	for _, t := range tasks {
		plan = append(plan, planTask{Task: t.ID, Kind: t.Kind, Artifact: t.Artifact,
			ContextTokens: ctxeval.EstTokens(t.Context), Check: t.CheckDoc,
			Turns: len(t.Steps) + 1, Family: t.Family, Rung: t.Rung, Relevance: t.Relevance,
			DefinitionDigest: ctxeval.TaskDefinitionDigest(t)})
	}
	return map[string]any{
		"dry_run": true, "battery": plan, "calls": workload.Calls, "model": providerName,
		"schema_version": 1, "battery_version": ctxeval.BatteryVersion,
		"outcomes": workload.Outcomes, "trials": trials,
		"requested_provider": model, "availability_checked": !offline,
		"max_tokens": maxTokens, "max_calls": maxCalls,
		"task_definitions_digest": ctxeval.TaskDefinitionsDigest(tasks),
	}
}

// measureHistoryTasks augments a battery with every BUILTIN skill's REAL
// tasks (the same ctxeval.LoadSkillTasks path `--skill <name>` uses), so a
// "skill:<name>" row accumulated in measurements.jsonl can be sized and
// labeled correctly during history reporting.
//
// Bug this fixes: ctxeval.Summarize only knows an artifact's context size
// (and kind) from the Task entries it's handed. `measure --history` with no
// `--skill` flag builds its battery from ctxeval.Battery() -- directives,
// recipes, memory seeds -- which never includes a skill's Task (skills are
// measured through the separate `--skill` codepath). So a skill row from a
// past `measure --skill <name> --execute` run had no matching Task here:
// Summarize silently defaulted its context size to 0 and its kind to "",
// even though the real SKILL.md it was measured against is several KB. The
// README's "Measured, not stockpiled" table showed exactly that: "~0" tokens
// and a blank kind column for every skill row.
//
// Loading an embedded builtin skill package is free and deterministic (a
// file read, no provider call), so it's safe to always include here. A
// skill without a declared eval.toml (ctxeval.LoadSkillTasks's own
// unmeasurable-by-declaration case) is skipped, not an error -- this is a
// best-effort enrichment, not a new way for `measure --history` to fail.
func measureHistoryTasks(base []ctxeval.Task) []ctxeval.Task {
	builtins, err := skill.LoadBuiltin()
	if err != nil || len(builtins) == 0 {
		return base
	}
	out := append([]ctxeval.Task(nil), base...)
	for _, b := range builtins {
		tmp, err := os.MkdirTemp("", "commandem-skill-")
		if err != nil {
			continue
		}
		if dir, merr := skill.Materialize(b.Name, tmp); merr == nil {
			if tasks, terr := ctxeval.LoadSkillTasks(dir); terr == nil {
				out = append(out, tasks...)
			}
		}
		os.RemoveAll(tmp)
	}
	return out
}

// measureHistory summarizes EVERY accumulated measurement -- the growing
// evidence base behind the "measured, not stockpiled" claim. Grouped PER
// MODEL: a verdict is model-relative (the same directive can sit at ceiling on
// a frontier model and at floor on an on-device one), so a pooled table would
// average two different truths into a misleading one.
func measureHistory(tasks []ctxeval.Task, jsonOut, md bool) int {
	tasks = measureHistoryTasks(tasks)
	all := loadMeasurements()
	byModel := map[string][]ctxeval.Result{}
	for _, r := range all {
		byModel[r.Model] = append(byModel[r.Model], r)
	}
	models := make([]string, 0, len(byModel))
	for m := range byModel {
		models = append(models, m)
	}
	sort.Strings(models)

	// --md: the same per-model record as a paste-ready markdown fragment, so
	// the README's "Measured, not stockpiled" table is REGENERABLE from the
	// accumulated log with one command instead of hand-maintained numbers.
	if md && !jsonOut {
		if len(all) == 0 {
			fmt.Println("<!-- no measurements yet: run `commandem measure --execute` -->")
			return 0
		}
		fmt.Printf("<!-- regenerate: commandem measure --history --md  (%d calls on file) -->\n", len(all))
		for _, m := range models {
			fmt.Printf("\n**%s** (%d calls):\n\n", m, len(byModel[m]))
			fmt.Println("| Artifact | Kind | With | Without | Delta | Ctx tokens | Verdict |")
			fmt.Println("|---|---|---|---|---|---|---|")
			for _, s := range ctxeval.Summarize(byModel[m], tasks) {
				fmt.Printf("| %s | %s | %d/%d | %d/%d | %+.0fpt | ~%d | %s |\n",
					s.Artifact, s.Kind, s.WithPass, s.WithN, s.WithoutPass, s.WithoutN,
					s.Delta, s.ContextTokens, s.Verdict)
			}
		}
		return 0
	}

	if jsonOut {
		return emitJSON(measureHistoryPayload(tasks))
	}
	if len(all) == 0 {
		fmt.Println("commandem: no measurements yet -- run `commandem measure --execute` to start the evidence base.")
		return 0
	}
	fmt.Printf("Accumulated context measurements: %d call(s), %d model(s).\n", len(all), len(models))
	for _, m := range models {
		fmt.Printf("\n%s (%d calls):\n", m, len(byModel[m]))
		sums := ctxeval.Summarize(byModel[m], tasks)
		printMeasureSummary(sums)
		printLadderCalibration(ctxeval.Calibrate(sums, m))
	}
	return 0
}

// measureHistoryPayload builds the per-model accumulated-measurement summary --
// the same shape `measure --history --json` emits (verdicts grouped per model,
// since a verdict is model-relative, plus an additive pooled summary). Read-only
// over measurements.jsonl; no token spend. Shared with the MCP tool. Self-
// augments via measureHistoryTasks so a direct caller (the MCP tool calls this
// without going through measureHistory) still sizes skill rows correctly;
// re-augmenting an already-augmented battery is idempotent.
func measureHistoryPayload(tasks []ctxeval.Task) map[string]any {
	tasks = measureHistoryTasks(tasks)
	all := loadMeasurements()
	byModel := map[string][]ctxeval.Result{}
	for _, r := range all {
		byModel[r.Model] = append(byModel[r.Model], r)
	}
	models := make([]string, 0, len(byModel))
	for m := range byModel {
		models = append(models, m)
	}
	sort.Strings(models)
	perModel := map[string]any{}
	calibByModel := map[string]any{}
	for _, m := range models {
		sums := ctxeval.Summarize(byModel[m], tasks)
		perModel[m] = sums
		calibByModel[m] = ctxeval.Calibrate(sums, m)
	}
	return map[string]any{
		"count": len(all), "models": models,
		"by_model": perModel,
		// per-model calibration (stage 1 item 2): which ladder rung was
		// informative for THIS model; additive, never pooled across models.
		"calibration_by_model": calibByModel,
		// pooled summary kept additive for scripts that want one table
		"summary": ctxeval.Summarize(all, tasks),
	}
}

// measureCostRow is one context artifact's estimated token cost, split by WHEN
// it is paid. Package-scoped so the text path, the --json path, and the MCP
// tool share one wire shape.
type measureCostRow struct {
	Artifact string `json:"artifact"`
	Kind     string `json:"kind"`
	Tokens   int    `json:"tokens"`
	Enabled  bool   `json:"enabled"`
	When     string `json:"when"` // "every-session" | "on-invoke"
}

// buildMeasureCostRows computes the context-cost inventory: what every context
// artifact adds, split by WHEN it costs -- the managed CLAUDE.md block is paid
// on EVERY session of EVERY briefed repo; a recipe costs only when invoked.
// Deterministic, no provider calls. Returns the rows plus the full and
// plain-repo managed-block token totals (both surfaced in the payload).
func buildMeasureCostRows() (rows []measureCostRow, blockTokens, blockPlainTokens int) {
	// Per-module renders (each singly enabled, so the cost is attributable).
	mc := brief.LoadModuleConfig()
	mods := []struct {
		name    string
		enabled bool
		render  string
	}{
		{"privacy module", mc.Privacy.Enabled, brief.ModuleConfig{Privacy: brief.PrivacyModule{Enabled: true, Pseudonym: mc.Privacy.Pseudonym, HideEmail: mc.Privacy.HideEmail}}.Render()},
		{"secrets module", mc.Secrets.Enabled, brief.ModuleConfig{Secrets: brief.Toggle{Enabled: true}}.Render()},
		{"finish-honestly module", mc.FinishHonestly.Enabled, brief.ModuleConfig{FinishHonestly: brief.FinishModule{Enabled: true, Tests: mc.FinishHonestly.Tests}}.Render()},
		{"commit-hygiene module", mc.CommitHygiene.Enabled, brief.ModuleConfig{CommitHygiene: brief.Toggle{Enabled: true}}.Render()},
	}
	for _, st := range mc.States()[4:] {
		only := brief.ModuleConfig{}
		_ = only.SetEnabled(st.ID, true)
		mods = append(mods, struct {
			name    string
			enabled bool
			render  string
		}{st.ID + " module", st.Enabled, only.Render()})
	}
	for _, m := range mods {
		rows = append(rows, measureCostRow{Artifact: m.name, Kind: "directive",
			Tokens: ctxeval.EstTokens(m.render), Enabled: m.enabled, When: "every-session"})
	}

	// The user's directives.md prose (read directly -- never scaffold from a
	// read-only inventory).
	prose := ""
	if b, err := os.ReadFile(brief.DirectivesPath()); err == nil {
		prose = string(b)
	}
	rows = append(rows, measureCostRow{Artifact: "directives.md prose", Kind: "directive",
		Tokens: ctxeval.EstTokens(strings.TrimSpace(prose)), Enabled: true, When: "every-session"})

	// The full managed block as `brief --apply` writes it (modules + prose +
	// the fixed awareness preamble + markers): the real per-session overhead.
	// Since conditional rendering (survey C5), the block VARIES per repo:
	// the maximal variant is a repo where every conditional section applies;
	// the plain variant is a repo with none (no iCloud, no containers) --
	// the fleet-common case, and the number the ~430-token saving claim is
	// verified against. Per-project lessons (C1) add at most ~150 tokens on
	// top, only in repos with recorded lessons.
	factsAll := brief.Facts{ICloud: true, Containers: true}
	block := brief.RenderBlock(brief.Compose(brief.ComposeInput{
		Modules: mc, Directives: prose, Facts: factsAll}))
	blockTokens = ctxeval.EstTokens(block)
	rows = append(rows, measureCostRow{Artifact: "FULL managed block (all sections)", Kind: "directive",
		Tokens: blockTokens, Enabled: true, When: "every-session"})
	blockPlain := brief.RenderBlock(brief.Compose(brief.ComposeInput{
		Modules: mc, Directives: prose}))
	blockPlainTokens = ctxeval.EstTokens(blockPlain)
	rows = append(rows, measureCostRow{Artifact: "managed block (plain repo)", Kind: "directive",
		Tokens: blockPlainTokens, Enabled: true, When: "every-session"})
	condTexts := brief.ConditionalSectionTexts(prose)
	condNames := make([]string, 0, len(condTexts))
	for name := range condTexts {
		condNames = append(condNames, name)
	}
	sort.Strings(condNames)
	for _, name := range condNames {
		rows = append(rows, measureCostRow{Artifact: "cond section: " + name + " (only where it applies)",
			Kind: "directive", Tokens: ctxeval.EstTokens(condTexts[name]), Enabled: true, When: "every-session"})
	}

	// Recipes: invoke-time only (a recipe idle in the library costs nothing).
	if recipes, err := recipe.Load(); err == nil {
		for _, r := range recipes {
			rows = append(rows, measureCostRow{Artifact: "recipe: " + r.Name, Kind: "recipe",
				Tokens: ctxeval.EstTokens(r.Template), Enabled: true, When: "on-invoke"})
		}
	}
	return rows, blockTokens, blockPlainTokens
}

// measureCostsPayload is the --json/MCP shape of the cost inventory (the same
// object `measure --costs --json` emits). Takes the precomputed rows/totals so
// callers build them once.
func measureCostsPayload(rows []measureCostRow, blockTokens, blockPlainTokens int) map[string]any {
	return map[string]any{
		"costs": rows, "managed_block_tokens": blockTokens,
		"managed_block_tokens_plain": blockPlainTokens,
		"note":                       "every-session artifacts are paid in EVERY agent session of EVERY briefed repo; on-invoke only when run; conditional sections + per-project lessons make the block per-repo since C5/C1",
	}
}

// measureCosts is the free context-cost inventory verb path (phase 52's
// mechanical half). Deterministic, no provider calls.
func measureCosts(jsonOut bool) int {
	rows, blockTokens, blockPlainTokens := buildMeasureCostRows()

	if jsonOut {
		return emitJSON(measureCostsPayload(rows, blockTokens, blockPlainTokens))
	}
	fmt.Println("Context cost inventory (chars/4 token estimates; free, no provider calls):")
	fmt.Println("\nPaid on EVERY session of every briefed repo:")
	for _, r := range rows {
		if r.When != "every-session" {
			continue
		}
		state := "on"
		if !r.Enabled {
			state = "off"
		}
		fmt.Printf("  %-32s %-10s ~%-6d (%s)\n", r.Artifact, r.Kind, r.Tokens, state)
	}
	fmt.Println("\nPaid only when invoked:")
	for _, r := range rows {
		if r.When != "on-invoke" {
			continue
		}
		fmt.Printf("  %-32s %-10s ~%d\n", r.Artifact, r.Kind, r.Tokens)
	}
	fmt.Printf("\nAlways-on overhead: ~%d tokens per session where every conditional section\n", blockTokens)
	fmt.Printf("applies; ~%d in a plain repo (no iCloud, no containers). Project lessons\n", blockPlainTokens)
	fmt.Printf("add at most ~150 more, only in repos with recorded lessons. Cross-check\n")
	fmt.Println("value-per-token against `commandem measure --history`; audit: docs/context-audit.md.")
	return 0
}

// loadMeasurements reads measurements.jsonl, skipping unparseable lines (the
// jsonl doctrine: a torn trailing line never poisons the read).
func loadMeasurements() []ctxeval.Result {
	f, err := os.Open(measurementsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []ctxeval.Result
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var r ctxeval.Result
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Task != "" {
			out = append(out, r)
		}
	}
	return out
}

func printMeasureSummary(sums []ctxeval.ArtifactSummary) {
	fmt.Printf("  %-28s %-11s %7s %9s %8s %7s %8s %11s  %s\n",
		"ARTIFACT", "KIND", "WITH", "WITHOUT", "DELTA", "PAIRS", "P", "CTX TOKENS", "VERDICT")
	for _, s := range sums {
		pcol := "-"
		if s.Pairs > 0 {
			pcol = fmt.Sprintf("%.3f", s.PValue)
		}
		fmt.Printf("  %-28s %-11s %7s %9s %8s %7d %8s %11s  %s\n",
			s.Artifact, s.Kind,
			fmt.Sprintf("%d/%d", s.WithPass, s.WithN),
			fmt.Sprintf("%d/%d", s.WithoutPass, s.WithoutN),
			fmt.Sprintf("%+.0fpt", s.Delta),
			s.Pairs, pcol,
			fmt.Sprintf("~%d", s.ContextTokens),
			s.Verdict)
		if s.AmbiguousPairs > 0 {
			fmt.Printf("    %d duplicate-identity pair(s) excluded from rates and significance; separate run identity is required.\n", s.AmbiguousPairs)
		}
	}
	fmt.Println("\n  Verdicts are exact-McNemar claims on the discordant pairs (alpha 0.05,")
	fmt.Println("  Wilson CIs in --json); UNDERPOWERED = under 6 pairs -- run more --trials.")
}

// printLadderCalibration prints the per-model "which rung was informative"
// record (benchmark-v2 stage 1, item 2): the difficulty rung nearest a 50%
// baseline pass rate per ladder family, or an honest note when every rung in
// a family floored or ceilinged for this model.
func printLadderCalibration(calib []ctxeval.CalibratedRung) {
	if len(calib) == 0 {
		return
	}
	fmt.Println("\n  Ladder calibration (rung nearest 50% baseline pass rate):")
	for _, c := range calib {
		switch {
		case c.InsufficientN:
			fmt.Printf("    %-24s insufficient n (n=%d) -- no verdict yet\n", c.Family, c.BaselineN)
		case c.Informative:
			fmt.Printf("    %-24s rung %d (%s), baseline %.0f%% (n=%d)\n", c.Family, c.Rung, c.RungName, c.BaselineRate*100, c.BaselineN)
		default:
			fmt.Printf("    %-24s UNINFORMATIVE for this model -- every rung floors/ceilings (n=%d)\n", c.Family, c.BaselineN)
		}
	}
}
