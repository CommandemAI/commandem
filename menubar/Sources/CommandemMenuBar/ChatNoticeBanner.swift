import SwiftUI

struct ChatNoticeOccurrence: Equatable {
    let id = UUID()
    let text: String
    /// The notice event's notice_category; ChatCarryOverVocab names the carry-over ones.
    var category: String? = nil

    var offersStartFresh: Bool { category == ChatCarryOverVocab.noticeCategory }
}

/// Informational chat status, kept separate from errors and quota decisions.
struct ChatNoticeBanner: View, Equatable {
    let notice: ChatNoticeOccurrence
    let onDismiss: () -> Void
    /// Shown only on a carry-over notice: restart this chat with no carried context.
    var onStartFresh: (() -> Void)? = nil

    static func == (a: Self, b: Self) -> Bool { a.notice == b.notice }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Text(notice.text)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityLabel("Notice: \(notice.text)")
            if notice.offersStartFresh, let onStartFresh {
                Button(ChatCarryOverVocab.startFreshLabel, action: onStartFresh)
                    .accessibilityLabel(ChatCarryOverVocab.startFreshLabel)
                    .help("Restart this chat without the carried session or context")
            }
            Button("Dismiss", action: onDismiss)
                .accessibilityLabel("Dismiss notice")
                .help("Dismiss this informational notice")
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .accessibilityElement(children: .contain)
    }
}
