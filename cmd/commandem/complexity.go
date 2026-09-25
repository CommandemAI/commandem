package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/llm"
)

// cmdComplexity scores a task's difficulty with the free, deterministic
// estimator (llm.EstimateComplexity -- length + structure + wording, no model
// call) and maps it to a suggested CLAUDE model + effort. It backs the chat
// composer's "this looks simple -- a lighter model would do" nudge (the app
// shells it, debounced, on the draft) and is independently useful:
//
//	commandem complexity "rename foo to bar across the repo"
//	commandem complexity --json "<task>"    # {tier, score, model_hint, effort_hint}
//
// FREE by construction: the estimate spends nothing, so the chat nudge costs
// no quota. The hints are CLAUDE tiers (chat is claude-bound), distinct from
// `route`'s cross-provider decision.
func cmdComplexity(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem complexity [--json] \"<task text>\"")
		return 2
	}
	c := llm.EstimateComplexity(text)
	s := llm.EstimateSpecificity(text)
	model, effort := claudeHintForTier(c.Tier)

	if jsonOut {
		return emitJSON(map[string]any{
			"tier": c.Tier, "score": c.Score, "reason": c.Reason,
			"model_hint": model, "effort_hint": effort,
			"vague": s.Vague, "specificity_score": s.Score,
			"specificity_reason": s.Reason,
		})
	}
	fmt.Printf("%s (score %d) -- %s\n", c.Tier, c.Score, c.Reason)
	if model != "" || effort != "" {
		fmt.Printf("suggested for chat: model %s, effort %s\n", orDash(model), orDash(effort))
	} else {
		fmt.Println("suggested for chat: keep your strongest model (this is a hard task)")
	}
	return 0
}

// claudeHintForTier maps an estimator tier to a suggested CLAUDE model +
// effort. Empty strings mean "no downgrade" (a hard task -- keep whatever the
// user has). trivial/simple -> the fast, quota-light haiku at low effort;
// moderate -> the balanced sonnet at medium. It never suggests UP (the nudge
// only ever offers to go cheaper), so a user on haiku is never told to escalate.
func claudeHintForTier(tier string) (model, effort string) {
	switch tier {
	case "trivial", "simple":
		return "haiku", "low"
	case "moderate":
		return "sonnet", "medium"
	default: // hard
		return "", ""
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
