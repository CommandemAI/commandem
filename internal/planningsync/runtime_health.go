package planningsync

import (
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

type healthKey struct{ provider, account, profile string }

func healthBindingAccount(bindings []collabsync.CapabilityBinding, id string) string {
	for _, binding := range bindings {
		if binding.Capability == RuntimeCapability && binding.ID == id {
			return binding.Account
		}
	}
	return ""
}

func healthBindingProfile(bindings []collabsync.CapabilityBinding, id string) string {
	for _, binding := range bindings {
		if binding.Capability == RuntimeCapability && binding.ID == id {
			return binding.Profile
		}
	}
	return ""
}

// healthConnections projects shared binding health without changing CapabilityHealth.
// Only known diagnostic codes cross this boundary; arbitrary adapter text stays private.
func healthConnections(bindings []collabsync.CapabilityBinding, health []collabsync.CapabilityHealth, outbox []collabsync.CapabilityOperation) []ConnectionHealthRecord {
	groups := map[healthKey]*ConnectionHealthRecord{}
	byBinding := map[string]*ConnectionHealthRecord{}
	deadlines := map[healthKey]time.Time{}
	for _, binding := range bindings {
		if binding.Capability != RuntimeCapability {
			continue
		}
		key := healthKey{binding.Provider, binding.Account, binding.Profile}
		group := groups[key]
		if group == nil {
			group = &ConnectionHealthRecord{Provider: key.provider, Account: key.account, Profile: key.profile, State: "healthy", FailureCodes: []string{}}
			groups[key] = group
		}
		group.Bindings++
		byBinding[binding.ID] = group
	}
	for _, item := range health {
		if item.Capability != RuntimeCapability {
			continue
		}
		group := byBinding[item.BindingID]
		if group == nil {
			continue
		}
		if healthRank(item.State) > healthRank(group.State) {
			group.State = item.State
		}
		key := healthKey{group.Provider, group.Account, group.Profile}
		if item.RateLimitedUntil.After(deadlines[key]) {
			deadlines[key] = item.RateLimitedUntil
			group.RateLimitedUntil = item.RateLimitedUntil.UTC().Format(timeLayout)
		}
	}
	for _, op := range outbox {
		if op.Capability != RuntimeCapability {
			continue
		}
		group := byBinding[op.BindingID]
		if group == nil || !healthAllowedCode(op.LastFailureCode) {
			continue
		}
		group.FailureCodes = append(group.FailureCodes, op.LastFailureCode)
		if op.State == collabsync.DeliveryFailed && (op.LastFailureCode == "authentication_failed" || op.LastFailureCode == "login_mismatch") {
			group.State = "auth_failed"
		}
	}
	result := []ConnectionHealthRecord{}
	for _, group := range groups {
		sort.Strings(group.FailureCodes)
		codes := group.FailureCodes[:0]
		for _, code := range group.FailureCodes {
			if len(codes) == 0 || codes[len(codes)-1] != code {
				codes = append(codes, code)
			}
		}
		group.FailureCodes = codes
		result = append(result, *group)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		return a.Profile < b.Profile
	})
	return result
}

func healthRank(state string) int {
	switch state {
	case "degraded":
		return 1
	case "attention":
		return 2
	case "auth_failed":
		return 3
	}
	return 0
}

func healthAllowedCode(code string) bool {
	switch code {
	case "invalid_request", "login_mismatch", "repository_not_eligible",
		"invalid_issue", "invalid_reviewed_fields", "invalid_patch", "invalid_result",
		"invalid_response", "cli_unavailable", "cli_failed", "rate_limited",
		"authentication_failed", "permission_denied", "target_not_found",
		"validation_failed", "server_error", "network_unavailable", "mutation_failed",
		"lease_expired", "invalid_push_result", "provider_throttle":
		return true
	}
	return false
}
