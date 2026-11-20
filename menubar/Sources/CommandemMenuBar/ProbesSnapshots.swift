#if DEBUG
import AppKit
import SwiftUI

/// Off-screen sample of Probes (COMMANDEM_SNAPSHOT_ONLY=probes): the settings section, and the one-line notice
/// in each state (pending with Undo, sent with Undo, recovered, gave up).
extension Snapshot {
    @MainActor static func renderProbesSamples(into dir: String) {
        // The composer's top chip row, with the Probes chip in each candidate spot, and the pending notice above it.
        let model = CommandemModel()
        for width in [720, 540] {
            for (name, override, notice) in [("on", ProbePrefs.ChatOverride.on, nil as ProbeNotice?),
                                             ("off", .off, nil),
                                             ("pending", .on, ProbeNotice(kind: .transientRetry, state: .pending(deadline: Date().addingTimeInterval(8.5)), attempt: 2))] {
                for dark in [false, true] {
                    let chat = CommandemChat()
                    chat.probeOverride = override
                    chat.probeNotice = notice
                    shot("probes-composer-\(width)-\(name)-\(dark ? "dark" : "light")",
                         into: dir, size: CGSize(width: CGFloat(width), height: 90)) {
                        VStack(spacing: 0) {
                            ChatProbeStrip(chat: chat)
                            ChatPaneView(project: "Synthetic workspace", model: model, chat: chat,
                                         mode: .constant("default"), chatModel: .constant("default"),
                                         chatEffort: .constant("default"), chatAgent: .constant("claude"),
                                         chatWorkbench: .constant(false), pick: .constant(.auto),
                                         reloadNonce: .constant(0), findRequest: .constant(0))
                                .chatContextHeader
                        }
                        .frame(width: CGFloat(width), height: 90, alignment: .top)
                        .background(Color(nsColor: .windowBackgroundColor))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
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
