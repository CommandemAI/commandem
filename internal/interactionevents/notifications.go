package interactionevents

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

var (
	notificationStageSet = stringSet([]string{
		"requested", "suppressed", "submitted", "presented", "opened", "acted", "cleared", "failed",
	})
	notificationSourceSet = stringSet([]string{
		"update", "approval", "plan", "fleet", "attention", "killed", "review",
		"run", "message", "blocked", "system", "directive_sync", "deploy_failed",
		"auth", "claude-version", "cli-health", "screenshot",
	})
	notificationSurfaceSet = stringSet([]string{
		"native", "osascript", "notify_send", "notification_center", "home", "dock", "menu",
	})
	notificationActionSet = stringSet([]string{
		"default", "dismiss", "clear_all", "relaunch", "allow", "deny", "approve",
		"open", "stop", "allow_here", "allow_global", "mark_read", "settings",
	})
)

// RecordGoNotification appends a content-free requested + submitted/failed
// pair for a notification sent directly by Go CLI code (the `commandem
// notify` attention watcher and triggers/automations notify actions),
// distinct from the macOS app's native UserNotifications producer. source
// and surface must already be members of notificationSourceSet /
// notificationSurfaceSet; an unknown pair fails validation and both events
// are silently dropped rather than corrupting the journal, matching the
// best-effort contract every other producer in this package follows --
// evidence must never gate or delay the notification itself. outcome is
// "attempted" rather than "accepted" on success: osascript/notify-send are
// fire-and-forget shell-outs with no OS delivery acknowledgement, unlike the
// native UserNotifications path that "accepted" is reserved for.
func RecordGoNotification(journal Journal, source, surface string, sendErr error) {
	// Every call site passes DefaultJournal(); route that to the dedicated
	// notification file. An explicit custom path (tests) is honoured as given.
	if journal.Path == DefaultJournal().Path {
		journal.Path = NotificationJournal().Path
	}
	id := NewID()
	requested := Event{
		ID: NewID(), Family: "notification", Stage: "requested",
		NotificationID: id, Source: source, Surface: surface, Attempt: 1,
		Producer: "go_cli", Redaction: "content-free",
		Interruption: "alert", // osascript / notify-send always show a banner
	}
	_, _ = journal.Append(requested, false)
	stage, outcome := "submitted", "attempted"
	if sendErr != nil {
		stage, outcome = "failed", "error"
	}
	terminal := Event{
		ID: NewID(), Family: "notification", Stage: stage, Outcome: outcome,
		NotificationID: id, Source: source, Surface: surface, Attempt: 1,
		Producer: "go_cli", Redaction: "content-free",
		Interruption: "alert",
	}
	_, _ = journal.Append(terminal, false)
}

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
	if event.Stage == "requested" && event.Attempt < 1 {
		return errors.New("requested notification event requires a positive attempt")
	}
	return nil
}

type NotificationMetrics struct {
	Requests             int     `json:"requests"`
	DuplicateRequests    int     `json:"duplicate_requests"`
	DuplicateRequestRate float64 `json:"duplicate_request_rate"`
	Suppressed           int     `json:"suppressed"`
	Submitted            int     `json:"submitted"`
	NativeSubmissions    int     `json:"native_submissions"`
	StaleSubmissions     int     `json:"stale_submissions"`
	StaleSubmissionRate  float64 `json:"stale_submission_rate"`
	Presented            int     `json:"presented"`
	Opened               int     `json:"opened"`
	// Acted counts every acted row, dismissals included, so it is NOT "the
	// notification led to the item". Its meaning is unchanged; Dismissed and
	// ActedOnItem split it, and LedToItemRate is the share that reached the item.
	Acted       int `json:"acted"`
	Dismissed   int `json:"dismissed"`
	ActedOnItem int `json:"acted_on_item"`
	// Shown counts distinct ids with a submitted or presented row. That is a
	// record that the notification was handed to a surface, not proof anyone
	// saw it. ShownOpenable excludes ids shown only on surfaces that can never
	// report an open (osascript, notify-send); ShownUnopenable is the rest.
	// LedToItem and LedToItemRate use ShownOpenable, so CLI-heavy use does not
	// read as a true 0%. OrphanLed counts ids opened or acted on with no shown row.
	Shown                 int            `json:"shown"`
	ShownOpenable         int            `json:"shown_openable"`
	ShownUnopenable       int            `json:"shown_unopenable"`
	OrphanLed             int            `json:"orphan_led"`
	LedToItem             int            `json:"led_to_item"`
	LedToItemRate         float64        `json:"led_to_item_rate"`
	Cleared               int            `json:"cleared"`
	Failed                int            `json:"failed"`
	SubmissionToOpenRate  float64        `json:"submission_to_open_rate"`
	PresentationToAction  float64        `json:"presentation_to_action_rate"`
	SubmissionToOpenP50   int64          `json:"submission_to_open_p50_ms"`
	SubmissionToOpenP95   int64          `json:"submission_to_open_p95_ms"`
	PresentationActionP50 int64          `json:"presentation_to_action_p50_ms"`
	PresentationActionP95 int64          `json:"presentation_to_action_p95_ms"`
	Actions               map[string]int `json:"actions"`
	Sources               map[string]int `json:"sources"`
}

const notificationStaleAfter = 24 * time.Hour

// surfaceReportsOpen is false for fire-and-forget shell-outs: osascript
// attributes the banner to Script Editor and notify-send has no callback, so
// neither can ever record an open or action.
func surfaceReportsOpen(surface string) bool {
	return surface != "osascript" && surface != "notify_send"
}

func notificationAttemptKey(event Event) string {
	return fmt.Sprintf("%s\x00%d", event.NotificationID, event.Attempt)
}

