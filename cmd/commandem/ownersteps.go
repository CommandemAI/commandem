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

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/ownerask"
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
	open, _, errs, code := collectOwnerStepsAll(pattern, includeSnoozed, now)
	return open, errs, code
}

// collectOwnerStepsAll is collectOwnerSteps plus the decision steps the owner
// has already answered in chat (closed, ClosedBy "answer"). It runs answer
// detection, which reads at most one bounded transcript tail per unanswered
// step and writes only the support-dir sidecar, never the repo.
func collectOwnerStepsAll(pattern string, includeSnoozed bool, now time.Time) (open, closed []rules.OwnerStep, errs map[string]string, code int) {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, nil, nil, 1
	}
	if pattern != "" {
		p, rc := resolveProject(pattern)
		if p == nil {
			return nil, nil, nil, rc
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
	errs = map[string]string{}
	dirs := map[string]string{}
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs[c.Name] = err.Error()
			}
			continue
		}
		dirs[c.Name] = c.WorkingDir
		all = append(all, rules.OwnerSteps(c.Name, cfg.Missions)...)
	}
	all, closed = rules.ApplyAnswers(all, detectOwnerAnswers(all, dirs, now))
	if includeSnoozed {
		return rules.VisibleOwnerSteps(all, nil, now), closed, errs, 0
	}
	snoozed := map[string]time.Time{}
	if st, err := loadState(); err == nil && st != nil {
		for id, e := range st.StepSnoozed {
			snoozed[id] = e.Until
		}
	}
	return rules.VisibleOwnerSteps(all, snoozed, now), closed, errs, 0
}

