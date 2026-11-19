import AppKit
import SwiftUI

// Diff line comments (competitor improvement 1). The owner hovers a line in
// the diff pane, taps +, and writes a comment. Comments queue as pending,
// anchored to file + line + the neighboring lines; "Send N comments" posts ONE
// message to the project's chat. The anchoring rule, the outdated rule, the
// state file and the send all live in Go (internal/diffcomments, reached via
// `commandem review comment|comments|send|discard`); this file only renders
// and dispatches. Every call runs off the render path through CommandemExec.

/// One pending comment as `commandem review comments --json` reports it.
struct DiffLineComment: Decodable, Equatable, Identifiable {
    let id: String
    let file: String
    let line: Int
    let quote: String
    let text: String
    /// "current" or "outdated". An outdated comment keeps its recorded line;
    /// it is flagged, never moved.
    let status: String
    var isOutdated: Bool { status == "outdated" }
}

enum DiffLineCommentWire {
    private struct List: Decodable { let comments: [DiffLineComment] }
    static func decodeList(_ json: String) -> [DiffLineComment]? {
        guard let data = json.data(using: .utf8) else { return nil }
        return (try? JSONDecoder().decode(List.self, from: data))?.comments
    }
}

/// The new-side line a rendered diff line stands on; carried as an attribute
/// on that line's run so the hover "+" can name it.
@objc(CommandemMenuBarDiffCommentAnchor)
final class DiffCommentAnchor: NSObject {
    let file: String
    let line: Int
    let text: String
    init(file: String, line: Int, text: String) {
        self.file = file; self.line = line; self.text = text; super.init()
    }
}

@MainActor
final class DiffLineCommentStore: ObservableObject {
    @Published private(set) var comments: [DiffLineComment] = []
    @Published var lastError: String?
    @Published private(set) var sending = false

    init() {}
    /// Fixture seam for the snapshot and tests; never used by the app.
    init(previewComments: [DiffLineComment]) { comments = previewComments }

    private var project = ""
    private var binaryPath: String?
    func configure(project: String, commandemPath: String?) {
        self.project = project; self.binaryPath = commandemPath
    }

    private func run(_ args: [String]) async -> CommandemExec.Result? {
        guard !project.isEmpty, let bin = binaryPath else {
            lastError = "Comments need the commandem binary, which was not found."
            return nil
        }
        return await CommandemExec.captureRaw(binary: bin, args: args, cwd: nil, timeout: 30)
    }

    func reload() async {
        guard let r = await run(["review", "comments", project, "--json"]) else { return }
        guard r.ok, let list = DiffLineCommentWire.decodeList(r.output) else {
            lastError = "Couldn't read pending comments: \(CommandemDiff.errorSummary(r.combined))"
            return
        }
        if list != comments { comments = list }
    }

    func add(file: String, line: Int, text: String) async {
        guard let r = await run(["review", "comment", project, "\(file):\(line)", text, "--json"]) else { return }
        if !r.ok { lastError = "Comment not queued: \(CommandemDiff.errorSummary(r.combined))" }
        else { lastError = nil }
        await reload()
    }

    func discard(id: String) async {
        guard let r = await run(["review", "discard", project, id, "--json"]) else { return }
        if !r.ok { lastError = "Couldn't discard: \(CommandemDiff.errorSummary(r.combined))" }
        await reload()
    }

    func send() async {
        sending = true
        defer { sending = false }
        guard let r = await run(["review", "send", project, "--json"]) else { return }
        if r.ok { lastError = nil }
        else { lastError = "Comments not sent: \(CommandemDiff.errorSummary(r.combined))" }
        await reload()
    }

    /// Pure: the inline marker text under a commented line.
    nonisolated static func inlineLine(_ c: DiffLineComment) -> String {
        "    \u{25B8} \(c.text)" + (c.isOutdated ? "  [outdated]" : "")
    }
    nonisolated static func sendTitle(count: Int) -> String {
        count == 1 ? "Send 1 comment" : "Send \(count) comments"
    }
}

