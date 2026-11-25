package main

// `commandem owner-steps` lists, completes and snoozes OWNER STEPS: things only
// the owner can do (an account setup, a purchase, a decision, a manual upload).
// There is no new store. A step is a Mission task in state "ask"
// (`commandem roadmap <project> --set N --add-task "..." --task-state ask`);
// this verb is the fleet-wide read over those tasks, plus the two owner
// actions (--done, --snooze). Which tasks count, their order and their snooze
// semantics are deterministic Go in internal/rules (ownersteps.go).
//
// Creating a step is allowed for an agent; completing one is the owner's act
// and is refused inside an unattended run or a plugin.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/rules"
)

// urgencyOwnerStep sits with the other things that wait on a person but are
// not blocking a live turn: above a PR review, below a reminder.
const urgencyOwnerStep = 62

const kindOwnerStep = "owner_step"

// ownerStepsUnattended reports whether this process is an unattended agent run
// or a plugin, where completing a step must be refused.
func ownerStepsUnattended() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1"
}

// collectOwnerSteps reads every non-workbench project's roadmap (or only the
// project named by pattern) and returns the open steps, snoozed ones removed
// unless includeSnoozed. A manifest that cannot be read is skipped and named in
// the returned error map, never silently an empty list.
func collectOwnerSteps(pattern string, includeSnoozed bool, now time.Time) ([]rules.OwnerStep, map[string]string, int) {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, nil, 1
	}
	if pattern != "" {
		p, code := resolveProject(pattern)
		if p == nil {
			return nil, nil, code
		}
		var one []registry.ProjectConfig
		for _, c := range configs {
			if c.Name == p.Name {
				one = append(one, c)
			}
		}
		configs = one
	} else {
		configs, _ = roadmap.SelectProjects(configs, roadmap.Options{})
	}
	var all []rules.OwnerStep
	errs := map[string]string{}
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs[c.Name] = err.Error()
			}
			continue
		}
		all = append(all, rules.OwnerSteps(c.Name, cfg.Missions)...)
	}
	if includeSnoozed {
		return rules.VisibleOwnerSteps(all, nil, now), errs, 0
	}
	snoozed := map[string]time.Time{}
	if st, err := loadState(); err == nil && st != nil {
		for id, e := range st.StepSnoozed {
			snoozed[id] = e.Until
		}
	}
	return rules.VisibleOwnerSteps(all, snoozed, now), errs, 0
}

// inboxOwnerSteps turns open, unsnoozed owner steps into inbox rows so the
// unified Needs you list, the app's notification center and `inbox --next` all
// read one source. Notify is true with a content-addressed Episode per step, so
// a step announces once and never again.
func inboxOwnerSteps(now time.Time) []inboxItem {
	steps, _, code := collectOwnerSteps("", false, now)
	if code != 0 {
		return nil
	}
	var items []inboxItem
	for _, s := range steps {
		ref := s.TaskID
		if ref == "" {
			ref = fmt.Sprintf("%s#%d", s.MissionID, s.TaskIndex)
		}
		it := inboxItem{
			Kind: kindOwnerStep, Urgency: urgencyOwnerStep, Project: s.Project,
			Title:   clipLine(s.Title, 120),
			Detail:  clipLine(s.Note, 400),
			Ref:     ref,
			Action:  "owner-steps --done " + ref,
			Age:     s.Age(now),
			Notify:  true,
			Episode: notifications.EpisodeKey(kindOwnerStep, s.Project, s.MissionID, ref),
		}
		if t, err := time.Parse(time.RFC3339, s.Asked); err == nil {
			it.Created = t
		}
		items = append(items, it)
	}
	return items
}

// ownerStepWire is the frozen-additive JSON row. Keys are stable; new keys may
// be added, none renamed.
type ownerStepWire struct {
	rules.OwnerStep
	ID       string `json:"id"`
	Age      string `json:"age,omitempty"`
	Category string `json:"category"`
}

func cmdOwnerSteps(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	done, _ := cmd.Flags().GetString("done")
	snooze, _ := cmd.Flags().GetString("snooze")
	unsnooze, _ := cmd.Flags().GetString("unsnooze")
	forStr, _ := cmd.Flags().GetString("for")
	includeSnoozed, _ := cmd.Flags().GetBool("all")
	pattern := ""
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: owner-steps takes at most one project pattern.")
		return 2
	}
	if len(args) == 1 {
		pattern = args[0]
	}
	now := time.Now()

	switch {
	case done != "":
		if ownerStepsUnattended() {
			fmt.Fprintln(os.Stderr, "commandem: `owner-steps --done` is refused inside an unattended agent run or a plugin: completing an owner step is the owner's act. Ask the owner to mark it done.")
			return 1
		}
		return ownerStepDone(done, pattern, jsonOut, now)
	case snooze != "" || unsnooze != "":
		id := snooze
		if id == "" {
			id = unsnooze
		}
		if ownerStepsUnattended() {
			fmt.Fprintln(os.Stderr, "commandem: `owner-steps --snooze` is refused inside an unattended agent run or a plugin.")
			return 1
		}
		return ownerStepSnooze(id, pattern, unsnooze != "", forStr, jsonOut, now)
	}

	steps, errs, code := collectOwnerSteps(pattern, includeSnoozed, now)
	if code != 0 {
		return code
	}
	rows := make([]ownerStepWire, 0, len(steps))
	for _, s := range steps {
		rows = append(rows, ownerStepWire{OwnerStep: s, ID: s.ID(), Age: s.Age(now), Category: rules.CategoryYourSteps})
	}
	if jsonOut {
		out := map[string]any{"owner_steps": rows, "count": len(rows)}
		if len(errs) > 0 {
			out["source_errors"] = errs
		}
		return emitJSON(out)
	}
	if len(rows) == 0 {
		fmt.Println("No owner steps waiting.")
	}
	for _, r := range rows {
		age := r.Age
		if age == "" {
			age = "-"
		}
		fmt.Printf("%-10s %-12s %-6s %s  (%s)\n", r.TaskID, r.Project, age, r.Title, r.MissionTitle)
		if r.Note != "" {
			fmt.Printf("           %s\n", clipLine(r.Note, 160))
		}
	}
	for name, e := range errs {
		fmt.Fprintf(os.Stderr, "commandem: could not read the roadmap of %s: %s\n", name, e)
	}
	return 0
}

