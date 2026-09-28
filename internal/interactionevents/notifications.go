package interactionevents

import (
	"errors"
	"fmt"
)

var (
	notificationStageSet = stringSet([]string{
		"suppressed", "submitted", "presented", "opened", "acted", "cleared", "failed",
	})
	notificationSourceSet = stringSet([]string{
		"update", "approval", "plan", "fleet", "attention", "killed", "review",
		"run", "message", "blocked", "system",
	})
	notificationSurfaceSet = stringSet([]string{
		"native", "osascript", "notification_center", "home", "dock", "menu",
	})
	notificationActionSet = stringSet([]string{
		"default", "dismiss", "clear_all", "relaunch", "allow", "deny", "approve",
		"open", "stop", "allow_here", "allow_global", "mark_read", "settings",
	})
)

func validateNotificationEvent(event Event) error {
	if !notificationStageSet[event.Stage] {
		return fmt.Errorf("unknown notification stage %q", event.Stage)
	}
	if event.NotificationID == "" || event.Source == "" || event.Surface == "" {
		return errors.New("notification_id, source, and surface are required")
	}
	if !notificationSourceSet[event.Source] {
		return fmt.Errorf("unknown notification source %q", event.Source)
	}
	if !notificationSurfaceSet[event.Surface] {
		return fmt.Errorf("unknown notification surface %q", event.Surface)
	}
	if event.ActionClass != "" && !notificationActionSet[event.ActionClass] {
		return fmt.Errorf("unknown notification action_class %q", event.ActionClass)
	}
	if event.Stage == "acted" && event.ActionClass == "" {
		return errors.New("acted notification event requires action_class")
	}
	return nil
}

type NotificationMetrics struct {
	Suppressed           int            `json:"suppressed"`
	Submitted            int            `json:"submitted"`
	Presented            int            `json:"presented"`
	Opened               int            `json:"opened"`
	Acted                int            `json:"acted"`
	Cleared              int            `json:"cleared"`
	Failed               int            `json:"failed"`
	SubmissionToOpenRate float64        `json:"submission_to_open_rate"`
	PresentationToAction float64        `json:"presentation_to_action_rate"`
	Actions              map[string]int `json:"actions"`
	Sources              map[string]int `json:"sources"`
}

func buildNotificationMetrics(events []Event) *NotificationMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &NotificationMetrics{Actions: map[string]int{}, Sources: map[string]int{}}
	seen := map[string]bool{}
	submittedIDs := map[string]bool{}
	presentedIDs := map[string]bool{}
	openedIDs := map[string]bool{}
	actedIDs := map[string]bool{}
	for _, event := range events {
		key := event.NotificationID + "\x00" + event.Stage
		if event.Stage == "acted" {
			key += "\x00" + event.ActionClass
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		metrics.Sources[event.Source]++
		switch event.Stage {
		case "suppressed":
			metrics.Suppressed++
		case "submitted":
			metrics.Submitted++
			submittedIDs[event.NotificationID] = true
		case "presented":
			metrics.Presented++
			presentedIDs[event.NotificationID] = true
		case "opened":
			metrics.Opened++
			openedIDs[event.NotificationID] = true
		case "acted":
			metrics.Acted++
			actedIDs[event.NotificationID] = true
			metrics.Actions[event.ActionClass]++
		case "cleared":
			metrics.Cleared++
		case "failed":
			metrics.Failed++
		}
	}
	if metrics.Submitted > 0 {
		openedSubmissions := 0
		for id := range openedIDs {
			if submittedIDs[id] {
				openedSubmissions++
			}
		}
		metrics.SubmissionToOpenRate = float64(openedSubmissions) / float64(len(submittedIDs))
	}
	if metrics.Presented > 0 {
		actedPresentations := 0
		for id := range actedIDs {
			if presentedIDs[id] {
				actedPresentations++
			}
		}
		metrics.PresentationToAction = float64(actedPresentations) / float64(len(presentedIDs))
	}
	return metrics
}
