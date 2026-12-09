package main

import (
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

// This is a read-time explanation, not a durable outcome or a permission to
// start a provider. The original receipt and mailbox are never modified.
type announceWaitingTab struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Project    string `json:"project"`
	State      string `json:"state"`
	Detail     string `json:"detail"`
	ObservedAt string `json:"observed_at,omitempty"`
}

func announceWaitingTabs(receipts []announce.Receipt, bindings []announce.NameBinding, open chatlanes.OpenTabsSnapshot) []announceWaitingTab {
	result := []announceWaitingTab{}
	for _, receipt := range receipts {
		if receipt.Outcome != announce.OutcomeStored || receipt.Reason != announce.ReasonNamedMailboxStored || receipt.LaneName == "" {
			continue
		}
		row := announceWaitingTab{ID: receipt.ID, Name: receipt.LaneName, Project: receipt.Project, State: "waiting-for-tab-identity", Detail: "Stored; the exact named tab identity is unavailable. No session has been started by this status check."}
		var binding *announce.NameBinding
		for i := range bindings {
			if bindings[i].Name == receipt.LaneName && bindings[i].Project == receipt.Project {
				binding = &bindings[i]
				break
			}
		}
		if binding != nil {
			row.State = "waiting-for-tab"
			row.Detail = "Stored; waiting for the named tab to open or start. No current matching open-tab report is available."
			for _, tab := range open.Tabs {
				if open.SourceStatus != chatlanes.SourceAvailable {
					break
				}
				if tab.Project == binding.Project && announce.SameLaneKey(tab.PreferenceKey, binding.PreferenceKey) && tab.State == chatlanes.OpenTabStateNotStarted {
					row.State = "waiting-for-tab-start"
					row.Detail = "Last reported open, chat not started. Waiting for this tab to start; privacy and startup gates still apply."
					row.ObservedAt = tab.ObservedAt
					break
				}
			}
		}
		result = append(result, row)
	}
	return result
}