// findOwnerStep resolves a task id (or "m-id#N") to exactly one open step.
func findOwnerStep(id, pattern string, now time.Time) (rules.OwnerStep, int) {
	steps, _, code := collectOwnerSteps(pattern, true, now)
	if code != 0 {
		return rules.OwnerStep{}, code
	}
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
	switch len(hit) {
	case 1:
		return hit[0], 0
	case 0:
		fmt.Fprintf(os.Stderr, "commandem: no open owner step %q.\n", id)
	default:
		fmt.Fprintf(os.Stderr, "commandem: %q matches %d steps; add a project pattern.\n", id, len(hit))
	}
	return rules.OwnerStep{}, 1
}

func ownerStepDone(id, pattern string, jsonOut bool, now time.Time) int {
	step, code := findOwnerStep(id, pattern, now)
	if code != 0 {
		return code
	}
	p, c := resolveProject(step.Project)
	if p == nil {
		return c
	}
	if rc := guardWriteTarget(p.WorkingDir, p.Name, false); rc != 0 {
		return rc
	}
	release, err := registry.LockRoadmap(p.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock roadmap: %v\n", err)
		return 1
	}
	defer release()
	cfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	missions := cfg.Missions
	mi, ti := step.MissionIndex-1, step.TaskIndex-1
	if mi < 0 || mi >= len(missions) || ti < 0 || ti >= len(missions[mi].Tasks) ||
		missions[mi].Id != step.MissionID || missions[mi].Tasks[ti].Id != step.TaskID {
		fmt.Fprintln(os.Stderr, "commandem: the roadmap changed while marking the step done; nothing was written. Try again.")
		return 1
	}
	registry.SetTaskState(&missions[mi].Tasks[ti], registry.TaskStateDone)
	if err := registry.WriteRoadmap(p.WorkingDir, registry.Roadmap{Campaigns: cfg.Campaigns, Missions: missions}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write roadmap: %v\n", err)
		return 1
	}
	_ = mutateState(func(s *State) error {
		if _, ok := s.StepSnoozed[step.ID()]; !ok {
			return errStateNoChange
		}
		delete(s.StepSnoozed, step.ID())
		return nil
	})
	if jsonOut {
		return emitJSON(map[string]any{"owner_step": ownerStepWire{OwnerStep: step, ID: step.ID(), Category: rules.CategoryYourSteps}, "done": true})
	}
	fmt.Printf("Marked done: %s (%s)\n", step.Title, step.Project)
	return 0
}

func ownerStepSnooze(id, pattern string, clear bool, forStr string, jsonOut bool, now time.Time) int {
	step, code := findOwnerStep(id, pattern, now)
	if code != 0 {
		return code
	}
	if forStr == "" {
		forStr = "24h"
	}
	dur, err := time.ParseDuration(forStr)
	if err != nil || dur <= 0 {
		fmt.Fprintf(os.Stderr, "commandem: invalid duration %q.\n", forStr)
		return 2
	}
	until := now.Add(dur).UTC()
	if err := mutateState(func(s *State) error {
		if clear {
			if _, ok := s.StepSnoozed[step.ID()]; !ok {
				return errStateNoChange
			}
			delete(s.StepSnoozed, step.ID())
			return nil
		}
		if s.StepSnoozed == nil {
			s.StepSnoozed = map[string]SnoozeEntry{}
		}
		s.StepSnoozed[step.ID()] = SnoozeEntry{Until: until}
		return nil
	}); err != nil && !errors.Is(err, errStateNoChange) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"owner_step": ownerStepWire{OwnerStep: step, ID: step.ID(), Category: rules.CategoryYourSteps}, "snoozed": !clear, "until": until})
	}
	if clear {
		fmt.Printf("Cleared snooze: %s\n", step.Title)
	} else {
		fmt.Printf("Snoozed until %s: %s\n", until.Local().Format("Mon 15:04"), step.Title)
	}
	return 0
}

// ownerStepFromChatEnv returns the chat session identity when this process runs
// inside an app chat tab, so a step created there records where it came from.
func ownerStepFromChatEnv() string { return strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS")) }