func buildNotificationMetrics(events []Event, now time.Time) *NotificationMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &NotificationMetrics{Actions: map[string]int{}, Sources: map[string]int{}}
	seen := map[string]bool{}
	submittedIDs := map[string]bool{}
	presentedIDs := map[string]bool{}
	openedIDs := map[string]bool{}
	actedIDs := map[string]bool{}
	shownIDs := map[string]bool{}
	openableIDs := map[string]bool{}
	ledIDs := map[string]bool{}
	latestSubmitted := map[string]time.Time{}
	acceptedNativeSubmissions := map[string]time.Time{}
	latestPresented := map[string]time.Time{}
	latestTerminal := map[string]time.Time{}
	openedLatencyIDs := map[string]bool{}
	actedLatencyIDs := map[string]bool{}
	var submissionToOpen []int64
	var presentationToAction []int64
	for _, event := range events {
		attemptKey := notificationAttemptKey(event)
		key := event.NotificationID + "\x00" + event.Stage
		if event.Attempt > 0 {
			key += fmt.Sprintf("\x00%d", event.Attempt)
		}
		if event.Stage == "acted" {
			key += "\x00" + event.ActionClass
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		metrics.Sources[event.Source]++
		switch event.Stage {
		case "requested":
			metrics.Requests++
			if event.Attempt > 1 {
				metrics.DuplicateRequests++
			}
		case "suppressed":
			metrics.Suppressed++
		case "submitted":
			metrics.Submitted++
			submittedIDs[event.NotificationID] = true
			shownIDs[event.NotificationID] = true
			if surfaceReportsOpen(event.Surface) {
				openableIDs[event.NotificationID] = true
			}
			latestSubmitted[attemptKey] = event.ObservedAt
			if event.Surface == "native" && event.Outcome == "accepted" {
				acceptedNativeSubmissions[attemptKey] = event.ObservedAt
			}
		case "presented":
			metrics.Presented++
			presentedIDs[event.NotificationID] = true
			shownIDs[event.NotificationID] = true
			if surfaceReportsOpen(event.Surface) {
				openableIDs[event.NotificationID] = true
			}
			latestPresented[attemptKey] = event.ObservedAt
		case "opened":
			metrics.Opened++
			openedIDs[event.NotificationID] = true
			ledIDs[event.NotificationID] = true
			latestTerminal[attemptKey] = event.ObservedAt
			if start, ok := latestSubmitted[attemptKey]; ok &&
				!openedLatencyIDs[attemptKey] && !event.ObservedAt.Before(start) {
				openedLatencyIDs[attemptKey] = true
				submissionToOpen = append(submissionToOpen, event.ObservedAt.Sub(start).Milliseconds())
			}
		case "acted":
			metrics.Acted++
			actedIDs[event.NotificationID] = true
			switch event.ActionClass {
			case "dismiss":
				metrics.Dismissed++
			case "settings", "mark_read", "clear_all":
				// Acted, but not on the item the notification was about.
			default:
				metrics.ActedOnItem++
				ledIDs[event.NotificationID] = true
			}
			metrics.Actions[event.ActionClass]++
			latestTerminal[attemptKey] = event.ObservedAt
			if start, ok := latestPresented[attemptKey]; ok &&
				!actedLatencyIDs[attemptKey] && !event.ObservedAt.Before(start) {
				actedLatencyIDs[attemptKey] = true
				presentationToAction = append(presentationToAction, event.ObservedAt.Sub(start).Milliseconds())
			}
		case "cleared":
			metrics.Cleared++
			latestTerminal[attemptKey] = event.ObservedAt
		case "failed":
			metrics.Failed++
		}
	}
	metrics.NativeSubmissions = len(acceptedNativeSubmissions)
	for attemptKey, submittedAt := range acceptedNativeSubmissions {
		terminal, resolved := latestTerminal[attemptKey]
		if !submittedAt.After(now.Add(-notificationStaleAfter)) && (!resolved || terminal.Before(submittedAt)) {
			metrics.StaleSubmissions++
		}
	}
	if metrics.Requests > 0 {
		metrics.DuplicateRequestRate = float64(metrics.DuplicateRequests) / float64(metrics.Requests)
	}
	if metrics.NativeSubmissions > 0 {
		metrics.StaleSubmissionRate = float64(metrics.StaleSubmissions) / float64(metrics.NativeSubmissions)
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
	// Led to the item: of the notifications that reached the user (submitted
	// or presented; suppressed ones never did), the share opened or acted on
	// the item. Orphan opens/actions with no shown row are not counted.
	metrics.Shown = len(shownIDs)
	metrics.ShownOpenable = len(openableIDs)
	metrics.ShownUnopenable = metrics.Shown - metrics.ShownOpenable
	for id := range ledIDs {
		switch {
		case openableIDs[id]:
			metrics.LedToItem++
		case !shownIDs[id]:
			metrics.OrphanLed++
		}
	}
	if metrics.ShownOpenable > 0 {
		metrics.LedToItemRate = float64(metrics.LedToItem) / float64(metrics.ShownOpenable)
	}
	sort.Slice(submissionToOpen, func(i, j int) bool { return submissionToOpen[i] < submissionToOpen[j] })
	sort.Slice(presentationToAction, func(i, j int) bool { return presentationToAction[i] < presentationToAction[j] })
	metrics.SubmissionToOpenP50 = percentile(submissionToOpen, 50)
	metrics.SubmissionToOpenP95 = percentile(submissionToOpen, 95)
	metrics.PresentationActionP50 = percentile(presentationToAction, 50)
	metrics.PresentationActionP95 = percentile(presentationToAction, 95)
	return metrics
}
