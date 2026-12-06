package admiral

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

// LiveAlert is a grouped, currently actionable issue. It is separate from
// owner steps, and a subsequent snapshot drops it when its source recovers.
type LiveAlert struct {
	ID      string        `json:"id"`
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	Detail  string        `json:"detail,omitempty"`
	Lane    string        `json:"lane,omitempty"`
	Project string        `json:"project,omitempty"`
	Since   *time.Time    `json:"since,omitempty"`
	Actions []AlertAction `json:"actions"`
	// MuteTrigger is the Lookout trigger id `admiral mute` accepts.
	// Empty when this alert is not from a Lookout trigger, and then
	// the JSON omits the field.
	MuteTrigger string `json:"mute_trigger,omitempty"`
}

type AlertAction struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Target string `json:"target,omitempty"`
}

// AlertObservation is a positive observation from a current-state reader.
// Subject is a stable source identity, such as a provider/account or squadron
// member. It is not included in the wire payload.
type AlertObservation struct {
	Kind    string
	Subject string
	Title   string
	Detail  string
	Lane    string
	Project string
	Since   time.Time
	Actions []AlertAction
}

// AlertID is the snapshot identity of one observation. It does not include
// the episode; alert holds use AlertEpisodeID for that.
func AlertID(o AlertObservation) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q/%q/%q/%q", o.Kind, o.Subject, o.Project, o.Lane))
	return fmt.Sprintf("%s:%x", o.Kind, sum[:12])
}

// ProjectAlerts coalesces observations of the same active issue. The output
// depends only on this snapshot, never old receipts or prior polls.
func ProjectAlerts(active []AlertObservation) []LiveAlert {
	byID := make(map[string]LiveAlert)
	for _, o := range active {
		id := AlertID(o)
		since := o.Since.UTC()
		alert := LiveAlert{
			ID: id, Kind: o.Kind, Title: o.Title, Detail: o.Detail, Lane: o.Lane,
			Project: o.Project, Actions: append([]AlertAction{}, o.Actions...),
			MuteTrigger: muteTriggerFor(o.Kind),
		}
		if !since.IsZero() {
			alert.Since = &since
		}
		if previous, ok := byID[id]; !ok || compareAlerts(alert, previous) < 0 {
			byID[id] = alert
		}
	}
	alerts := make([]LiveAlert, 0, len(byID))
	for _, alert := range byID {
		alerts = append(alerts, alert)
	}
	slices.SortFunc(alerts, compareAlerts)
	return alerts
}

func compareAlerts(a, b LiveAlert) int {
	switch {
	case a.Since != nil && b.Since == nil:
		return -1
	case a.Since == nil && b.Since != nil:
		return 1
	case a.Since != nil && b.Since != nil:
		if order := a.Since.Compare(*b.Since); order != 0 {
			return order
		}
	}
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Detail, b.Detail))
}

// muteTriggerFor returns the Lookout trigger id `admiral mute` accepts for
// this alert kind. Alerts that are not from a Lookout trigger return empty,
// and the JSON omits mute_trigger.
//
// account-limit is T6: the account is at its limit. gate-blocked is
// regressed_after_pass. T16 is the pace trigger and is not one of these
// alerts; ValidTrigger also refuses T16, so it is never emitted here.
func muteTriggerFor(kind string) string {
	var id string
	switch kind {
	case "account-limit":
		id = "T6"
	case "gate-blocked":
		id = rules.TriggerRegressedAfterPass
	default:
		return ""
	}
	if !ValidTrigger(id) {
		return ""
	}
	return id
}
