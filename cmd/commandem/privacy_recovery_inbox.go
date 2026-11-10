package main

import (
	"context"
	"errors"

	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

// This seam is a finite worker call, never a store read in the Inbox process.
// An unavailable read remains visible even through legacy gatherInbox callers
// that do not consume its separate health result.
var privacyRecoveryInboxRead = func(ctx context.Context) privacyrecovery.Response {
	return privacyrecovery.DefaultClient().Do(ctx, privacyrecovery.Request{Operation: privacyrecovery.OperationList})
}

// privacyRecoveryInboxItem maps the pure canonical presentation without
// inventing an exact-chat action or interpreting the refusal in a shell.
func privacyRecoveryInboxItem(e privacyrecovery.Episode) (inboxItem, bool) {
	if e.ReviewState != privacyrecovery.Unreviewed {
		return inboxItem{}, false
	}
	item, err := privacyrecovery.ProjectItem(e)
	if err != nil {
		return inboxItem{}, false
	}
	return inboxItem{Kind: item.Kind, Urgency: item.Urgency, Project: item.Project,
		Title: item.Title, Detail: item.Detail, Ref: item.Ref, Action: item.Action,
		URL: item.URL, Created: item.Created, Notify: item.Notify, Episode: item.Episode,
		PrivacyRecovery: item.PrivacyRecovery}, true
}

func inboxPrivacyRecoveryErr(ctx context.Context) ([]inboxItem, error) {
	response := privacyRecoveryInboxRead(ctx)
	if response.SchemaVersion != privacyrecovery.SchemaVersion || response.Reason != privacyrecovery.NoReason || response.Unknown || response.Episode != nil {
		return privacyRecoveryUnavailable()
	}
	items := make([]inboxItem, 0, len(response.Episodes))
	seen := make(map[string]bool, len(response.Episodes))
	for _, e := range response.Episodes {
		if e.Validate() != nil || e.Descriptor.Retention != privacyrecovery.Standard ||
			e.Publication != privacyrecovery.Saved || seen[e.Descriptor.ID] {
			return privacyRecoveryUnavailable()
		}
		seen[e.Descriptor.ID] = true
		if item, ok := privacyRecoveryInboxItem(e); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func privacyRecoveryUnavailable() ([]inboxItem, error) {
	return []inboxItem{{Kind: "blocked", Urgency: urgencyBlocked,
		Title:  "Privacy recovery notices are unavailable",
		Detail: "The saved privacy recovery source could not be read. Known notices may be missing; this is not an all-clear result.",
		Ref:    "privacy-recovery-unavailable", Notify: false}}, errors.New("privacy recovery source unavailable")
}

func inboxSourceHealth(failures map[string]error) map[string]string {
	status := "available"
	if failures["privacy_recovery"] != nil {
		status = "unavailable"
	}
	return map[string]string{"privacy_recovery": status}
}
