// Package audit is the committee-audit engine (roadmap phase 416): the SAME
// structured audit prompt fanned out to a PANEL of independent model judges
// (one per agent family the owner selects), then a synthesis pass that names
// agreements, disagreements, and per-judge unique findings -- disagreement
// made visible instead of averaged away. The docs/committee-audit-2026-07-28
// three-judge pattern productized: that panel found the C1-C4 blockers
// single-model passes missed.
//
// Pure + injectable: judges are Querier values, so the fan-out and the
// synthesis prompt are unit-tested without spending a token. The verb layer
// (cmd/commandem/audit.go) owns providers, targets, spend consent, and
// persistence.
package audit

import (
	"fmt"
	"strings"
	"sync"
)

// Querier is the one-call seam (llm.Provider satisfies it).
type Querier interface {
	Query(prompt string, maxTokens int) (string, error)
}

// Judge is one panel member.
type Judge struct {
	Name string // the agent-family label shown on attributions ("claude", "local", ...)
	Q    Querier
}

// Verdict is one judge's raw output (or its failure, kept honest).
type Verdict struct {
	Outcome
	Judge    string `json:"judge"`
	Findings string `json:"findings,omitempty"`
	Err      string `json:"err,omitempty"`
}

const maxJudgeTokens = 1500

// Prompt builds the shared audit prompt every judge receives. One prompt for
// the whole panel on purpose: differing findings must come from differing
// MODELS, not differing questions.
func Prompt(subject, question, content string) string {
	var b strings.Builder
	b.WriteString("You are one independent judge on a multi-model audit committee for a software project.\n")
	fmt.Fprintf(&b, "Audit subject: %s\n", subject)
	if question != "" {
		fmt.Fprintf(&b, "The owner's question: %s\n", question)
	}
	b.WriteString("\nReport ONLY real findings -- defects, risks, unsound claims, missing tests -- as a numbered list, most severe first. For each: one line naming the finding, then one line of evidence from the material. If you find nothing significant, say exactly: NO SIGNIFICANT FINDINGS. Do not restate the material or praise it.\n\nMaterial:\n\n")
	b.WriteString(content)
	return b.String()
}

// Run fans the prompt out to every judge in parallel and returns verdicts in
// the given panel order. A failed judge is a Verdict with Err -- never a
// dropped seat, so the synthesis (and the owner) can see who abstained.
func Run(judges []Judge, prompt string) []Verdict {
	out := make([]Verdict, len(judges))
	var wg sync.WaitGroup
	for i, j := range judges {
		wg.Add(1)
		go func(i int, j Judge) {
			defer wg.Done()
			out[i].Judge = j.Name
			text, err := j.Q.Query(prompt, maxJudgeTokens)
			out[i].Outcome = ClassifyQueryError(err)
			if err != nil {
				out[i].Err = QueryErrorText(err)
				return
			}
			out[i].Findings = strings.TrimSpace(text)
		}(i, j)
	}
	wg.Wait()
	return out
}

// SynthesisPrompt asks one (cheap) model to reconcile the panel. The
// attribution requirement is the point: consensus, splits, and unique
// findings each name their judges.
func SynthesisPrompt(subject string, verdicts []Verdict) string {
	var b strings.Builder
	b.WriteString("You are the chair of a multi-model audit committee. Below are the independent judges' findings on the same material.\n")
	fmt.Fprintf(&b, "Audit subject: %s\n\n", subject)
	for _, v := range verdicts {
		if v.Err != "" {
			fmt.Fprintf(&b, "JUDGE %s: ABSTAINED (error: %s)\n\n", v.Judge, v.Err)
			continue
		}
		fmt.Fprintf(&b, "JUDGE %s:\n%s\n\n", v.Judge, v.Findings)
	}
	b.WriteString("Write the committee report in three short sections, attributing every item to its judge(s) by name:\n")
	b.WriteString("CONSENSUS: findings multiple judges raised.\nDISAGREEMENTS: where judges conflict, stating each side.\nUNIQUE: findings only one judge raised, each named.\n")
	b.WriteString("Never average a disagreement away. Be brief and concrete.\n")
	return b.String()
}
