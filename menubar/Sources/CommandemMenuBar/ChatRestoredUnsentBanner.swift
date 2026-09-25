import SwiftUI

/// The chip/banner for text a PRIOR quit left unsent or held (mission
/// m-1066c30f), shown once a chat's session is live again and
/// ChatLifecyclePrefs.ResumeUnsent is `.chip` -- under `.autoResend` (the
/// default) these items are sent immediately instead and this banner never
/// appears (see CommandemChat.applyRestoredUnsentIfAny). Every affordance is
/// a decision, never a silent auto-fire (that's the OTHER policy): send them
/// all, or discard.
struct ChatRestoredUnsentBanner: View, Equatable {
    let items: [ChatUnsentPrefs.Item]
    let onSend: () -> Void
    let onDiscard: () -> Void

    static func == (a: Self, b: Self) -> Bool { a.items == b.items }

    static func headline(_ items: [ChatUnsentPrefs.Item]) -> String {
        let n = items.count
        if n == 1, let first = items.first {
            let preview = first.text.count > 60 ? String(first.text.prefix(60)) + "…" : first.text
            return "Unsent from before quit: \(preview)"
        }
        return "\(n) messages unsent from before quit"
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "arrow.uturn.backward.circle")
                .accessibilityHidden(true)
            Text(Self.headline(items))
                .font(.caption)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Send") { onSend() }
                .font(.caption)
                .help("Send the restored message\(items.count == 1 ? "" : "s") now")
            Button("Discard") { onDiscard() }
                .font(.caption)
                .help("Drop the restored message\(items.count == 1 ? "" : "s") without sending")
        }
        .foregroundStyle(.secondary)
        .padding(.horizontal, Space.sm)
        .accessibilityLabel("Restored unsent messages: \(Self.headline(items))")
    }
}
