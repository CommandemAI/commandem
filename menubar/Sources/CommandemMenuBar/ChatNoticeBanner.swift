import SwiftUI

struct ChatNoticeOccurrence: Equatable {
    let id = UUID()
    let text: String
}

/// Informational chat status, kept separate from errors and quota decisions.
struct ChatNoticeBanner: View, Equatable {
    let notice: ChatNoticeOccurrence
    let onDismiss: () -> Void

    static func == (a: Self, b: Self) -> Bool { a.notice == b.notice }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Text(notice.text)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityLabel("Notice: \(notice.text)")
            Button("Dismiss", action: onDismiss)
                .accessibilityLabel("Dismiss notice")
                .help("Dismiss this informational notice")
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .accessibilityElement(children: .contain)
    }
}
