#if DEBUG
import SwiftUI

// Snapshot cases for the Bridge and Review dashboards (Mission m-92ecc379):
// empty, busy and many-items states, plus one with a tile filter on, each in
// the Midnight (dark) and Paper (light) themes. Fixture data only; the real
// panes render through their preview seams inside the work-pane chrome.
// COMMANDEM_SNAPSHOT_ONLY=dashboards renders just these.

enum DashboardSnapshotCatalog {
    static let bridgeStates = ["empty", "busy", "crowded", "failed-sources", "debrief-failed", "fleet-cards", "runner-unknown", "failed-actions"]
    static let reviewStates = ["empty", "busy", "crowded", "unknown-branches", "pr-failed",
                               "filter-failed-empty", "filter-prs-empty"]

    /// Command view (Mission m-e1371166): busy and empty fleets, wide and narrow.
    static let commandCases = [("busy", 980), ("empty", 980), ("busy", 520), ("empty", 520)]

    static var names: [String] {
        var out: [String] = []
        for dark in [true, false] {
            let scheme = dark ? "dark" : "light"
            out += commandCases.map { "dashboard-bridge-command-\($0.0)-\($0.1)-\(scheme).png" }
            out += bridgeStates.map { "dashboard-bridge-\($0)-\(scheme).png" }
            out += reviewStates.map { "review-dash-\($0)-\(scheme).png" }
        }
        return out + ["review-dash-busy-520-dark.png"]
    }
}

extension Snapshot {
    static func renderDashboardSamples(into dir: String) {
        let model = CommandemModel()
        let bridgeCases: [(String, BridgeInput, Bool, CGFloat)] = [
            ("empty", BridgeFixtures.dashboardEmpty, false, 1000),
            ("busy", BridgeFixtures.dashboardBusy, false, 2600),
            ("crowded", BridgeFixtures.dashboardCrowded, false, 2600),
            ("failed-sources", BridgeFixtures.dashboardFailedSources, false, 1300),
            ("debrief-failed", BridgeFixtures.dashboardBusy, true, 2600),
            ("fleet-cards", BridgeFixtures.dashboardFleetCards, false, 1150),
            // Header: "empty" draws "Runner: not running", "busy" draws "Runner: running",
            // this one has no runner sentence at all (state unknown).
            ("runner-unknown", BridgeFixtures.dashboardRunnerUnknown, false, 1000),
            // The failed view with two rows: Open on both, Diff on the one with a branch.
            ("failed-actions", BridgeFixtures.dashboardFailedActions, true, 1500),
        ]
        let reviewCases: [(String, ReviewInput, CGFloat, CGFloat)] = [
            ("empty", BridgeFixtures.reviewDashboardEmpty, 980, 700),
            ("busy", BridgeFixtures.reviewDashboard, 980, 700),
            ("crowded", BridgeFixtures.reviewDashboardCrowded, 980, 700),
            ("unknown-branches", BridgeFixtures.reviewUnknownBranches, 980, 700),
            ("pr-failed", BridgeFixtures.reviewPRFailed, 980, 700),
        ]
        func reviewShot(_ name: String, _ input: ReviewInput, width: CGFloat, height: CGFloat, theme: LoadedTheme, dark: Bool,
                        filter: ReviewFilter? = nil) {
            shot(name, into: dir, size: CGSize(width: width, height: height)) {
                SuperPaneChrome(title: WorkPane.review.title, icon: WorkPane.review.icon, host: WorkPaneHost(), contentKey: name) {
                    ReviewPaneView(model: model, paneHost: WorkPaneHost(), previewInput: input,
                                   previewAvatars: BridgeFixtures.avatars, previewNow: BridgeFixtures.now,
                                   previewFilter: filter,
                                   previewDiff: .ready(ReviewDiffSnapshotCatalog.diff))
                }
                .themedSurface(.base, fallback: Color.clear)
                .themedForeground()
                .tint(Color(hex: theme.accent))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            let scheme = dark ? "dark" : "light"
            withAppearancePref(dark: dark) {
                for (state, input, width, height) in reviewCases {
                    reviewShot("review-dash-\(state)-\(scheme)", input, width: width, height: height, theme: theme, dark: dark)
                }
                reviewShot("review-dash-filter-failed-empty-\(scheme)", BridgeFixtures.reviewDashboardEmpty,
                           width: 980, height: 420, theme: theme, dark: dark, filter: .failed)
                reviewShot("review-dash-filter-prs-empty-\(scheme)", BridgeFixtures.reviewDashboardEmpty,
                           width: 980, height: 420, theme: theme, dark: dark, filter: .pullRequests)
                if dark {
                    reviewShot("review-dash-busy-520-dark", BridgeFixtures.reviewDashboard, width: 520, height: 1900, theme: theme, dark: true)
                }
                for (state, width) in DashboardSnapshotCatalog.commandCases {
                    let busy = state == "busy"
                    let name = "dashboard-bridge-command-\(state)-\(Int(width))-\(scheme)"
                    shot(name, into: dir, size: CGSize(width: width, height: busy ? (width < 600 ? 7200 : 4800) : 1500)) {
                        SuperPaneChrome(title: WorkPane.bridge.title, icon: WorkPane.bridge.icon, host: WorkPaneHost(), contentKey: name) {
                            BridgePaneView(model: model, paneHost: WorkPaneHost(),
                                           previewInput: busy ? BridgeFixtures.dashboardCommandBusy : BridgeFixtures.dashboardCommandEmpty,
                                           previewAvatars: BridgeFixtures.avatars, previewNow: BridgeFixtures.now,
                                           previewRolePayload: RolesSettingsPayload.fixture)
                        }
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                for (state, input, debriefFailed, height) in bridgeCases {
                    let name = "dashboard-bridge-\(state)-\(scheme)"
                    shot(name, into: dir, size: CGSize(width: 980, height: height)) {
                        SuperPaneChrome(title: WorkPane.bridge.title, icon: WorkPane.bridge.icon, host: WorkPaneHost(), contentKey: name) {
                            BridgePaneView(model: model, paneHost: WorkPaneHost(), previewInput: input,
                                           previewAvatars: BridgeFixtures.avatars, previewNow: BridgeFixtures.now,
                                           previewRolePayload: RolesSettingsPayload.fixture,
                                           previewDebriefFailed: debriefFailed,
                                           previewStartWorkOpen: state == "empty")
                        }
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }
}
#endif
