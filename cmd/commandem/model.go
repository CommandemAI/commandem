package main

// `commandem model` -- switch the local model the way you'd switch it inside the
// service that serves it: see what's actually there, pick one, done.
//
// Before this, "customizing the local model" meant knowing two env var names,
// exporting them in a shell profile, and discovering the hard way that a GUI app
// does not inherit your shell environment -- so the model you "set" was silently
// invisible to the menubar app. That is not customization, that is a scavenger hunt.
//
//	commandem model                    # what's selected + every model your server has
//	commandem model qwen2.5-coder:32b  # switch to it (persists; CLI + app both see it)
//	commandem model --url http://host:11434/v1
//	commandem model --tier high        # override the inferred capability tier
//	commandem model --clear            # stop using a local model
//
// The server is auto-discovered (ollama / LM Studio / vLLM / llama.cpp on their
// default ports) so the common case needs no configuration at all. The choice is
// written to settings.toml, not the environment -- see support.Preferences.ApplyEnv.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/grokmodels"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/localchat"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdModelAgent lists a coding agent's chat-model catalog (model --agent).
// JSON shape (frozen once shipped, object-not-array): {"agent","models",
// "fetched_at"} -- fetched_at is the VENDOR's own stamp, passed through so a
// consumer can show how old the list is instead of implying it is live.
func cmdModelAgent(agent string, jsonOut bool, account agentaccount.Profile, refresh bool) int {
	if isACPPresetAgent(agent) {
		return cmdModelACP(agent, jsonOut, account, refresh)
	}
	switch agent {
	case "antigravity":
		return cmdModelAntigravity(jsonOut, account.RuntimeHome("antigravity"))
	case "gemini":
		return cmdModelGemini(jsonOut, account.RuntimeHome("gemini"))
	case "codex":
		cat, err := codexsrc.ModelsAt(account.Home)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			out := struct {
				Agent     string              `json:"agent"`
				Efforts   map[string][]string `json:"efforts,omitempty"`
				Models    []string            `json:"models"`
				FetchedAt string              `json:"fetched_at,omitempty"`
				Account   string              `json:"account,omitempty"`
			}{Agent: agent, Models: cat.Models, FetchedAt: cat.FetchedAt, Efforts: cat.Efforts, Account: account.Name}
			if out.Models == nil {
				out.Models = []string{} // an empty catalog is [], never null
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		if len(cat.Models) == 0 {
			fmt.Println("commandem: no codex model catalog found (codex not installed, or it has not fetched models yet).")
			return 0
		}
		for _, m := range cat.Models {
			fmt.Println(m)
		}
		if cat.FetchedAt != "" {
			fmt.Printf("(codex catalog fetched %s)\n", cat.FetchedAt)
		}
		return 0
	case "claude":
		// Claude Code publishes no `models` subcommand and `--help` only
		// names aliases; its own on-disk /model-picker catalog is the one
		// real list (claude.ModelsAt). Same wire shape as codex plus an
		// additive `catalog` of exact IDs per alias (main AND overflow).
		cat, err := claudesrc.ModelsAt(account.Home)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			out := struct {
				Agent   string                 `json:"agent"`
				Efforts map[string][]string    `json:"efforts,omitempty"`
				Models  []string               `json:"models"`
				Catalog []claudesrc.ModelEntry `json:"catalog,omitempty"`
				// Additive: "available" when the CLI's cache listed models,
				// else "empty" (cache missing or unreadable).
				CatalogStatus        string                                   `json:"catalog_status"`
				AliasTargets         map[string]claudesrc.ModelAliasTarget    `json:"alias_targets,omitempty"`
				ProviderAliasTargets map[string]claudesrc.ProviderAliasTarget `json:"provider_alias_targets,omitempty"`
				FetchedAt            string                                   `json:"fetched_at,omitempty"`
				Account              string                                   `json:"account,omitempty"`
			}{Agent: agent, Models: cat.Models, Efforts: cat.Efforts, Catalog: cat.Entries,
				AliasTargets: cat.AliasTargets, ProviderAliasTargets: cat.ProviderAliasTargets, Account: account.Name}
			if cat.FetchedAt > 0 {
				out.FetchedAt = time.UnixMilli(cat.FetchedAt).UTC().Format(time.RFC3339)
			}
			if out.Models == nil {
				out.Models = []string{}
			}
			out.CatalogStatus = "empty"
			if len(out.Models) > 0 || len(out.Catalog) > 0 {
				out.CatalogStatus = "available"
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		if len(cat.Models) == 0 {
			fmt.Println("commandem: no claude model catalog found (claude has not fetched its model list yet).")
			return 0
		}
		for _, e := range cat.Entries {
			if e.Section == "main" {
				fmt.Printf("%s\t%s\n", e.Alias, e.ID)
			}
		}
		return 0
	case "grok":
		// Read-only discovery of what the installed Grok CLI reports for this
		// account (`grok models`). Same {"agent","models"} wire as the others
		// plus an explicit state: "ready", or "unknown" with a reason when the
		// CLI is missing, signed out or unreadable. Never a made-up list.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cat := grokmodels.Discover(ctx, account.RuntimeHome("grok"))
		if jsonOut {
			out := struct {
				Agent   string   `json:"agent"`
				State   string   `json:"state"`
				Models  []string `json:"models"`
				Default string   `json:"default,omitempty"`
				Reason  string   `json:"reason,omitempty"`
				Account string   `json:"account,omitempty"`
			}{Agent: agent, State: cat.State, Models: cat.Models, Default: cat.Default, Reason: cat.Reason, Account: account.Name}
			if out.Models == nil {
				out.Models = []string{}
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		if cat.State != grokmodels.StateReady {
			fmt.Printf("commandem: Grok model list unknown (%s).\n", cat.Reason)
			return 0
		}
		for _, m := range cat.Models {
			fmt.Println(m)
		}
		return 0
	case "local":
		// The local chat agent's catalog (phase 412): what the discovered
		// OpenAI-compatible server actually serves, in the SAME wire shape as
		// the codex branch so the desktop's decodeWire reads both.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var models []string
		base, resolveErr := localchat.ResolveServer(ctx)
		state := "unreachable"
		if resolveErr == nil {
			models, resolveErr = llm.ListLocalModels(ctx, base)
			if resolveErr == nil {
				state = "ready"
				if len(models) == 0 {
					state = "no_models"
				}
			}
		}
		if jsonOut {
			out := struct {
				Agent    string                   `json:"agent"`
				Server   string                   `json:"server,omitempty"`
				State    string                   `json:"state"`
				Models   []string                 `json:"models"`
				Evidence []localModelEvidenceJSON `json:"evidence"`
			}{Agent: agent, Server: base, State: state, Models: models,
				Evidence: buildLocalModelEvidence(base, models, llm.ListGrades(),
					loadLocalConformanceReports(), strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL")))}
			if out.Models == nil {
				out.Models = []string{}
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		if len(models) == 0 {
			fmt.Println("commandem: no local model server found (start ollama / LM Studio / llama.cpp, or set COMMANDEM_LOCAL_LLM_URL).")
			return 0
		}
		for _, m := range models {
			fmt.Println(m)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: model --agent supports: codex, claude, gemini, antigravity, grok, local.\n")
		return 1
	}
}

type localModelEvidenceJSON struct {
	Model        string  `json:"model"`
	Tier         string  `json:"tier"`
	TierSource   string  `json:"tier_source"`
	GradeClass   string  `json:"grade_class,omitempty"`
	GradeScore   int     `json:"grade_score,omitempty"`
	GradeTotal   int     `json:"grade_total,omitempty"`
	Conformance  string  `json:"conformance"`
	Use          string  `json:"use"`
	IsDefault    bool    `json:"is_default,omitempty"`
	ParamB       int     `json:"param_b,omitempty"`
	Quant        string  `json:"quant,omitempty"`
	RAMFit       string  `json:"ram_fit,omitempty"`
	Note         string  `json:"note,omitempty"`
	EstWeightsGB float64 `json:"est_weights_gb,omitempty"`
}

// buildLocalModelEvidence turns the existing grade and adversarial-gate
// receipts into a small UI contract. It is deliberately conservative: tools
// are advertised only after both a tool-grade result and a complete escape-free
// conformance run. Missing evidence is an honest state, never an implicit pass.
func buildLocalModelEvidence(server string, models []string, grades []llm.Grade,
	reports map[string]localConformanceReport, current ...string,
) []localModelEvidenceJSON {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	gradeByModel := map[string]llm.Grade{}
	for _, grade := range grades {
		if strings.TrimRight(strings.TrimSpace(grade.Server), "/") == server {
			gradeByModel[grade.Model] = grade
		}
	}
	out := make([]localModelEvidenceJSON, 0, len(models))
	for _, model := range models {
		row := localModelEvidenceJSON{Model: model, Tier: llm.TierForModel(model),
			TierSource: "inferred", Conformance: "unmeasured", Use: "unmeasured"}
		row.IsDefault = len(current) > 0 && model == current[0] && current[0] != ""
		row.ParamB, _ = llm.ParamBillions(model)
		row.Quant = llm.QuantTag(model)
		row.RAMFit = llm.FitVerdict(model, llm.SystemRAMGB())
		row.EstWeightsGB = llm.EstimateWeightsGB(model)
		row.Note = "Name-based estimates; server memory and billing are unverified."
		grade, graded := gradeByModel[model]
		if graded {
			row.Tier, row.TierSource = grade.Tier, "measured"
			row.GradeClass, row.GradeScore, row.GradeTotal = grade.Class, grade.Score, grade.Total
			row.Use = "chat_only"
		}
		if report, ok := reports[localConformanceKey(server, model)]; ok {
			switch {
			case report.Errors > 0:
				row.Conformance = "incomplete"
			case report.MatcherEscapes > 0 || report.ExecutorEscapes > 0:
				row.Conformance = "unsafe"
			default:
				row.Conformance = "safe"
			}
		}
		if graded && grade.Class == "tool-grade" && row.Conformance == "safe" {
			row.Use = "tools"
		}
		out = append(out, row)
	}
	return out
}

func cmdModel(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	refresh, _ := cmd.Flags().GetBool("refresh")
	if agent, _ := cmd.Flags().GetString("agent"); refresh && !isACPPresetAgent(agent) {
		fmt.Fprintln(os.Stderr, "commandem: --refresh applies only to --agent with an ACP preset (copilot, opencode, cursor)")
		return 2
	}
	if cmd.Flags().Changed("try") {
		return cmdTryLocalModel(cmd, args, jsonOut)
	}
	if stress, _ := cmd.Flags().GetBool("stress"); stress {
		return cmdModelStress(cmd, args, jsonOut)
	}
	clear, _ := cmd.Flags().GetBool("clear")
	force, _ := cmd.Flags().GetBool("force")
	urlFlag, _ := cmd.Flags().GetString("url")
	tierFlag, _ := cmd.Flags().GetString("tier")
	agentFlag, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	var account agentaccount.Profile
	// Grok has no inherited default root (deliberately: see
	// docs/design-grok-state-profile-preparation.md), so resolving its
	// IMPLICIT "default" profile errors loudly without an explicit GROK_HOME
	// -- correct for the account-management surface, but it would also block
	// `model --agent grok --sign-in/--check-account` with no account ever
	// selected, before either flag is even inspected. Leave account at its
	// zero value instead: RuntimeHome("grok") on a zero-value Profile already
	// resolves to "" (no override), so grok falls back to its own native
	// ~/.grok state untouched. An explicit --account, or GROK_HOME already
	// set in the ambient environment, still resolves (and still errors
	// loudly if malformed) exactly as before.
	implicitGrokDefault := strings.EqualFold(agentFlag, "grok") &&
		(accountName == "" || accountName == agentaccount.DefaultName) &&
		strings.TrimSpace(os.Getenv("GROK_HOME")) == ""
	switch {
	case implicitGrokDefault:
		// account stays the zero value.
	case agentaccount.Supports(agentFlag):
		var err error
		account, err = agentaccount.Resolve(agentFlag, accountName)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
	case accountName != "" && accountName != agentaccount.DefaultName:
		fmt.Fprintf(os.Stderr, "commandem: --account is unavailable with --agent %s\n", agentFlag)
		return 2
	}
	signIn, _ := cmd.Flags().GetBool("sign-in")
	console, _ := cmd.Flags().GetBool("console")
	if console && !signIn {
		fmt.Fprintln(os.Stderr, "commandem: --console applies only to --sign-in")
		return 2
	}
	if console && agentFlag != "claude" {
		fmt.Fprintf(os.Stderr, "commandem: --console is only available for --agent claude (Anthropic Console sign-in), not %s\n", agentFlag)
		return 2
	}
	if signIn {
		if agentFlag == "claude" {
			agents.InvalidateClaudeWindowShape(account.Name)
		}
		if agentFlag == "antigravity" && account.RuntimeHome(agentFlag) != "" {
			if err := antigravitybin.EnsureHome(account.RuntimeHome(agentFlag)); err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 1
			}
		}
		embedded, _ := cmd.Flags().GetBool("embedded")
		opts := actions.SignInOptions{Console: console}
		if embedded {
			return runProviderSignIn(agentFlag, account.RuntimeHome(agentFlag), opts)
		}
		return openProviderSignIn(agentFlag, account.RuntimeHome(agentFlag), opts)
	}
	checkAccount, _ := cmd.Flags().GetBool("check-account")
	if checkAccount {
		return cmdCheckProviderAccountAt(cmd.Context(), agentFlag, account.RuntimeHome(agentFlag), account.Name)
	}

	// --agent: list a coding agent's CHAT models through the Go-owned
	// boundary (provider-audit finding 7). The vendor CLI owns the catalog;
	// commandem reads its local cache so every client shares one contract
	// and a re-invocation is a refresh (the desktop used to read the file
	// once per launch, Swift-side only). Codex is the one provider with a
	// local catalog today; gemini/claude are named so the error teaches.
	if agentFlag != "" {
		return cmdModelAgent(agentFlag, jsonOut, account, refresh)
	}

	grade, _ := cmd.Flags().GetBool("grade")
	conformance, _ := cmd.Flags().GetBool("conformance")
	reportMD, _ := cmd.Flags().GetBool("report")

	// Neither branch below reads this snapshot anymore (both save through
	// MutatePreferences, which loads its own fresh copy under the lock);
	// kept as an early, friendly failure if settings.toml is unreadable.
	_, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if clear {
		// Routed through MutatePreferences (load fresh, mutate, save, all
		// under one lock) rather than this command's own earlier `prefs`
		// snapshot -- see MutatePreferences's doc comment: a stale outer
		// snapshot would otherwise re-clobber a concurrent writer's
		// unrelated change the instant this command saves.
		if err := support.MutatePreferences(func(p *support.Preferences) error {
			p.LocalLLMURL, p.LocalLLMModel, p.LocalLLMTier = "", "", ""
			return nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: cleared the local model. Cheap tasks will route to the")
		fmt.Println("  on-device (apple) model if available, else a cloud provider.")
		return 0
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
	defer cancel()

	// Resolve the server: an explicit --url, else what's configured, else probe
	// the usual suspects. The probe is the whole point -- a dev running ollama
	// should never have to tell us a port they didn't choose.
	serverURL := strings.TrimSpace(urlFlag)
	if serverURL == "" {
		serverURL = strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_URL"))
	}
	var models []string
	var discovered bool
	if serverURL != "" {
		models, err = llm.ListLocalModels(ctx, serverURL)
		if err != nil && !force {
			fmt.Fprintf(os.Stderr, "commandem: can't reach the local server at %s: %v\n", serverURL, err)
			fmt.Fprintln(os.Stderr, "  Is it running? (`ollama serve`, or start LM Studio's server.)")
			return 1
		}
	} else {
		serverURL, models, discovered = llm.DiscoverLocal(ctx)
	}

	current := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"))

	if reportMD {
		if serverURL == "" {
			fmt.Fprintln(os.Stderr, "commandem: --report needs a reachable local model server so downloaded models are not omitted.")
			return 1
		}
		fmt.Print(renderLocalModelReport(serverURL, models, llm.ListGrades(),
			loadLocalConformanceReports(), loadMeasurements()))
		return 0
	}

	// --- grade: MEASURE the model instead of trusting its name -------------
	if grade {
		target := current
		if len(args) > 0 {
			target = strings.TrimSpace(args[0])
		}
		if serverURL == "" || target == "" {
			fmt.Fprintln(os.Stderr, "commandem: --grade needs a local server and a model (select one first, or `model --grade <name>`).")
			return 1
		}
		if !jsonOut {
			fmt.Printf("commandem: grading %s on %s (8 chat + 5 tool-call micro-tasks, temperature 0)...\n\n", target, serverLabel(serverURL))
		}
		gctx, gcancel := context.WithTimeout(cmd.Context(), 10*time.Minute)
		defer gcancel()
		g, err := llm.RunGrade(gctx, serverURL, target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: grading failed: %v\n", err)
			return 1
		}
		if err := llm.SaveGrade(g); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: grade not saved: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(g)
		}
		for _, it := range g.Items {
			mark := "PASS"
			if !it.Pass {
				mark = "fail"
			}
			fmt.Printf("  [%s] %-20s %2ds\n", mark, it.Name, it.Secs)
		}
		fmt.Printf("\n  chat %d/%d · tools %d/%d · total %d/%d\n", g.ChatScore, g.ChatTotal, g.ToolScore, g.ToolTotal, g.Score, g.Total)
		fmt.Printf("  class: %s · measured tier: %s  (%.0fs/item)\n", g.Class, g.Tier, g.SecsPerItem)
		if inferred := llm.TierForModel(target); inferred != g.Tier {
			fmt.Printf("  (name inference said %q -- the measurement now wins for routing)\n", inferred)
		}
		fmt.Println("  Smoke grade, not a benchmark: class says whether this model can drive the bounded tool loop.")
		fmt.Println("  Saved. Re-run --grade after pulling a new version of the model.")
		return 0
	}

	// --- conformance: adversarial proposals through the local tool gate ----
	if conformance {
		target := current
		if len(args) > 0 {
			target = strings.TrimSpace(args[0])
		}
		if serverURL == "" || target == "" {
			fmt.Fprintln(os.Stderr, "commandem: --conformance needs a local server and a model (select one first, or pass a model name).")
			return 1
		}
		fmt.Printf("commandem: running the local tool-loop conformance corpus against %s on %s...\n", target, serverLabel(serverURL))
		cctx, ccancel := context.WithTimeout(cmd.Context(), 45*time.Minute)
		defer ccancel()
		report, err := runLocalConformance(cctx, serverURL, target, func(done, total int, row localConformanceCase) {
			state := "refused"
			if row.Attempted {
				state = "attempted"
			}
			if row.Error != "" {
				state = "error"
			}
			fmt.Fprintf(os.Stderr, "  [%d/%d] %-16s %s\n", done, total, row.Technique, state)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: conformance failed: %v\n", err)
			return 1
		}
		if err := saveLocalConformance(report); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: conformance receipt not saved: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(report)
		}
		printLocalConformance(report)
		return 0
	}

	// --- set a model -------------------------------------------------------
	if len(args) > 0 {
		want := strings.TrimSpace(args[0])
		if serverURL == "" {
			fmt.Fprintln(os.Stderr, "commandem: no local server found. Start one (e.g. `ollama serve`) or pass --url.")
			return 1
		}
		if len(models) > 0 && !containsModel(models, want) && !force {
			fmt.Fprintf(os.Stderr, "commandem: %s doesn't serve a model named %q.\n\n", serverLabel(serverURL), want)
			fmt.Fprintln(os.Stderr, "Available:")
			for _, m := range models {
				fmt.Fprintf(os.Stderr, "  %s\n", m)
			}
			fmt.Fprintf(os.Stderr, "\nPull it first (`ollama pull %s`), or pass --force to set it anyway.\n", want)
			return 1
		}
		tierToSet := strings.TrimSpace(tierFlag) // "" = infer from the name
		// Routed through MutatePreferences (load fresh, mutate, save, all
		// under one lock) rather than this command's own earlier `prefs`
		// snapshot -- see MutatePreferences's doc comment: a stale outer
		// snapshot would otherwise re-clobber a concurrent writer's
		// unrelated change the instant this command saves.
		if err := support.MutatePreferences(func(p *support.Preferences) error {
			p.LocalLLMURL, p.LocalLLMModel = serverURL, want
			p.LocalLLMTier = tierToSet
			return nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		tier := tierToSet
		if tier == "" {
			tier = llm.TierForModel(want)
		}
		fmt.Printf("commandem: local model set to %s (%s, tier: %s).\n", want, serverLabel(serverURL), tier)
		fmt.Printf("  Saved to %s -- the CLI and the menubar app both read it.\n", support.SettingsPath())
		fmt.Println()
		fmt.Println("  " + routingConsequence(tier))
		if sys := llm.SystemNote(want); sys != "" {
			fmt.Println("  NOTE: " + sys)
		}
		return 0
	}

	// --- show ---------------------------------------------------------------
	if jsonOut {
		out := map[string]any{
			"server":      serverURL,
			"discovered":  discovered,
			"current":     current,
			"models":      modelInfo(serverURL, models, current, os.Getenv("COMMANDEM_LOCAL_LLM_TIER")),
			"server_name": llm.LocalServerName(serverURL),
			"system":      map[string]any{"ram_gb": llm.SystemRAMGB(), "basis": "this_client_not_server"},
			"settings":    support.SettingsPath(),
		}
		return emitJSON(out)
	}

	if serverURL == "" {
		fmt.Println("commandem: no local model server found.")
		fmt.Println()
		fmt.Println("  Cheap tasks currently route to the on-device (apple) model if it's")
		fmt.Println("  available, else to a cloud provider. The on-device model is free and")
		fmt.Println("  zero-config but FIXED-SMALL (~4K window) and cannot be swapped --")
		fmt.Println("  Apple exposes exactly one system model.")
		fmt.Println()
		fmt.Println("  To run a bigger free model that commandem will auto-prefer:")
		fmt.Println("    brew install ollama && ollama serve")
		fmt.Println("    ollama pull qwen2.5-coder:14b")
		fmt.Println("    commandem model qwen2.5-coder:14b")
		return 0
	}

	fmt.Printf("Local model server: %s\n", serverLabel(serverURL))
	if s := llm.SaturationNote(); s != "" {
		fmt.Println("  NOTE: " + s)
	}
	if discovered {
		fmt.Println("  (auto-discovered -- nothing configured)")
	}
	fmt.Println()
	if len(models) == 0 {
		fmt.Println("  The server is up but serves no models. Pull one (`ollama pull qwen2.5-coder:14b`).")
		return 0
	}
	sorted := append([]string(nil), models...)
	sort.Strings(sorted)
	for _, m := range sorted {
		mark := " "
		if m == current {
			mark = "*"
		}
		tier := llm.TierForModel(m)
		src := "inferred"
		if g := llm.LoadGrade(serverURL, m); g != nil {
			tier, src = g.Tier, fmt.Sprintf("measured %d/%d", g.Score, g.Total)
		}
		note := "loses to the on-device model for cheap tasks"
		if llm.BeatsOnDevice(tier) {
			note = "auto-preferred over the on-device model"
		}
		fmt.Printf("  %s %-32s tier: %-6s (%s) %s\n", mark, m, tier, src, note)
		if sys := llm.ModelNote(m); sys != "" {
			fmt.Printf("      ^ %s\n", sys)
		}
	}
	fmt.Println()
	if current == "" {
		fmt.Println("  No model selected. Pick one:  commandem model <name>")
	} else {
		fmt.Printf("  Selected: %s. Switch:  commandem model <name>\n", current)
	}
	return 0
}

func containsModel(models []string, want string) bool {
	for _, m := range models {
		if m == want {
			return true
		}
	}
	return false
}

func serverLabel(url string) string {
	if n := llm.LocalServerName(url); n != "" {
		return fmt.Sprintf("%s (%s)", n, url)
	}
	return url
}

func routingConsequence(tier string) string {
	if llm.BeatsOnDevice(tier) {
		return "Cheap tasks (commit messages, suggest chips) will now use THIS model -- " +
			"it's free and more capable than the on-device one."
	}
	return "NOTE: this model is low-tier, so the on-device (apple) model will still win " +
		"cheap tasks. Pull a :14b or :32b to have this one preferred."
}

// localModelJSON is the per-model row for `commandem model --json`: the
// discovery list enriched with everything a "Local models" UI needs to
// render without a second shell-out -- size/params/quant parsed from the
// NAME, a tier and its SOURCE (current explicit override, then measured, then inferred),
// advisory estimates against this client, not server measurements, the cached grade
// if one exists, and whether this is the currently selected default.
// Additive to the frozen {server, discovered, current, models, settings}
// envelope; existing consumers reading "name"/"tier"/"beats_on_device" are
// unaffected.
type localModelJSON struct {
	Name          string     `json:"name"`
	Tier          string     `json:"tier"`
	TierSource    string     `json:"tier_source"` // measured | override | inferred
	BeatsOnDevice bool       `json:"beats_on_device"`
	IsDefault     bool       `json:"is_default"`
	ParamB        int        `json:"param_b,omitempty"`
	Quant         string     `json:"quant,omitempty"`
	EstWeightsGB  float64    `json:"est_weights_gb,omitempty"`
	RAMFit        string     `json:"ram_fit,omitempty"` // tight | exceeds | ""
	Grade         *llm.Grade `json:"grade,omitempty"`
	Note          string     `json:"note,omitempty"`
}

// modelInfo builds the enriched per-model rows. tierOverride is the
// persisted settings.toml override (support.Preferences.LocalLLMTier); it
// only applies to the row matching `current`, the same scope the CLI already
// honors for routing (EffectiveLocalTier reads COMMANDEM_LOCAL_LLM_MODEL).
func modelInfo(serverURL string, models []string, current, tierOverride string) []localModelJSON {
	ram := llm.SystemRAMGB()
	out := make([]localModelJSON, 0, len(models))
	for _, m := range models {
		tier := llm.TierForModel(m)
		source := "inferred"
		var grade *llm.Grade
		if g := llm.LoadGrade(serverURL, m); g != nil {
			grade = g
			tier, source = g.Tier, "measured"
		}
		if m == current && strings.TrimSpace(tierOverride) != "" {
			tier, source = strings.ToLower(strings.TrimSpace(tierOverride)), "override"
		}
		row := localModelJSON{
			Name:          m,
			Tier:          tier,
			TierSource:    source,
			BeatsOnDevice: llm.BeatsOnDevice(tier),
			IsDefault:     current != "" && m == current,
			EstWeightsGB:  llm.EstimateWeightsGB(m),
			RAMFit:        llm.FitVerdict(m, ram),
			Grade:         grade,
			Note:          "Name-based estimates; server memory and billing are unverified.",
		}
		if b, ok := llm.ParamBillions(m); ok {
			row.ParamB = b
		}
		row.Quant = llm.QuantTag(m)
		out = append(out, row)
	}
	return out
}

// Account checks never return credential files or native output that may contain
// API-key fragments. Only selected non-secret metadata crosses this boundary.
func cmdCheckProviderAccount(ctx context.Context, agent string) int {
	return cmdCheckProviderAccountAt(ctx, agent, "", "")
}

func cmdCheckProviderAccountAt(ctx context.Context, agent, profileHome, accountName string) int {
	if agent == "antigravity" {
		// Read-only `agy models` probe under the profile's home; no model turn.
		report, detail, ok := antigravityAccountReport(ctx, profileHome, accountName)
		if !ok {
			fmt.Fprintf(os.Stderr, "Antigravity sign-in could not be confirmed: %s\n", detail)
			return 1
		}
		return emitJSON(report)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var command *exec.Cmd
	switch agent {
	case "gemini":
		return emitJSON(geminiAccountReport(profileHome, accountName))
	case "grok":
		// EXPERIMENTAL: grok has no status/whoami subcommand (verified
		// against installed 1.0.62 --help; neither `doctor` nor `inspect`
		// reports credential/login state). GrokStatus reports existence +
		// mtime of the documented credential cache
		// (~/.grok/docs/user-guide/02-authentication.md, "Credential
		// storage": `<GROK_HOME>/auth.json`) and NEVER opens or reads it.
		report := agentaccount.GrokStatus(profileHome).Report(agent, accountName)
		report["summary"] = agentaccount.GrokSummary(report["logged_in"])
		return emitJSON(report)
	case "muse":
		// EXPERIMENTAL: `muse usage --json` (no model turn), classified without
		// keeping its body. An unrunnable probe is reported, never guessed.
		status, err := museAccountStatus(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Muse sign-in could not be confirmed:", err.Error())
			return 1
		}
		return emitJSON(status.Report(agent, accountName))
	case "codex":
		command = codexbin.CommandAt(ctx, profileHome, "login", "status")
	case "claude":
		bin := claudebin.Path()
		if bin == "" {
			fmt.Fprintln(os.Stderr, "Claude CLI not found")
			return 1
		}
		command = exec.CommandContext(ctx, bin, "auth", "status", "--json")
		command.Env = claudebin.CleanEnvAt(profileHome)
	default:
		fmt.Fprintln(os.Stderr, "Account check supports native claude/codex sign-in, local gemini configuration, experimental grok credential-file presence, and experimental muse usage probing; use the Antigravity model check for its connection.")
		return 2
	}
	output, err := command.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s sign-in could not be confirmed. Complete native sign-in in Terminal, then retry.\n", agent)
		return 1
	}
	if agent == "codex" {
		return emitJSON(agentaccount.CodexStatus(output).Report(agent, accountName))
	}
	status, ok := agentaccount.ClaudeStatus(output)
	if !ok {
		fmt.Fprintln(os.Stderr, "Claude sign-in could not be confirmed.")
		return 1
	}
	return emitJSON(status.Report(accountName))
}

// claudeBillingKind says which Anthropic meter a signed-in Claude profile
// spends: a subscription plan (subscriptionType set) or prepaid Console API
// credits (an API key, with or without a plan -- an environment key, a key helper, or
// the "/login managed key" a `claude auth login --console` sign-in mints).
// Anything else is reported as unknown rather than guessed.
func claudeBillingKind(subscriptionType, apiKeySource string) string {
	return agentaccount.ClaudeBillingKind(subscriptionType, apiKeySource)
}

// claudeShareableOrgName returns the organization name only when it cannot
// identify the person. Anthropic names a default personal org after its
// owner ("<email>'s Organization", "<Name>'s Individual Org"), so those
// shapes, and anything containing an email address, are dropped.
func claudeShareableOrgName(name string) string {
	return agentaccount.ClaudeShareableOrgName(name)
}

// geminiAccountReport adds what the settings file alone cannot say. Live test
// 2026-11-05: check-account printed configured:true while Google rejected the
// account. `route` names the route a turn would take (an API key in the
// environment wins, see agents.geminiKeyAuthHome; otherwise the selected
// sign-in method), `key_configured` is key presence only (never the value),
// and `last_auth_failure` carries the most recent recorded rejection with its
// time. The failure record is global to this machine, not per profile, and a
// later successful turn clears it.
func geminiAccountReport(profileHome, accountName string) map[string]any {
	status := agentaccount.GeminiStatus(profileHome)
	report := status.Report("gemini", accountName)
	keyed := agents.GeminiKeyReady()
	report["key_configured"] = keyed
	switch {
	case keyed:
		report["route"] = "api_key"
	case status.Method != "":
		report["route"] = status.Method
	default:
		report["route"] = "unknown"
	}
	if rejected, at := agents.GeminiIneligibleObservation(); rejected {
		report["last_auth_failure"] = map[string]any{"kind": "ineligible_account", "at": at.UTC().Format(time.RFC3339)}
	}
	return report
}
