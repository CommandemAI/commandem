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
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// auditJudgeNames maps panel labels to llm.Resolve names. "codex" is the
// panel's label for the OpenAI family (the agent the owner knows it as).
var auditJudgeNames = map[string]string{
	"claude": "claude", "codex": "openai", "openai": "openai",
	"gemini": "gemini", "local": "local", "apple": "apple",
}

func cmdAudit(cmd *cobra.Command, args []string) int {
	judgesCSV, _ := cmd.Flags().GetString("judges")
	question, _ := cmd.Flags().GetString("question")
	execute, _ := cmd.Flags().GetBool("execute")
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: commandem audit <pattern> [--judges claude,local] [--question ...] [--execute]")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	// The panel: label -> provider, availability honest per seat.
	type seat struct {
		label     string
		p         llm.Provider
		available bool
	}
	// The local provider's Available() reads COMMANDEM_LOCAL_LLM_URL only (a
	// deliberate hot-path economy in Route); a panel invocation can afford
	// ONE discovery probe so a running ollama/LM Studio seats the free judge
	// with zero config (the dry run's own smoke caught this gap).
	if strings.Contains(judgesCSV, "local") {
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
	for _, raw := range strings.Split(judgesCSV, ",") {
		label := strings.ToLower(strings.TrimSpace(raw))
		if label == "" {
			continue
		}
		resolved, ok := auditJudgeNames[label]
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: unknown judge %q (judges: claude, codex, gemini, local, apple).\n", label)
			return 2
		}
		p, err := llm.Resolve(resolved)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		panel = append(panel, seat{label: label, p: p, available: p.Available()})
	}
	if len(panel) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --judges named no judges.")
		return 2
	}

	// Material: the uncommitted diff, else the last commit (the analysis-verb
	// convention). A question alone is not enough to audit against nothing.
	material, materialKind := auditMaterial(cfg.WorkingDir)
	if material == "" {
		fmt.Fprintf(os.Stderr, "commandem: nothing to audit in %s (no uncommitted diff and no last commit).\n", cfg.Name)
		return 1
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
			fmt.Printf("  judge %-8s %-30s %s\n", s.label, state, cost)
		}
		fmt.Printf("  material: %d chars (%s)\n", len(material), materialKind)
		if question != "" {
			fmt.Printf("  question: %s\n", question)
		}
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
	synthesis := ""
	if len(judges) > 1 {
		if out, err := cheapest.Query(audit.SynthesisPrompt(subject, verdicts), 1200); err == nil {
			synthesis = strings.TrimSpace(out)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: synthesis failed (%v); the per-judge verdicts below stand alone.\n", err)
		}
	}

	// Durable record, append-only (audits.jsonl under the support dir).
	rec := map[string]any{
		"ts": time.Now().UTC().Format(time.RFC3339), "project": cfg.Name,
		"subject": subject, "question": question,
		"verdicts": verdicts, "synthesis": synthesis,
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
		fmt.Println(v.Findings)
	}
	if synthesis != "" {
		fmt.Printf("\n== committee report ==\n%s\n", synthesis)
	}
	return 0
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
