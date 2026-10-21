import AppKit
import SwiftUI

/// An exact retained file-tab destination, not the currently visible project.
/// Byte equality avoids conflating distinct filesystem names by Unicode folding.
struct PassiveMarkdownRequest: Hashable, Sendable {
    let project: String
    let path: String
    let root: String?

    static func supports(path: String) -> Bool {
        let suffix = (path as NSString).pathExtension.lowercased()
        return suffix == "md" || suffix == "markdown"
    }

    static func resolveRoot(project: String, projects: [CommandemProject]) -> String? {
        let matches = projects.filter { $0.name.utf8.elementsEqual(project.utf8) }
        guard matches.count == 1, let match = matches.first, !match.workingDir.isEmpty else { return nil }
        return match.workingDir
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.project.utf8.elementsEqual(rhs.project.utf8)
            && lhs.path.utf8.elementsEqual(rhs.path.utf8)
            && equalRoot(lhs.root, rhs.root)
    }
    private static func equalRoot(_ lhs: String?, _ rhs: String?) -> Bool {
        switch (lhs, rhs) {
        case (nil, nil): return true
        case let (lhs?, rhs?): return lhs.utf8.elementsEqual(rhs.utf8)
        default: return false
        }
    }
    func hash(into hasher: inout Hasher) {
        hasher.combine(Array(project.utf8)); hasher.combine(Array(path.utf8))
        hasher.combine(root.map { Array($0.utf8) })
    }
}

/// The request and token are both required: cancellation alone cannot reject
/// an old A result after navigation A -> B -> A.
struct PassiveMarkdownLoadState {
    private(set) var request: PassiveMarkdownRequest?
    private(set) var ticket: UUID?
    private(set) var completed = false

    mutating func begin(_ request: PassiveMarkdownRequest) -> UUID {
        let token = UUID()
        self.request = request; ticket = token; completed = false
        return token
    }
    mutating func finish(_ request: PassiveMarkdownRequest, ticket: UUID,
                         current: PassiveMarkdownRequest, cancelled: Bool) -> Bool {
        guard !cancelled, self.request == request, self.ticket == ticket,
              current == request else { return false }
        completed = true
        return true
    }
    func presents(_ current: PassiveMarkdownRequest) -> Bool {
        completed && request == current
    }
}

/// A passive document surface. No shared Markdown image view, WebView, launch,
/// write, agent command, or chat send is reachable from this view.
@MainActor
struct PassiveMarkdownPane: View {
    typealias Reader = @Sendable (String, String) async throws -> PassiveMarkdownFile.Result
    let project: String
    let relativePath: String
    let resolveRoot: () -> String?
    var read: Reader = { root, path in
        try await Task.detached(priority: .utility) {
            try PassiveMarkdownFile.read(root: root, relativePath: path)
        }.value
    }
    let onClose: () -> Void

    @State private var loadState = PassiveMarkdownLoadState()
    @State private var document = NSAttributedString(string: "")
    @State private var omitted = false
    @State private var unavailable = false
    @State private var showFind = false
    @State private var query = ""
    @State private var selectedMatch = 0
    @State private var findMemo = PaneDocumentFind.Memo()
    @FocusState private var findFocused: Bool
    @State private var reload = UUID()

    private var request: PassiveMarkdownRequest {
        PassiveMarkdownRequest(project: project, path: relativePath, root: resolveRoot())
    }
    private struct LoadKey: Hashable {
        let request: PassiveMarkdownRequest
        let reload: UUID
    }

    var body: some View {
        let current = request
        let ready = loadState.presents(current)
        let hits = findMemo.matches(in: document.string, query: query)
        let index = PaneDocumentFind.step(selectedMatch, by: 0, count: hits.count)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "doc.richtext")
                Text((relativePath as NSString).lastPathComponent)
                    .lineLimit(1).truncationMode(.middle)
                Text("Read-only").font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Find") { openFind() }
                    .disabled(!ready || unavailable)
                    .help("Find in this document (⌘F)")
                Button("Reload") { reload = UUID() }
                Button(action: onClose) { Image(systemName: "xmark") }
                    .accessibilityLabel("Close document")
            }
            .buttonStyle(.borderless)
            .padding(.horizontal, Space.sm).padding(.vertical, 6)
            .themedSurface(.surface, fallback: .bar)
            Divider()
            if showFind && ready && !unavailable {
                HStack(spacing: 8) {
                    TextField("Find in document", text: $query)
                        .textFieldStyle(.roundedBorder).focused($findFocused)
                        .accessibilityIdentifier("markdown.find.query")
                        .onSubmit { selectedMatch = PaneDocumentFind.step(index, by: 1, count: hits.count) }
                    Text(hits.isEmpty ? "No matches" : "\(index + 1) of \(hits.count)")
                        .font(.caption).foregroundStyle(.secondary)
                    Button("Previous") { selectedMatch = PaneDocumentFind.step(index, by: -1, count: hits.count) }
                        .disabled(hits.isEmpty)
                    Button("Next") { selectedMatch = PaneDocumentFind.step(index, by: 1, count: hits.count) }
                        .disabled(hits.isEmpty)
                    Button("Done") { showFind = false; query = "" }
                }
                .padding(Space.sm)
                .onChange(of: query) { _ in selectedMatch = 0 }
                Divider()
            }
            if current.root == nil || (ready && unavailable) {
                Text("Document unavailable. Its original project and a regular in-project Markdown file are required.")
                    .foregroundStyle(.secondary).padding(Space.md)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .accessibilityIdentifier("markdown.unavailable")
            } else if !ready {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                if omitted {
                    Text("Preview shortened to keep reading responsive. Content was omitted; this read-only preview cannot save changes.")
                        .font(.caption).foregroundStyle(.secondary).padding(Space.sm)
                        .accessibilityIdentifier("markdown.truncated")
                }
                PaneTextDocument(text: document,
                                 selection: showFind && !hits.isEmpty ? hits[index] : nil,
                                 identifier: "markdown.document", onFind: openFind)
            }
        }
        .task(id: LoadKey(request: current, reload: reload)) {
            await load(current)
        }
    }

    private func openFind() {
        showFind = true
        DispatchQueue.main.async { findFocused = true }
    }

    private func load(_ requested: PassiveMarkdownRequest) async {
        let ticket = loadState.begin(requested)
        showFind = false; query = ""; selectedMatch = 0
        guard let root = requested.root else {
            if loadState.finish(requested, ticket: ticket, current: request,
                                cancelled: Task.isCancelled) {
                document = NSAttributedString(string: ""); unavailable = true; omitted = false
            }
            return
        }
        do {
            let result = try await read(root, requested.path)
            guard loadState.finish(requested, ticket: ticket, current: request,
                                   cancelled: Task.isCancelled) else { return }
            let projection = PassiveMarkdownDocument.render(result.text)
            document = projection.attributed
            omitted = result.readTruncated || projection.hiddenCharacters > 0
            unavailable = false
        } catch {
            guard loadState.finish(requested, ticket: ticket, current: request,
                                   cancelled: Task.isCancelled) else { return }
            document = NSAttributedString(string: ""); unavailable = true; omitted = false
        }
    }
}
