package main

// Structured owner-step answers (Mission m-5ff993a5): `owner-steps --answer ID
// --option N` and the web routes both converge on recordOwnerStepAnswer, which
// writes the sidecar entry (ownerask.RecordAnswer), applies it to the roadmap
// and advances the relay to the lane that raised the step.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/rules"
)

var (
	errAnswerNoStep   = errors.New("no open owner step matches")
	errAnswerAmbig    = errors.New("the id matches more than one owner step")
	errAnswerNoOption = errors.New("the step has no options to choose from")
	errAnswerRange    = errors.New("option out of range")
)

// ownerAnswerOutcome is what a recorded answer did.
type ownerAnswerOutcome struct {
	StepID      string `json:"id"`
	Project     string `json:"project"`
	TaskID      string `json:"task_id"`
	Kind        string `json:"kind"`
	OptionIndex int    `json:"option_index"`
	Recorded    bool   `json:"recorded"`        // false: already answered, nothing new written
	Closed      bool   `json:"closed"`          // a decision step left the roadmap's open list
	Relay       string `json:"relay,omitempty"` // staged | delivered | failed | gave_up | none
	RelayErr    string `json:"relay_error,omitempty"`
}

// matchOwnerSteps returns the steps whose task id, mission#index ref or full
// id equals id.
func matchOwnerSteps(steps []rules.OwnerStep, id string) []rules.OwnerStep {
	var hit []rules.OwnerStep
	for _, s := range steps {
		ref := s.TaskID
		if ref == "" {
			ref = fmt.Sprintf("%s#%d", s.MissionID, s.TaskIndex)
		}
		if ref == id || s.ID() == id {
			hit = append(hit, s)
		}
	}
	return hit
}

// recordOwnerStepAnswer resolves the step and its option from Go's own view of
// the roadmap (never from caller text), records the answer, applies it to the
// roadmap and runs the relay once. Idempotent: a second call finds the answered
// entry, repairs a roadmap apply that did not finish, and stages no second
// relay.
func recordOwnerStepAnswer(id string, optionIndex int, source string, now time.Time, deps ownerask.RelayDeps) (ownerAnswerOutcome, error) {
	id = strings.TrimSpace(id)
	out := ownerAnswerOutcome{OptionIndex: optionIndex}
	if id == "" {
		return out, errAnswerNoStep
	}
	steps, _, code := collectOwnerSteps("", true, now)
	if code != 0 {
		return out, errors.New("could not read the owner steps")
	}
	hit := matchOwnerSteps(steps, id)
	switch {
	case len(hit) > 1:
		return out, errAnswerAmbig
	case len(hit) == 0:
		// A decision closed by an earlier call is gone from the open list but
		// its sidecar entry stands: that is the idempotent repeat.
		side := ownerask.ReadAnswers()
		for k, e := range side.Answers {
			if (k == id || strings.HasSuffix(k, ":"+id)) && e.Answered {
				out.StepID, out.Closed = k, true
				out.OptionIndex = e.OptionIndex
				out.Relay = relayOne(k, deps, &out)
				return out, nil
			}
		}
		return out, errAnswerNoStep
	}
	step := hit[0]
	options := admiral.MatchOptions(step.Note)
	if len(options) == 0 {
		return out, errAnswerNoOption
	}
	if optionIndex < 1 || optionIndex > len(options) {
		return out, fmt.Errorf("%w: choose 1 to %d", errAnswerRange, len(options))
	}
	out.StepID, out.Project, out.TaskID, out.Kind = step.ID(), step.Project, step.TaskID, rules.NormalizeStepKind(step.StepKind)
	res, err := ownerask.RecordAnswer(step, options[optionIndex-1], optionIndex, source, os.Getenv("COMMANDEM_PRIVACY_MODE"), now)
	if err != nil {
		return out, err
	}
	out.Recorded = res.Recorded
	if step.AnsweredAt == "" {
		step.AnsweredAt, step.AnswerExcerpt = res.Entry.AnsweredAt, res.Entry.Excerpt
	}
	if rc := applyOwnerStepAnswer(step); rc != 0 {
		return out, fmt.Errorf("the answer was recorded but the roadmap write failed (exit %d); repeat the call to finish it", rc)
	}
	out.Closed = out.Kind == rules.StepKindDecision
	out.Relay = relayOne(step.ID(), deps, &out)
	return out, nil
}

// relayOne advances the step's relay record by at most one send and persists
// it. An entry already staged or delivered is not staged again.
func relayOne(stepID string, deps ownerask.RelayDeps, out *ownerAnswerOutcome) string {
	side := ownerask.ReadAnswers()
	e, ok := side.Answers[stepID]
	if !ok || e.Relay == nil {
		return "none"
	}
	r := *e.Relay
	res := ownerask.RunRelayEntry(deps, &r)
	_ = ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
		cur, ok := f.Answers[stepID]
		if !ok || cur.Relay == nil {
			return false
		}
		rr := r
		cur.Relay = &rr
		f.Answers[stepID] = cur
		return true
	})
	out.RelayErr = res.Error
	return res.Status
}

func ownerStepAnswer(id string, optionIndex int, jsonOut bool, now time.Time) int {
	if ownerStepsUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: `owner-steps --answer` is refused inside an unattended agent run or a plugin: answering an owner step is the owner's act.")
		return 1
	}
	return ownerStepAnswerWith(id, optionIndex, jsonOut, now, relayDeps())
}

func ownerStepAnswerWith(id string, optionIndex int, jsonOut bool, now time.Time, deps ownerask.RelayDeps) int {
	out, err := recordOwnerStepAnswer(id, optionIndex, "cli", now, deps)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		if errors.Is(err, errAnswerRange) || errors.Is(err, errAnswerNoOption) {
			return 2
		}
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"owner_step_answer": out})
	}
	state := "Recorded"
	if !out.Recorded {
		state = "Already answered"
	}
	fmt.Printf("%s: option %d for %s (relay: %s)\n", state, out.OptionIndex, out.StepID, out.Relay)
	return 0
}
