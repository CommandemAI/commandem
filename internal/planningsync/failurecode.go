package planningsync

// KnownFailureCodes is the single, closed vocabulary of content-free
// delivery failure codes allowed to cross a Planning Sync boundary.
// healthConnections (runtime_health.go) and an adapter's own mutation-code
// classifier (e.g. githubadapter.mutationFailureCode) both validate
// against this ONE list rather than maintaining their own, so the two
// cannot silently drift apart. A code outside this set is adapter-internal
// detail -- possibly raw provider/CLI text -- and must stay private;
// recognizing a new code is a deliberate, reviewed addition here.
//
// provider_throttle was dropped from this list (2026-10-12, landing audit
// of commit c592f498): grep across the tree found it referenced only as a
// synthetic value in internal/collabsync tests, never actually emitted by
// production code, so it does not belong in a list of codes real callers
// produce.
//
// read_unavailable and repository_is_fork were added (Mission 617 task 5
// follow-up): Mission polling's two disclosed, request-bound read refusals
// (githubadapter.ErrMissionIssueReadUnavailable / ErrMissionRepositoryIsFork)
// join the vocabulary so the separate read-only Mission poll health ledger
// (missionpollhealth.go) validates against this SAME canonical list rather
// than inventing its own -- the one-list-shared-by-both-surfaces discipline
// this comment already describes for healthConnections and mutationFailureCode.
var KnownFailureCodes = []string{
	"invalid_request", "login_mismatch", "repository_not_eligible",
	"invalid_issue", "invalid_reviewed_fields", "invalid_patch", "invalid_result",
	"invalid_response", "cli_unavailable", "cli_failed", "rate_limited",
	"authentication_failed", "permission_denied", "target_not_found",
	"validation_failed", "server_error", "network_unavailable", "mutation_failed",
	"lease_expired", "invalid_push_result", "read_unavailable", "repository_is_fork",
}

var knownFailureCodeSet = func() map[string]bool {
	set := make(map[string]bool, len(KnownFailureCodes))
	for _, code := range KnownFailureCodes {
		set[code] = true
	}
	return set
}()

// IsKnownFailureCode reports whether code is in the canonical Planning Sync
// failure-code vocabulary (see KnownFailureCodes).
func IsKnownFailureCode(code string) bool {
	return knownFailureCodeSet[code]
}
