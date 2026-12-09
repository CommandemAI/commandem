import AppKit
import SwiftUI

// "Raw" view of a chat tab: the provider's own transcript lines for the tab's
// session, unparsed, read-only. Trigger: Roadmap Mission 67 (Raw toggle per chat
// tab). The app keeps no unparsed stream text in memory, so this reads the
// provider's session file (the same locators StuckTurnProbe uses) and shows only
// its capped tail. Render rules: one NSTextView document, the file read happens
// off the main actor, and the caps below are the content caps (a read cap is not
// a render cap, so lines and bytes are capped again on the way into the document).

struct ChatRawStreamContent: Equatable {
    var text: String
    /// Plain-words state for the footer: what was shown or why nothing is.
    var note: String
}

enum ChatRawStreamLoader {
    static let maxReadBytes = 256 * 1024
    static let maxLines = 400
    static let maxLineChars = 4000
    static let maxDocumentChars = 400_000

    /// Pure; unit-tested. Keeps the last `maxLines` lines, each cut to `maxLineChars`,
    /// and the whole document under `maxDocumentChars` (dropping the oldest lines).
    static func render(lines: [String]) -> ChatRawStreamContent {
        var kept = Array(lines.suffix(maxLines))
        let droppedByCount = lines.count - kept.count
        kept = kept.map { $0.count > maxLineChars ? String($0.prefix(maxLineChars)) + " [line cut]" : $0 }
        var total = kept.reduce(0) { $0 + $1.count + 1 }
        var droppedBySize = 0
        while total > maxDocumentChars, !kept.isEmpty {
            total -= kept.removeFirst().count + 1
            droppedBySize += 1
        }
        let dropped = droppedByCount + droppedBySize
        let note = dropped > 0
            ? "Showing the last \(kept.count) lines of the session file (\(dropped) earlier lines not shown)."
            : "Showing \(kept.count) line\(kept.count == 1 ? "" : "s") of the session file."
        return ChatRawStreamContent(text: kept.joined(separator: "\n"), note: note)
    }

    /// The provider's transcript file for the session, or nil.
    static func transcriptURL(agent: String, sessionID: String, account: String?, home: URL,
                              support: URL, environment: [String: String]) -> URL? {
        switch agent {
        case "claude":
            guard let config = StuckTurnProbe.claudeConfig(account: account, home: home, support: support,
                                                           environment: environment) else { return nil }
            return StuckTurnLocator.claudeTranscript(sessionID: sessionID, config: config)
        case "codex":
            guard case .root(let sessions) = CodexSessionsRoot.resolve(account: account, support: support,
                                                                       home: home, environment: environment)
            else { return nil }
            return StuckTurnLocator.codexRollout(sessionID: sessionID, sessionsRoot: sessions)
        case "antigravity": return StuckTurnLocator.antigravityTranscript(sessionID: sessionID, home: home)
        case "grok": return StuckTurnLocator.grokTranscript(sessionID: sessionID, home: home, environment: environment)
        case "gemini": return StuckTurnLocator.geminiSession(sessionID: sessionID, home: home)
        default: return nil
        }
    }

    /// Reads and renders. Blocking file I/O: call off the main actor only.
    nonisolated static func load(agent: String, sessionID: String?, account: String?,
                                 home: URL = FileManager.default.homeDirectoryForCurrentUser,
                                 support: URL = ThemeStore.supportDir,
                                 environment: [String: String] = ProcessInfo.processInfo.environment)
        -> ChatRawStreamContent {
        guard let sessionID, !sessionID.isEmpty else {
            return .init(text: "", note: "No session yet. Send a message first.")
        }
        guard let url = transcriptURL(agent: agent, sessionID: sessionID, account: account, home: home,
                                      support: support, environment: environment) else {
            return .init(text: "", note: "No session file found for this chat on this Mac.")
        }
        let lines = StuckTurnProbe.tail(of: url, maxBytes: maxReadBytes)
        return lines.isEmpty ? .init(text: "", note: "The session file is empty.") : render(lines: lines)
    }
}

/// Read-only monospaced document. One NSTextView; selection, copy and Find work natively.
struct ChatRawStreamTextView: NSViewRepresentable {
    let text: String

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        scroll.hasVerticalScroller = true
        if let tv = scroll.documentView as? NSTextView {
            tv.isEditable = false
            tv.isSelectable = true
            tv.usesFindBar = true
            tv.isIncrementalSearchingEnabled = true
            tv.font = .monospacedSystemFont(ofSize: 11, weight: .regular)
            tv.textColor = .labelColor
            tv.drawsBackground = false
            tv.textContainerInset = NSSize(width: 8, height: 8)
            tv.setAccessibilityLabel("Raw provider stream")
        }
        scroll.drawsBackground = false
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? NSTextView, tv.string != text else { return }
        tv.string = text
        tv.scrollToEndOfDocument(nil)
    }
}

/// The pane body when the Raw toggle is on. Loads once per appearance and on Reload.
struct ChatRawStreamPane: View {
    let agent: String
    let sessionID: String?
    let account: String?
    @State private var loaded: ChatRawStreamContent?

    var body: some View {
        VStack(spacing: 0) {
            if let shown = loaded {
                ChatRawStreamTextView(text: shown.text)
                HStack {
                    Text(shown.note).font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    Button("Reload") { loaded = nil; reload() }.buttonStyle(.borderless).font(.caption)
                }
                .padding(.horizontal, 10).padding(.vertical, 4)
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("chat.raw.stream")
        .task(id: sessionID ?? "") { reload() }
    }

    private func reload() {
        let engine: String = agent
        let session: String? = sessionID
        let acct: String? = account
        Task.detached(priority: .userInitiated) {
            let result = ChatRawStreamLoader.load(agent: engine, sessionID: session, account: acct)
            await MainActor.run { loaded = result }
        }
    }
}
