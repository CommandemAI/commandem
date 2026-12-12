#if DEBUG
import SwiftUI

// Snapshot cases for the Admiral's staff card on the Bridge (Mission
// m-004f079c): Midnight and light, with a board that shows every state and an
// empty seat. COMMANDEM_SNAPSHOT_ONLY=bridge-staff renders just these.

enum BridgeStaffSnapshotCatalog {
    static let names = ["midnight", "light"].map { "bridge-staff-\($0)-760.png" }
        + ["midnight", "light"].map { "bridge-staff-compact-\($0)-360.png" }
        + ["midnight", "light"].map { "bridge-staff-focused-\($0)-760.png" }
        + ["midnight", "light"].map { "bridge-guard-details-\($0)-320.png" }
        + ["midnight", "light"].map { "bridge-guard-member-sheet-\($0)-440.png" }

    static var fixtureBoard: BridgeStaffBoard { BridgeStaff.board(fixtureSquadron) }

    static var fixtureSquadron: SquadronJSON {
        func member(_ id: String, _ role: String, _ status: String, why: String? = nil, blocked: String? = nil,
                    commit: String? = nil, staleness: String = "fresh", duty: String? = nil) -> String {
            func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
            let c = commit.map { "{\"sha\":\"abc1234\",\"subject\":\"\($0)\"}" } ?? "null"
            return """
            {"id":"\(id)","role":"\(role)","agent":"claude","status":"\(status)","staleness":"\(staleness)",
             "why":\(q(why)),"blocked_reason":\(q(blocked)),"last_commit":\(c),"left_at":null,"dismissed":false,"duty":\(q(duty))}
            """
        }
        let json = """
        {"id":"sq-staff","title":"the Admiral's staff","project":"Harbor","open":true,"standing":true,"coordinator":"lane-18",
         "members":[\(member("lane-18", "coordinator", "running", why: "landing batch 5")),
                    \(member("share-builder", "builder", "running", commit: "Export gate for shared links")),
                    \(member("side", "builder", "done", commit: "Snapshot fixture for Harbor", duty: "standby")),
                    \(member("reviewer", "reviewer", "stopped", why: "no review queued", duty: "parked")),
                    \(member("staff-auditor", "auditor", "done", commit: "Audit: two findings, one fixed")),
                    \(member("staff-diagnostician", "diagnostician", "blocked", blocked: "needs the crash log")),
                    \(member("staff-fleet", "fleet-watch", "running", why: "all projects quiet")),
                    \(member("staff-research", "researcher", "running", staleness: "stale"))]}
        """
        return try! JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }
}

extension Snapshot {
    static func renderBridgeStaffSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                shot("bridge-staff-" + (dark ? "midnight" : "light") + "-760", into: dir, size: CGSize(width: 760, height: 440)) {
                    staged(dark: dark, theme: theme) {
                        BridgeStaffCard(board: BridgeStaffSnapshotCatalog.fixtureBoard, now: BridgeFixtures.now)
                    }
                }
                let mode = dark ? "midnight" : "light"
                shot("bridge-staff-compact-\(mode)-360", into: dir, size: CGSize(width: 360, height: 300)) {
                    staged(dark: dark, theme: theme) {
                        BridgeStaffCard(board: BridgeStaffSnapshotCatalog.fixtureBoard, now: BridgeFixtures.now,
                                        focusedOverride: "share-builder", forceCompact: true)
                    }
                }
                shot("bridge-staff-focused-\(mode)-760", into: dir, size: CGSize(width: 760, height: 440)) {
                    staged(dark: dark, theme: theme) {
                        BridgeStaffCard(board: BridgeStaffSnapshotCatalog.fixtureBoard, now: BridgeFixtures.now,
                                        focusedOverride: "share-builder", forceCompact: false)
                    }
                }
                shot("bridge-guard-details-\(mode)-320", into: dir, size: CGSize(width: 320, height: 260)) {
                    staged(dark: dark, theme: theme) {
                        BridgeGuardDetailsView(lines: BridgeStaffSnapshotCatalog.fixtureBoard.roster[1].details)
                            .overviewCardSurface()
                    }
                }
                shot("bridge-guard-member-sheet-\(mode)-440", into: dir, size: CGSize(width: 480, height: 520)) {
                    staged(dark: dark, theme: theme) {
                        let m = BridgeStaffSnapshotCatalog.fixtureSquadron.members[2]
                        GuardMemberDetailsSheet(title: "Builder side", lines: GuardNavigation.sheetLines(m, roleLabel: "Builder"),
                                                canWake: false, canOpenWorkbench: false, canViewLog: false)
                    }
                }
            }
        }
    }

    private static func staged<Content: View>(dark: Bool, theme: LoadedTheme, @ViewBuilder _ content: () -> Content) -> some View {
        OverviewAppearanceBoundary(appearanceOverride: nil) { content() }
            .padding(Space.lg)
            .frame(maxHeight: .infinity, alignment: .top)
            .themedSurface(.base, fallback: Color.clear)
            .themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
    }
}
#endif
