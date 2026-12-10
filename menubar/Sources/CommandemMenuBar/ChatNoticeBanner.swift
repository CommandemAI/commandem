import AppKit
import SwiftUI

enum ChatAPIRetryVocab: String {
    case noticeCategory = "claude_api_retry"
}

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

    /// The banner is the notice's Details popover, which is its own window and
    /// sizes to its content's ideal size. A long notice laid out on one line made
    /// that window as wide as the text and it drew across the screen over other
    /// apps (owner screenshot, 2026-11-28; Mission m-92ecc379). The content now
    /// wraps inside this width, so the popover stays within a panel-sized box.
    static let maxWidth: CGFloat = 420
    static let idealWidth: CGFloat = 360

    /// The Copy action: the notice's full text onto `pasteboard`.
    @discardableResult
    static func copy(_ text: String, to pasteboard: NSPasteboard = .general) -> Bool {
        pasteboard.clearContents()
        return pasteboard.setString(text, forType: .string)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(notice.text)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityLabel("Notice: \(notice.text)")
            HStack(spacing: Space.sm) {
                Button("Copy") { Self.copy(notice.text) }
                    .accessibilityLabel("Copy notice text")
                    .help("Copy this notice's text")
                if notice.offersStartFresh, let onStartFresh {
                    Button(ChatCarryOverVocab.startFreshLabel, action: onStartFresh)
                        .accessibilityLabel(ChatCarryOverVocab.startFreshLabel)
                        .help("Restart this chat without the carried session or context")
                }
                Spacer(minLength: 0)
                Button("Dismiss", action: onDismiss)
                    .accessibilityLabel("Dismiss notice")
                    .help("Dismiss this informational notice")
            }
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .frame(minWidth: 200, idealWidth: Self.idealWidth, maxWidth: Self.maxWidth, alignment: .leading)
        .accessibilityElement(children: .contain)
    }
}