// detectOwnerAnswers finds the owner's reply for every open step that has a
// concrete uuid anchor and a chat, and returns step ID -> Answer. Who runs it:
// every read of the steps (the verb, the inbox rows the app polls), because the
// app and `inbox --next` already poll these and a step must close the moment
// the answer lands. It is cheap: an answered step is read from the sidecar, an
// unanswered one costs one stat when the transcript has not grown, and the
// only write is the support-dir sidecar (never the repo, so a daemon read
// cannot dirty a checkout or trip a push hook).
func detectOwnerAnswers(steps []rules.OwnerStep, dirs map[string]string, now time.Time) map[string]rules.Answer {
	out := map[string]rules.Answer{}
	side := ownerask.ReadAnswers()
	updates := map[string]ownerask.AnswerEntry{}
	admDir := ""
	dirFor := func(st rules.OwnerStep) string {
		if st.AskedBy != rules.AskedByAdmiral {
			return dirs[st.Project]
		}
		// An Admiral-asked step is answered in the Admiral chat, whose
		// transcript lives under the Admiral host project, not the step's.
		if admDir == "" {
			admDir = admiralChatDir()
		}
		return admDir
	}
	steps = adoptUnrecordedAdmiralPosts(steps)
	// Open steps by chat: a reply answers only the newest open step whose
	// anchor precedes it, so each check needs its chat-mates' anchors.
	anchorsByChat := map[string][]string{}
	for _, st := range steps {
		if st.TaskID == "" || st.AnsweredAt != "" || st.ChatSession == "" || !strings.HasPrefix(st.Anchor, ownerask.AnchorPrefix) {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(st.ChatSession))
		anchorsByChat[k] = append(anchorsByChat[k], st.Anchor)
	}
	for _, st := range steps {
		if st.TaskID == "" || st.AnsweredAt != "" || st.ChatSession == "" || !strings.HasPrefix(st.Anchor, ownerask.AnchorPrefix) {
			continue
		}
		prev, had := side.Answers[st.ID()]
		taskStep := rules.NormalizeStepKind(st.StepKind) == rules.StepKindTask
		if had && prev.Anchor == st.Anchor && prev.Answered {
			// An answer recorded before the task-step rule (2026-11-27: any
			// reply counted) is not trusted: it is checked again below, and
			// revoked if the reply was not an option or a done phrase.
			trusted := ownerask.AnswerRuleDecisionStrict
			if taskStep {
				trusted = ownerask.AnswerRuleTaskStrict
			}
			if prev.Rule >= trusted {
				out[st.ID()] = rules.Answer{AnsweredAt: prev.AnsweredAt, Excerpt: prev.Excerpt, Checked: true}
				continue
			}
		}
		var prevSize int64
		if had && prev.Anchor == st.Anchor && !prev.Answered {
			prevSize = prev.CheckedSize
		}
		var others []string
		for _, a := range anchorsByChat[strings.ToLower(strings.TrimSpace(st.ChatSession))] {
			if a != st.Anchor {
				others = append(others, a)
			}
		}
		res := ownerask.FindAnswer(ownerask.AnswerOptions{
			ChatRef: st.ChatSession, WorkingDir: dirFor(st), Anchor: st.Anchor,
			PrivacyMode: os.Getenv("COMMANDEM_PRIVACY_MODE"), PrevSize: prevSize, Now: now,
			TaskID: st.TaskID, OtherAnchors: others,
			TaskStep:        rules.NormalizeStepKind(st.StepKind) == rules.StepKindTask,
			DecisionStep:    rules.NormalizeStepKind(st.StepKind) == rules.StepKindDecision,
			OptionsExpected: strings.Contains(strings.ToLower(st.Note), "options"),
			Options:         admiral.MatchOptions(st.Note)})
		note := res.Note
		if note == ownerask.NoteUnchanged && had && prev.Anchor == st.Anchor {
			note = prev.Note // the file did not change, so the earlier verdict stands
		}
		if !ownerask.UnreadableNote(note) {
			note = ""
		}
		switch {
		case res.Answered:
			out[st.ID()] = rules.Answer{AnsweredAt: res.AnsweredAt, Excerpt: res.Excerpt, Checked: true}
			e := ownerask.AnswerEntry{Answered: true, AnsweredAt: res.AnsweredAt, Excerpt: res.Excerpt, Anchor: st.Anchor,
				Rule: ownerask.AnswerRuleDecisionStrict}
			if st.AskedBy == rules.AskedByAdmiral && (st.OrigChatSession != "" || st.OrigSessionID != "") {
				// Capture the way back to the asking lane now, so it survives
				// the step being closed and removed from the roadmap.
				e.Relay = &ownerask.RelayEntry{Project: st.Project, TaskID: st.TaskID, Title: st.Title, Kind: st.StepKind,
					Lane: st.OrigChatSession, SessionID: st.OrigSessionID, AnsweredAt: res.AnsweredAt, Answer: res.Excerpt}
			}
			if had && prev.Anchor == st.Anchor && prev.Relay != nil {
				// A rechecked answer keeps its relay record, delivered or not, so
				// the answer is never sent to its lane a second time.
				e.Relay = prev.Relay
			}
			updates[st.ID()] = e
		default:
			out[st.ID()] = rules.Answer{Note: note, Checked: true}
			size := res.Size
			if size == 0 && had && prev.Anchor == st.Anchor {
				size = prev.CheckedSize
			}
			switch {
			case had && prev.Anchor == st.Anchor && prev.Answered:
				// Revoke the false answer. The record says why and when; a relay
				// that already reached its lane stays as history.
				e := ownerask.AnswerEntry{Anchor: st.Anchor, CheckedSize: size, Note: note, Rule: ownerask.AnswerRuleDecisionStrict,
					Revoked:   "the recorded reply was not one of the step's options, a done phrase or a reference to the step (answer rule 2026-11-27)",
					RevokedAt: now.UTC().Format(time.RFC3339)}
				if prev.Relay != nil && prev.Relay.DeliveredAt != "" {
					e.Relay = prev.Relay
				}
				updates[st.ID()] = e
			case !had || prev.Anchor != st.Anchor || prev.Note != note || size != prev.CheckedSize:
				updates[st.ID()] = ownerask.AnswerEntry{Anchor: st.Anchor, CheckedSize: size, Note: note, Rule: ownerask.AnswerRuleDecisionStrict}
			}
		}
	}
	if len(updates) > 0 {
		_ = ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
			for id, e := range updates {
				f.Answers[id] = e
			}
			return true
		})
	}
	return out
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

