// Package conductor is commandem's multi-agent lead -- the "conductor" that turns
// one goal into a coordinated fleet. It DECOMPOSES a goal into per-project
// sub-tasks (an LLM tailors a task to each relevant project instead of
// broadcasting the same one), the caller DISPATCHES those as isolated worker
// agents (via internal/orchestrate: one throwaway worktree each, every autopilot
// guardrail inherited), and it INTEGRATES the workers' results back into a short
// review (an LLM synthesis: what got done, which branches to merge, what's left).
//
// The lead is AWARE of every worker; the workers stay ISOLATED from each other
// (the safety model -- no shared mutable state, changes land on separate
// branches you review). This package is PURE: the model call is injected via
// Querier, so decomposition + integration are unit-tested without spawning
// claude, and the dispatch lives in the caller (the `conduct` verb) reusing
// orchestrate.Run.
package conductor

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Querier is the minimal slice of llm.Provider the conductor needs, so an
// llm.Provider satisfies it directly and tests can inject a fake.
type Querier interface {
	Query(prompt string, maxTokens int) (string, error)
}

// ProjectBrief is a candidate project the conductor may assign work to, with a
// short context gist (mode/tags/roadmap) to inform the assignment.
type ProjectBrief struct {
	Name    string
	Context string
}

// SubPlan is one decomposed assignment: a project + the task for its worker.
type SubPlan struct {
	Project string `json:"project"`
	Task    string `json:"task"`
}

// Outcome is one worker's result, fed back to the conductor for integration.
type Outcome struct {
	Project  string `json:"project"`
	Task     string `json:"task"`
	Reason   string `json:"reason"`
	Branch   string `json:"branch,omitempty"`
	DiffStat string `json:"diffstat,omitempty"`
	Err      string `json:"error,omitempty"`
}

// jsonArrayRE pulls the JSON array out of a model reply that may wrap it in
// prose or a code fence.
var jsonArrayRE = regexp.MustCompile(`(?s)\[.*\]`)

// Decompose asks the model to break `goal` into concrete per-project sub-tasks
// over the candidate projects -- assigning each RELEVANT project one imperative
// task and skipping the rest. It validates every returned project against the
// candidate set (a hallucinated or duplicate project is dropped) and caps the
// fan-out at maxTasks. Returns an error if nothing assignable comes back.
func Decompose(goal string, projects []ProjectBrief, q Querier, maxTasks int) ([]SubPlan, error) {
	if strings.TrimSpace(goal) == "" {
		return nil, fmt.Errorf("empty goal")
	}
	if len(projects) == 0 {
		return nil, fmt.Errorf("no candidate projects")
	}
	out, err := q.Query(buildDecomposePrompt(goal, projects, maxTasks), 800)
	if err != nil {
		return nil, err
	}
	plans := parsePlans(out, projects)
	if len(plans) == 0 {
		return nil, fmt.Errorf("conductor produced no assignable sub-tasks")
	}
	if maxTasks > 0 && len(plans) > maxTasks {
		plans = plans[:maxTasks]
	}
	return plans, nil
}

func buildDecomposePrompt(goal string, projects []ProjectBrief, maxTasks int) string {
	var b strings.Builder
	b.WriteString("You are the CONDUCTOR of a fleet of autonomous coding agents, one per project.\n")
	fmt.Fprintf(&b, "GOAL: %s\n\n", goal)
	b.WriteString("Candidate projects:\n")
	for _, p := range projects {
		if strings.TrimSpace(p.Context) != "" {
			fmt.Fprintf(&b, "- %s: %s\n", p.Name, clip(p.Context, 160))
		} else {
			fmt.Fprintf(&b, "- %s\n", p.Name)
		}
	}
	fmt.Fprintf(&b, "\nBreak the goal into concrete sub-tasks: assign ONLY the projects the goal actually touches ONE imperative task each (skip the rest). At most %d assignments.\n", maxTasks)
	b.WriteString("Output ONLY a JSON array, one object per assignment: ")
	b.WriteString("[{\"project\":\"<exact candidate name>\",\"task\":\"<imperative task>\"}]. No prose, no code fence.\n")
	return b.String()
}

// parsePlans extracts the JSON array and keeps only assignments whose project is
// a real candidate (case-insensitive), non-empty task, first-wins on dupes.
func parsePlans(out string, projects []ProjectBrief) []SubPlan {
	valid := map[string]string{}
	for _, p := range projects {
		valid[strings.ToLower(p.Name)] = p.Name
	}
	m := jsonArrayRE.FindString(out)
	if m == "" {
		return nil
	}
	var raw []SubPlan
	if json.Unmarshal([]byte(m), &raw) != nil {
		return nil
	}
	var plans []SubPlan
	seen := map[string]bool{}
	for _, sp := range raw {
		name, ok := valid[strings.ToLower(strings.TrimSpace(sp.Project))]
		task := strings.TrimSpace(sp.Task)
		if !ok || task == "" || seen[name] {
			continue
		}
		seen[name] = true
		plans = append(plans, SubPlan{Project: name, Task: task})
	}
	return plans
}

// Integrate asks the model to synthesize the workers' outcomes into a short,
// actionable review for the developer.
func Integrate(goal string, outcomes []Outcome, q Querier) (string, error) {
	if len(outcomes) == 0 {
		return "", fmt.Errorf("no outcomes to integrate")
	}
	out, err := q.Query(buildIntegratePrompt(goal, outcomes), 600)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func buildIntegratePrompt(goal string, outcomes []Outcome) string {
	var b strings.Builder
	b.WriteString("You are the CONDUCTOR reviewing your fleet's work.\n")
	fmt.Fprintf(&b, "GOAL: %s\n\nAgent results:\n", goal)
	for _, o := range outcomes {
		line := fmt.Sprintf("- %s: %s", o.Project, o.Reason)
		if o.Branch != "" {
			line += fmt.Sprintf(" (branch %s, %s)", o.Branch, o.DiffStat)
		}
		if o.Err != "" {
			line += fmt.Sprintf(" [error: %s]", o.Err)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\nWrite a SHORT synthesis for the developer: what got done toward the goal, which branches to merge, and what's incomplete or needs a follow-up. Be concrete and brief; no preamble.\n")
	return b.String()
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}
