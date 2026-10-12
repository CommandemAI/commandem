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
//
// pollObservations folds in the separate, read-only Mission poll health
// ledger (missionpollhealth.go) alongside the push-side health/outbox
// signals above. Mission polling itself never writes CapabilityHealth or
// CapabilityOutbox (it is a strict no-write preview), so without this extra
// input a revoked login or a fork-misconfigured binding that is ONLY ever
// polled -- never pushed to -- would stay invisible to this rollup forever.
func healthConnections(bindings []collabsync.CapabilityBinding, health []collabsync.CapabilityHealth, outbox []collabsync.CapabilityOperation, pollObservations []MissionPollHealthObservation) []ConnectionHealthRecord {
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
		if group == nil || !IsKnownFailureCode(op.LastFailureCode) {
			continue
		}
		group.FailureCodes = append(group.FailureCodes, op.LastFailureCode)
		if op.State == collabsync.DeliveryFailed && (op.LastFailureCode == "authentication_failed" || op.LastFailureCode == "login_mismatch") {
			group.State = "auth_failed"
		}
	}
	// Mission polling's own disclosed failure classes never reach
	// CapabilityOutbox (it persists no operation), so they are folded in
	// here from the separate ledger instead. Only a binding's CURRENT
	// (latest) observation counts: a later "ok" overwrites an earlier
	// failure in the ledger itself (RecordMissionPollObservation), so this
	// loop naturally stops elevating a group the moment polling recovers.
	for _, observation := range pollObservations {
		if observation.Result == "ok" || !IsKnownFailureCode(observation.Result) {
			continue
		}
		group := byBinding[observation.BindingID]
		if group == nil {
			continue
		}
		group.FailureCodes = append(group.FailureCodes, observation.Result)
		if state, rank := missionPollHealthRank(observation.Result); rank > healthRank(group.State) {
			group.State = state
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

// missionPollHealthRank maps one Mission poll failure code to the state it
// contributes, reusing the SAME three non-healthy tiers push-side health
// already uses (never a fourth, Mission-poll-only state):
//   - login_mismatch is identity evidence exactly like the push path's
//     authentication_failed/login_mismatch promotion -- auth_failed.
//   - repository_is_fork and read_unavailable are disclosed, actionable
//     misconfiguration/uncertainty a human needs to look at, not a
//     self-healing retry -- attention, like a push path's failed op.
//   - rate_limited is transient and expected to clear on its own -- degraded,
//     like a push path's retrying/rate-limited op. Mission polling has no
//     retry-after evidence to populate RateLimitedUntil with, so it is left
//     unset rather than fabricated.
func missionPollHealthRank(code string) (state string, rank int) {
	switch code {
	case "login_mismatch":
		return "auth_failed", healthRank("auth_failed")
	case "repository_is_fork", "read_unavailable":
		return "attention", healthRank("attention")
	case "rate_limited":
		return "degraded", healthRank("degraded")
	default:
		return "", 0
	}
}
