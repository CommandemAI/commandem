package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type calendarDueEdit struct {
	subject, expected, due string
}

type calendarDueReceipt struct {
	SubjectID   string `json:"subject_id"`
	PreviousDue string `json:"previous_due"`
	Due         string `json:"due"`
	Advisory    string `json:"advisory,omitempty"`
}

func calendarDueRequested(cmd *cobra.Command) bool {
	return cmd.Flags().Changed("due-subject") || cmd.Flags().Changed("expected-due")
}

func parseCalendarDueEdit(cmd *cobra.Command, args []string) (calendarDueEdit, error) {
	if ownerStepsUnattended() {
		return calendarDueEdit{}, fmt.Errorf("weekly calendar writes are refused in an agent run or plugin")
	}
	flags := cmd.Flags()
	if len(args) != 1 {
		return calendarDueEdit{}, fmt.Errorf("a calendar due edit requires one project")
	}
	for _, name := range []string{"due-subject", "expected-due", "due"} {
		if !flags.Changed(name) {
			return calendarDueEdit{}, fmt.Errorf("a calendar due edit requires --%s", name)
		}
	}
	var conflicting string
	flags.Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case "due-subject", "expected-due", "due", "json", "primary":
		default:
			if conflicting == "" {
				conflicting = flag.Name
			}
		}
	})
	if conflicting != "" {
		return calendarDueEdit{}, fmt.Errorf("calendar due edits cannot be combined with --%s", conflicting)
	}
	subject, _ := flags.GetString("due-subject")
	if len(subject) != 10 || subject[1] != '-' || !strings.ContainsRune("mct", rune(subject[0])) ||
		strings.Trim(subject[2:], "0123456789abcdef") != "" {
		return calendarDueEdit{}, fmt.Errorf("--due-subject requires a stable Mission, Campaign, or owner-step ID")
	}
	expected, _ := flags.GetString("expected-due")
	due, _ := flags.GetString("due")
	for _, input := range []struct{ flag, value string }{{"expected-due", expected}, {"due", due}} {
		if input.value != "" && !validCalendarDate(input.value) {
			return calendarDueEdit{}, fmt.Errorf("--%s wants YYYY-MM-DD or an empty value", input.flag)
		}
	}
	return calendarDueEdit{subject: subject, expected: expected, due: due}, nil
}

func validCalendarDate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Format(time.DateOnly) == date
}

// writeCalendarDue runs inside cmdRoadmap's read-modify-write lock. An undo
// supplies the previous receipt's Due as its expected value.
func writeCalendarDue(cmd *cobra.Command, wd, project string, road registry.Roadmap, edit calendarDueEdit) int {
	target, linkedCampaign, err := calendarDueTarget(project, road, edit.subject)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if *target != edit.expected {
		fmt.Fprintf(os.Stderr, "commandem: %s due date changed since it was read. Refresh before editing or undoing.\n", edit.subject)
		return 2
	}

	receipt := calendarDueReceipt{SubjectID: edit.subject, PreviousDue: *target, Due: edit.due}
	if *target != edit.due {
		if deadline := calendarCampaignDeadline(road.Campaigns, linkedCampaign); deadline != "" && edit.due > deadline {
			receipt.Advisory = fmt.Sprintf("The due date is after the Campaign deadline %s.", deadline)
		}
		*target = edit.due
		if err := registry.WriteRoadmap(wd, road); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write roadmap: %v\n", err)
			return 1
		}
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(receipt)
	}
	if receipt.Due == "" {
		fmt.Printf("Due date cleared for %s.\n", receipt.SubjectID)
	} else {
		fmt.Printf("Due date for %s: %s.\n", receipt.SubjectID, receipt.Due)
	}
	if receipt.Advisory != "" {
		fmt.Println(receipt.Advisory)
	}
	return 0
}

func calendarDueTarget(project string, road registry.Roadmap, subject string) (due *string, campaign string, err error) {
	var task *registry.MissionTask
	var mission *registry.Mission
	matches := 0
	switch subject[0] {
	case 'c':
		for i := range road.Campaigns {
			if c := &road.Campaigns[i]; c.Id == subject {
				matches++
				due = &c.Due
			}
		}
	case 'm', 't':
		for i := range road.Missions {
			m := &road.Missions[i]
			if subject[0] == 'm' {
				if m.Id == subject {
					matches++
					due, campaign = &m.Due, m.Campaign
				}
				continue
			}
			for j := range m.Tasks {
				if t := &m.Tasks[j]; t.Id == subject {
					matches++
					task, mission = t, m
					due, campaign = &t.Due, m.Campaign
				}
			}
		}
	}
	switch {
	case matches == 0:
		return nil, "", fmt.Errorf("calendar subject %s not found in project %s", subject, project)
	case matches > 1:
		return nil, "", fmt.Errorf("calendar subject %s is ambiguous in project %s", subject, project)
	case task != nil && !calendarOwnerStepOpen(project, mission, task):
		return nil, "", fmt.Errorf("a task due date can only be edited for an open owner step")
	default:
		return due, campaign, nil
	}
}

func calendarOwnerStepOpen(project string, mission *registry.Mission, task *registry.MissionTask) bool {
	if mission.Status == "done" || task.TaskState() != registry.TaskStateAsk || strings.TrimSpace(task.Title) == "" {
		return false
	}
	if rules.NormalizeStepKind(task.StepKind) != rules.StepKindDecision {
		return true
	}
	if task.AnsweredAt != "" || task.ClosedBy != "" {
		return false
	}
	// The owner-step read path can close a decision in the local answer
	// sidecar without rewriting its roadmap task.
	step := rules.OwnerStep{Project: project, MissionID: mission.Id, TaskID: task.Id}
	answer := ownerask.ReadAnswers().Answers[step.ID()]
	return task.Anchor == "" || answer.Anchor != task.Anchor || !answer.Answered || answer.Rule < ownerask.AnswerRuleDecisionStrict
}

func calendarCampaignDeadline(campaigns []registry.Campaign, title string) string {
	if title == "" {
		return ""
	}
	var deadline string
	found := false
	for _, campaign := range campaigns {
		if campaign.Title != title {
			continue
		}
		if found {
			return ""
		}
		found = true
		deadline = campaign.Due
	}
	if !validCalendarDate(deadline) {
		return ""
	}
	return deadline
}