// ownerStepsWeekCount counts the steps that need the owner this week (the
// panel header number); later steps are listed but not counted.
func ownerStepsWeekCount(steps []rules.OwnerStep) int {
	n := 0
	for _, s := range steps {
		if s.Urgency == rules.UrgencyWeek {
			n++
		}
	}
	return n
}

func cmdOwnerSteps(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	done, _ := cmd.Flags().GetString("done")
	snooze, _ := cmd.Flags().GetString("snooze")
	unsnooze, _ := cmd.Flags().GetString("unsnooze")
	forStr, _ := cmd.Flags().GetString("for")
	includeSnoozed, _ := cmd.Flags().GetBool("all")
	syncAnswers, _ := cmd.Flags().GetBool("sync")
	answerID, _ := cmd.Flags().GetString("answer")
	optionN, _ := cmd.Flags().GetInt("option")
	applySync, _ := cmd.Flags().GetBool("apply")
	pattern := ""
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: owner-steps takes at most one project pattern.")
		return 2
	}
	if len(args) == 1 {
		pattern = args[0]
	}
	now := time.Now()

	if applySync && !syncAnswers {
		fmt.Fprintln(os.Stderr, "commandem: --apply belongs to --sync.")
		return 2
	}
	if optionN != 0 && answerID == "" {
		fmt.Fprintln(os.Stderr, "commandem: --option belongs to --answer.")
		return 2
	}
	switch {
	case answerID != "":
		return ownerStepAnswer(answerID, optionN, jsonOut, now)
	case syncAnswers:
		return ownerStepsSync(pattern, applySync, jsonOut, now)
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

	steps, closedSteps, errs, code := collectOwnerStepsAll(pattern, includeSnoozed, now)
	if code != 0 {
		return code
	}
	rows := make([]ownerStepWire, 0, len(steps))
	for _, s := range steps {
		rows = append(rows, ownerStepWire{OwnerStep: s, ID: s.ID(), Age: s.Age(now), Category: rules.CategoryYourSteps})
	}
	if jsonOut {
		out := map[string]any{"owner_steps": rows, "count": len(rows), "week_count": ownerStepsWeekCount(steps)}
		if len(closedSteps) > 0 {
			closedRows := make([]ownerStepWire, 0, len(closedSteps))
			for _, s := range closedSteps {
				closedRows = append(closedRows, ownerStepWire{OwnerStep: s, ID: s.ID(), Age: s.Age(now), Category: rules.CategoryYourSteps})
			}
			out["closed_steps"] = closedRows
		}
		if len(errs) > 0 {
			out["source_errors"] = errs
		}
		return emitJSON(out)
	}
	if len(rows) == 0 && len(closedSteps) == 0 {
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
		if r.AnsweredAt != "" {
			fmt.Printf("           Answered in chat: %s\n", clipLine(r.AnswerExcerpt, 140))
		}
	}
	for _, c := range closedSteps {
		fmt.Printf("%-10s %-12s closed by your answer: %s\n", c.TaskID, c.Project, c.Title)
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
	if err := markOwnerStepDone(step); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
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

// There is no push-slot guard on roadmap writes any more. It used to refuse a
// primary-checkout write while a Commandem push held the build slot, because
// the pre-push suite ran in the live checkout and failed on any file modified
// mid-run. Since bf1cac82a scripts/git-hooks/pre-push runs the suite in an
// exported clone of the pushed commit, so a live write cannot affect it, and
// the refusal only blocked the owner (a Done click failed for the length of a
// push). COMMANDEM_ALLOW_DURING_PUSH is still accepted and does nothing.

type ownerStepSyncChange struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Title   string `json:"title"`
	Action  string `json:"action"` // close_decision | mark_answered
}

// ownerStepsSync writes detected answers from the support-dir sidecar into the
// roadmap tasks: a decision becomes done (closed_by answer), a task gets the
// answered fields only. Dry-run by default; --apply writes the repo, so it is
// refused inside an unattended run.
func ownerStepsSync(pattern string, apply, jsonOut bool, now time.Time) int {
	open, closed, _, code := collectOwnerStepsAll(pattern, true, now)
	if code != 0 {
		return code
	}
	side := ownerask.ReadAnswers()
	changes := []ownerStepSyncChange{}
	var targets []rules.OwnerStep
	for _, st := range append(append([]rules.OwnerStep{}, closed...), open...) {
		if st.AnsweredAt == "" || !side.Answers[st.ID()].Answered {
			continue
		}
		action := "mark_answered"
		if st.StepKind == rules.StepKindDecision {
			action = "close_decision"
		}
		changes = append(changes, ownerStepSyncChange{ID: st.ID(), Project: st.Project, Title: st.Title, Action: action})
		targets = append(targets, st)
	}
	if apply {
		if ownerStepsUnattended() {
			fmt.Fprintln(os.Stderr, "commandem: `owner-steps --sync --apply` is refused inside an unattended agent run or a plugin.")
			return 1
		}
		for _, st := range targets {
			if rc := applyOwnerStepAnswer(st); rc != 0 {
				return rc
			}
		}
		if len(targets) > 0 {
			_ = ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
				for _, st := range targets {
					// An answer not yet relayed to its lane keeps its record.
					if e := f.Answers[st.ID()]; e.Relay != nil && e.Relay.DeliveredAt == "" {
						continue
					}
					delete(f.Answers, st.ID())
				}
				return true
			})
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"sync": changes, "count": len(changes), "applied": apply})
	}
	if len(changes) == 0 {
		fmt.Println("No answered owner steps to record.")
		return 0
	}
	verb := "Would record"
	if apply {
		verb = "Recorded"
	}
	for _, c := range changes {
		fmt.Printf("%s: %s (%s) -> %s\n", verb, c.Title, c.Project, c.Action)
	}
	if !apply {
		fmt.Println("Dry run. Pass --apply to write the roadmap.")
	}
	return 0
}

