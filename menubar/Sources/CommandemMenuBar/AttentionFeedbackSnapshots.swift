#if DEBUG
import AppKit
import SwiftUI

/// Hosts the real hover action bar so the turn menu can be snapshotted
/// without a pointer (the live bar is added on hover).
private struct HoverBarHost: NSViewRepresentable {
    let spec: HoverBarSpec
    func makeNSView(context: Context) -> NSView {
        let bar = HoverActionBar(spec: spec, onAction: { _, _ in })
        let holder = NSView()
        bar.translatesAutoresizingMaskIntoConstraints = false
        holder.addSubview(bar)
        NSLayoutConstraint.activate([
            bar.leadingAnchor.constraint(equalTo: holder.leadingAnchor, constant: 8),
            bar.topAnchor.constraint(equalTo: holder.topAnchor, constant: 8),
        ])
        return holder
    }
    func updateNSView(_ nsView: NSView, context: Context) {}
}

extension Snapshot {
    /// The Needs you pill with its "Not for me" action, and the turn menu with
    /// "Should have flagged me" (an unflagged turn) and "Not for me" (the
    /// flagged one), Midnight and light.
    @MainActor
    static func renderAttentionFeedbackSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [
            CommandemChat.ChatMessage(role: "user", text: "Can you set up the release?"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "I need you to create the App Store Connect record first. Should I wait for you?"),
            CommandemChat.ChatMessage(role: "assistant", text: "Meanwhile I will keep the build green."),
        ]
        let flagged = HoverBarSpec(id: msgs[1].id, items: [
            .init(symbol: "doc.on.doc", title: "Copy", action: "copy"),
            .init(symbol: "bell.slash", title: "Not for me", action: "attn-notforme"),
        ], stamp: nil)
        let unflagged = HoverBarSpec(id: msgs[2].id, items: [
            .init(symbol: "doc.on.doc", title: "Copy", action: "copy"),
            .init(symbol: "exclamationmark.bubble", title: "Should have flagged me", action: "attn-missed"),
        ], stamp: nil)
        // Control: only symbols that shipped before attention feedback, in the same host.
        let control = HoverBarSpec(id: msgs[1].id, items: [
            .init(symbol: "doc.on.doc", title: "Copy", action: "copy"),
            .init(symbol: "arrowshape.turn.up.left", title: "Reply", action: "reply"),
            .init(symbol: "pencil", title: "Edit and rewind", action: "edit"),
        ], stamp: nil)
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            let scheme = dark ? "midnight" : "light"
            withAppearancePref(dark: dark) {
                shot("attention-pill-\(scheme)", into: dir, size: CGSize(width: 560, height: 260)) {
                    AppKitTranscriptView(messages: msgs, fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: msgs.count, onShowAllHistory: {},
                                         needsYouMessage: msgs[1].id)
                        .frame(height: 240)
                        .preferredColorScheme(dark ? .dark : .light)
                }
                shot("attention-turnmenu-\(scheme)", into: dir, size: CGSize(width: 320, height: 150)) {
                    VStack(alignment: .leading, spacing: 4) {
                        HoverBarHost(spec: flagged).frame(width: 300, height: 40)
                        HoverBarHost(spec: unflagged).frame(width: 300, height: 40)
                        HoverBarHost(spec: control).frame(width: 300, height: 40)
                    }
                    .themedSurface(.base, fallback: Color.clear)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
