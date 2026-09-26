import SwiftUI

/// The labeled card for a staged note a lane received while it was not live
/// (AnnounceWatch's .drafted outcome -- an operator note, or another
/// project's agent addressing this one via `commandem announce --to`).
///
/// Trigger, 2026-09-26: a --draft note landed silently in the OWNER's free-
/// text composer, indistinguishable from something they typed, with no
/// affordance beyond manually editing/sending it -- and the note's own
/// "reply to X only" hint is a shell command, not something a tap can act
/// on. This card names the sender and gives Send (delivers `sendText`
/// verbatim, starting the lane if it isn't running yet) or Discard, matching
/// ChatRestoredUnsentBanner's doctrine: every affordance is a decision,
/// never a silent auto-fire.
struct PendingAnnounceCard: View, Equatable {
    let note: AnnounceWatch.PendingAnnounceNote
    let onSend: () -> Void
    let onDiscard: () -> Void

    static func == (a: Self, b: Self) -> Bool { a.note == b.note }

    private var headline: String {
        note.from.isEmpty ? "Note from operator" : "Note from \(ChatAgentPrefs.label(note.from))"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Image(systemName: "envelope.badge")
                    .accessibilityHidden(true)
                Text(headline)
                    .font(.caption.weight(.semibold))
                    .lineLimit(1)
                Spacer()
                Button("Send") { onSend() }
                    .font(.caption)
                    .help("Send this note now, starting the chat if it isn't running")
                Button("Discard") { onDiscard() }
                    .font(.caption)
                    .help("Drop this note without sending")
            }
            Text(note.message)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(3)
            if !note.options.isEmpty {
                Text("Suggested: " + note.options.joined(separator: " | "))
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
        .padding(Space.sm)
        .background(.thinMaterial, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(headline): \(note.message)")
    }
}