func applyOwnerStepAnswer(step rules.OwnerStep) int {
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
		fmt.Fprintln(os.Stderr, "commandem: the roadmap changed while recording the answer; nothing was written. Try again.")
		return 1
	}
	t := &missions[mi].Tasks[ti]
	if t.AnsweredAt != "" {
		return 0
	}
	t.AnsweredAt, t.AnswerExcerpt = step.AnsweredAt, step.AnswerExcerpt
	if step.StepKind == rules.StepKindDecision {
		registry.SetTaskState(t, registry.TaskStateDone)
		t.ClosedBy = rules.ClosedByAnswer
	}
	if err := registry.WriteRoadmap(p.WorkingDir, registry.Roadmap{Campaigns: cfg.Campaigns, Missions: missions}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write roadmap: %v\n", err)
		return 1
	}
	return 0
}

// markOwnerStepDone sets the step's roadmap task done and clears its snooze.
// Shared by `owner-steps --done` and POST /api/steps/done.
func markOwnerStepDone(step rules.OwnerStep) error {
	p, c := resolveProject(step.Project)
	if p == nil {
		return fmt.Errorf("could not resolve project %q (exit %d)", step.Project, c)
	}
	if rc := guardWriteTarget(p.WorkingDir, p.Name, false); rc != 0 {
		return fmt.Errorf("the write to %s was refused (exit %d)", p.Name, rc)
	}
	release, err := registry.LockRoadmap(p.WorkingDir)
	if err != nil {
		return fmt.Errorf("lock roadmap: %v", err)
	}
	defer release()
	cfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		return err
	}
	missions := cfg.Missions
	mi, ti := step.MissionIndex-1, step.TaskIndex-1
	if mi < 0 || mi >= len(missions) || ti < 0 || ti >= len(missions[mi].Tasks) ||
		missions[mi].Id != step.MissionID || missions[mi].Tasks[ti].Id != step.TaskID {
		return errors.New("the roadmap changed while marking the step done; nothing was written. Try again")
	}
	registry.SetTaskState(&missions[mi].Tasks[ti], registry.TaskStateDone)
	if err := registry.WriteRoadmap(p.WorkingDir, registry.Roadmap{Campaigns: cfg.Campaigns, Missions: missions}); err != nil {
		return fmt.Errorf("write roadmap: %v", err)
	}
	_ = mutateState(func(s *State) error {
		if _, ok := s.StepSnoozed[step.ID()]; !ok {
			return errStateNoChange
		}
		delete(s.StepSnoozed, step.ID())
		return nil
	})
	return nil
}
