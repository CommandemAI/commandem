#if DEBUG
import AppKit
import SwiftUI

/// Synthetic evidence for the chat Raw toggle (Mission m-625f8d30). No provider,
/// session file or chat controller is touched: the fixture lines go through the
/// real loader renderer (`ChatRawStreamLoader.render`) and the real read-only
/// document view (`ChatRawStreamTextView`). The rendered case is a plain
/// stand-in for the same exchange, for contrast only.
enum ChatRawStreamFixture {
    static let lines: [String] = [
        #"{"type":"user","message":{"role":"user","content":"RAW_FIXTURE_USER List the failing checks."},"timestamp":"2026-12-09T10:00:00Z"}"#,
        #"{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"RAW_FIXTURE_ASSISTANT Two checks fail: lint and e2e."}]},"timestamp":"2026-12-09T10:00:04Z"}"#,
        #"{"type":"result","subtype":"success","is_error":false,"duration_ms":4120}"#,
    ]
    static var content: ChatRawStreamContent { ChatRawStreamLoader.render(lines: lines) }
}

struct ChatRawStreamSnapshotView: View {
    var body: some View {
        VStack(spacing: 0) {
            ChatRawStreamTextView(text: ChatRawStreamFixture.content.text)
            HStack {
                Text(ChatRawStreamFixture.content.note).font(.caption).foregroundStyle(.secondary)
                Spacer()
                Text("Reload").font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 10).padding(.vertical, 4)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

struct ChatRawStreamRenderedContrastView: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("List the failing checks.")
                .padding(8).background(Color.accentColor.opacity(0.2)).cornerRadius(8)
            Text("Two checks fail: lint and e2e.")
                .padding(8).background(Color.secondary.opacity(0.15)).cornerRadius(8)
            Spacer()
        }
        .padding(12)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=chat-raw renders both cases.
    static func renderChatRawStreamSamples(into dir: String) {
        shot("chat-raw-stream", into: dir, size: CGSize(width: 900, height: 360)) {
            ChatRawStreamSnapshotView()
        }
        shot("chat-raw-rendered-contrast", into: dir, size: CGSize(width: 900, height: 360)) {
            ChatRawStreamRenderedContrastView()
        }
    }
}
#endif
