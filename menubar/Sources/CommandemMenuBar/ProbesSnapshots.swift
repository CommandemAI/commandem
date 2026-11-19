#if DEBUG
import AppKit
import SwiftUI

/// Off-screen sample of Probes (COMMANDEM_SNAPSHOT_ONLY=probes): the settings section, and the one-line notice
/// in each state (pending with Undo, sent with Undo, recovered, gave up).
extension Snapshot {
    @MainActor static func renderProbesSamples(into dir: String) {
        let soon = Date().addingTimeInterval(8.5)
        for dark in [false, true] {
            shot("probes-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 760, height: 560)) {
                VStack(alignment: .leading, spacing: Space.md) {
                    ProbesSettingsSection()
                    Divider()
                    ProbeLineView(notice: ProbeNotice(kind: .idleNudge, state: .sent))
                    ProbeLineView(notice: ProbeNotice(kind: .transientRetry, state: .pending(deadline: soon), attempt: 2))
                    ProbeLineView(notice: ProbeNotice(kind: .transientRetry, state: .sent, attempt: 2))
                    ProbeLineView(notice: ProbeNotice(kind: .limitReset, state: .sent))
                    ProbeLineView(notice: ProbeNotice(kind: .stuckTurn, state: .done))
                    ProbeLineView(notice: ProbeNotice(kind: .transientRetry, state: .gaveUp))
                }
                .padding(Space.lg)
                .frame(width: 760, height: 560, alignment: .topLeading)
                .background(Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
