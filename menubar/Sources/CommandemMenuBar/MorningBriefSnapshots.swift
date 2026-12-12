#if DEBUG
import SwiftUI

// Snapshot cases for the Bridge's morning brief card (Mission m-179a8ce1):
// a busy night and a quiet night, light and dark, at 980 and 520 points.
// Fixture data only, rendered in-process by the snapshot harness (never make
// snapshots on the owner's host; the harness runs in the VM).
// COMMANDEM_SNAPSHOT_ONLY=morning-brief renders just these.

enum MorningBriefSnapshotCatalog {
    static let widths = [980, 520]
    static var names: [String] {
        var out: [String] = []
        for scheme in ["dark", "light"] {
            for w in widths { for state in ["busy", "quiet"] { out.append("morning-brief-\(state)-\(w)-\(scheme).png") } }
        }
        return out
    }

    static let busy = MorningBrief(
        day: "2026-12-04", headline: "2 finished, 1 failed, 3 waiting on you, nightly failing", quiet: false,
        landedCount: 2, landed: [MorningBriefLine(project: "Commandem", text: "fix the slot race"),
                                 MorningBriefLine(project: "Nimbus", text: "tidy the readme")],
        failedCount: 1, failed: [MorningBriefLine(project: "Commandem", text: "migrate the store (budget)")],
        stepsCount: 3, steps: [MorningBriefLine(project: "Commandem", text: "Pick the sample size"),
                               MorningBriefLine(project: "Nimbus", text: "Approve the release notes")],
        nightlyState: "failing", usageLines: ["work account: 91% used"], dismissed: false)

    static let quiet = MorningBrief(
        day: "2026-12-04", headline: "Quiet night: nothing needs you.", quiet: true,
        landedCount: 0, landed: [], failedCount: 0, failed: [], stepsCount: 0, steps: [],
        nightlyState: "passing", usageLines: [], dismissed: false)
}

extension Snapshot {
    static func renderMorningBriefSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            let scheme = dark ? "dark" : "light"
            withAppearancePref(dark: dark) {
                for w in MorningBriefSnapshotCatalog.widths {
                    for (state, brief) in [("busy", MorningBriefSnapshotCatalog.busy), ("quiet", MorningBriefSnapshotCatalog.quiet)] {
                        shot("morning-brief-\(state)-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: state == "busy" ? 300 : 120)) {
                            MorningBriefCard(commandemPath: nil, store: MorningBriefStore.fixture(brief))
                                .padding(Space.md)
                                .frame(maxHeight: .infinity, alignment: .top)
                                .themedSurface(.base, fallback: Color.clear).themedForeground()
                                .tint(Color(hex: theme.accent))
                                .preferredColorScheme(dark ? .dark : .light)
                        }
                    }
                }
            }
        }
    }
}
#endif
