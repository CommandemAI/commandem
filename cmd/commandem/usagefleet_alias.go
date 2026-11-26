package main

// Aliases onto internal/usagefleet, where the fleet-usage logic lives. The verb
// layer and its tests keep their historical names; no logic is defined here.

import "github.com/CommandemAI/commandem/internal/usagefleet"

type (
	fleetUsageRow             = usagefleet.Row
	fleetUsageReport          = usagefleet.Report
	fleetClaudeAccount        = usagefleet.ClaudeAccount
	fleetCodexAccount         = usagefleet.CodexAccount
	fleetGeminiAccount        = usagefleet.GeminiAccount
	fleetAntigravityAccount   = usagefleet.AntigravityAccount
	fleetUsageInputs          = usagefleet.Inputs
	fleetChatOnAccount        = usagefleet.ChatOnAccount
	roleSpend                 = usagefleet.RoleSpend
	fleetCodexSnapshot        = usagefleet.CodexSnapshot
	fleetTokenCache           = usagefleet.TokenCache
	fleetCodexSnapshotAccount = usagefleet.CodexSnapshotAccount
)

const (
	fleetLimitOK               = usagefleet.LimitOK
	fleetLimitNear             = usagefleet.LimitNear
	fleetLimitAt               = usagefleet.LimitAt
	fleetLimitUnknown          = usagefleet.LimitUnknown
	fleetCacheFresh            = usagefleet.CacheFresh
	fleetCacheStale            = usagefleet.CacheStale
	fleetCacheEmpty            = usagefleet.CacheEmpty
	fleetLaneCoverageAvailable = usagefleet.LaneCoverageAvailable
	fleetLaneCoverageMissing   = usagefleet.LaneCoverageMissing
	fleetLaneCoverageInvalid   = usagefleet.LaneCoverageInvalid
	fleetLaneCoveragePartial   = usagefleet.LaneCoveragePartial
	fleetLaneCoverageStale     = usagefleet.LaneCoverageStale
	fleetEvidenceReported      = usagefleet.EvidenceReported
	fleetEvidenceObserved      = usagefleet.EvidenceObserved
	fleetEvidenceEstimated     = usagefleet.EvidenceEstimated
	fleetEvidenceUnreported    = usagefleet.EvidenceUnreported
	fleetEvidenceUnavailable   = usagefleet.EvidenceUnavailable
	fleetEvidenceNotApplicable = usagefleet.EvidenceNotApplicable
	fleetCodexSnapshotVersion  = usagefleet.CodexSnapshotVersion
)

var (
	fleetLimitState                      = usagefleet.LimitState
	fleetSameAccount                     = usagefleet.SameAccount
	foldLanesAtLimit                     = usagefleet.FoldLanesAtLimit
	readFleetChatsOnAccountsWithCoverage = usagefleet.ReadChatsOnAccountsWithCoverage
	fleetLanesAtLimitCoverage            = usagefleet.LanesAtLimitCoverage
	fleetStamp                           = usagefleet.Stamp
	codexWindowLabel                     = usagefleet.CodexWindowLabel
	foldFleetUsage                       = usagefleet.Fold
	saveFleetCodexSnapshot               = usagefleet.SaveCodexSnapshot
	fleetTokenEstimateMode               = usagefleet.TokenEstimateMode
	foldRoleSpend                        = usagefleet.FoldRoleSpend
	// fleetTokenCacheRefresh is set by `usage --fleet --refresh-estimate`.
)