/// The strip above the diff: pending count, Send, and the list.
struct DiffCommentsBar: View {
    @ObservedObject var store: DiffLineCommentStore
    @State private var expanded: Bool
    init(store: DiffLineCommentStore, previewExpanded: Bool = false) {
        self.store = store
        _expanded = State(initialValue: previewExpanded)
    }

    var body: some View {
        if !store.comments.isEmpty || store.lastError != nil {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack(spacing: Space.sm) {
                    Button {
                        expanded.toggle()
                    } label: {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right").font(.caption2)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(expanded ? "Collapse pending comments" : "Expand pending comments")
                    Text("\(store.comments.count) pending comment\(store.comments.count == 1 ? "" : "s")")
                        .font(.caption).bold()
                    let stale = store.comments.filter(\.isOutdated).count
                    if stale > 0 {
                        Text("\(stale) outdated").font(.caption2).foregroundStyle(StatusPalette.warn)
                    }
                    Spacer()
                    if store.sending { ProgressView().controlSize(.small) }
                    Button(DiffLineCommentStore.sendTitle(count: store.comments.count)) {
                        Task { await store.send() }
                    }
                    .font(.caption)
                    .disabled(store.comments.isEmpty || store.sending)
                    .accessibilityIdentifier("diff.comments.send")
                }
                if let err = store.lastError {
                    Text(err).font(.caption2).foregroundStyle(StatusPalette.bad).lineLimit(4)
                }
                if expanded {
                    ForEach(store.comments) { c in
                        HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
                            Text("\(c.file):\(c.line)").font(.caption2.monospaced())
                            if c.isOutdated {
                                Text("outdated").font(.caption2).foregroundStyle(StatusPalette.warn)
                            }
                            Text(c.text).font(.caption2).lineLimit(2).foregroundStyle(.secondary)
                            Spacer()
                            Button { Task { await store.discard(id: c.id) } } label: {
                                Image(systemName: "xmark.circle")
                            }
                            .buttonStyle(.borderless)
                            .accessibilityLabel("Discard comment on \(c.file) line \(c.line)")
                        }
                    }
                }
            }
            .padding(.horizontal)
        }
    }
}

/// The compose sheet opened by the hover "+".
struct DiffCommentComposer: View {
    let anchor: DiffCommentAnchor
    let onQueue: (String) -> Void
    let onCancel: () -> Void
    @State private var text = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Comment on \(anchor.file):\(anchor.line)").font(.headline)
            Text(anchor.text.isEmpty ? "(blank line)" : anchor.text)
                .font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(2)
            TextEditor(text: $text)
                .font(.body)
                .frame(minWidth: 380, minHeight: 90)
                .accessibilityLabel("Comment text")
            HStack {
                Spacer()
                Button("Cancel", role: .cancel, action: onCancel).keyboardShortcut(.cancelAction)
                Button("Queue comment") { onQueue(text) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding()
    }
}

/// Snapshot fixture: the real comments bar over the real diff document.
struct DiffCommentsPreview: View {
    static let comments = [
        DiffLineComment(id: "c1", file: "rules.go", line: 2, quote: "func fresh", text: "Why rename this? Callers still use old().", status: "current"),
        DiffLineComment(id: "c2", file: "rules.go", line: 4, quote: "return", text: "This branch lost its guard.", status: "outdated"),
    ]
    static let hunk = CommandemDiff.Hunk(
        filePath: "rules.go",
        fileHeader: "diff --git a/rules.go b/rules.go\n--- a/rules.go\n+++ b/rules.go",
        header: "@@ -1,4 +1,4 @@",
        body: " package rules\n-func old(p Project) bool { return p.Bucket == BucketQuiet }\n+func fresh(p Project) bool { return p.Bucket == BucketAttention }\n // context line\n+var _ = 1")
    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            DiffCommentsBar(store: DiffLineCommentStore(previewComments: Self.comments), previewExpanded: true)
            PaneTextDocument(text: DiffDoc.build(hunks: [Self.hunk], staged: false, linkable: 0,
                                                 commentable: true, comments: Self.comments))
        }
    }
}
