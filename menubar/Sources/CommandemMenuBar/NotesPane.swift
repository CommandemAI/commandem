import AppKit
import SwiftUI

// Project identity prevents an in-flight append or draft crossing pane switches.
struct NotesPaneView: View {
    let project: String
    let model: CommandemModel
    var findPaneKey: String? = nil
    var body: some View {
        NotesPaneContent(project: project, commandemPath: model.commandemPath, findPaneKey: findPaneKey).id(project)
    }
}

struct NotesPaneContent: View {
    @State private var notes: CommandemNotes
    let commandemPath: String?
    let findPaneKey: String?
    private let readerProject: String
    private let readerRunner: LocalCommentSyncRunner?
    private let readerPrivacy: (@MainActor () -> PrivacyMode)?

    init(project: String, commandemPath: String?, findPaneKey: String? = nil,
         scratchpadRunner: NotesCommandRunner? = nil,
         readerRunner: LocalCommentSyncRunner? = nil,
         readerPrivacy: (@MainActor () -> PrivacyMode)? = nil) {
        self.commandemPath = commandemPath
        self.findPaneKey = findPaneKey
        readerProject = project
        self.readerRunner = readerRunner
        self.readerPrivacy = readerPrivacy
        _notes = State(initialValue: CommandemNotes(project: project, commandemPath: commandemPath,
                                                   runner: scratchpadRunner))
    }
    var body: some View {
        @Bindable var notes = notes
        VStack(spacing: 0) {
            // Reader identity follows the current input, independently of retained
            // scratchpad state and Swift's canonically equivalent String identity.
            NativeNoteReaderLauncher(project: readerProject, commandemPath: commandemPath,
                                     runner: readerRunner, privacy: readerPrivacy)
                .id(Data(readerProject.utf8))
            Divider()
            NotesPaneBody(project: notes.project, entries: notes.notes, draft: $notes.draft,
                          busy: notes.busy, loaded: notes.loaded, error: notes.error,
                          add: { notes.add() }, clear: { notes.clear() },
                          refresh: { Task { await notes.reload() } }, findPaneKey: findPaneKey)
        }
            .task { await notes.reload() }
            .onChange(of: commandemPath) { _, path in
                notes.updateCommandemPath(path)
                Task { await notes.reload() }
            }
    }
}

/// Value-only presentation allows failure pixels without processes or fake stores.
struct NotesPaneBody: View {
    let project: String
    let entries: [CommandemNotes.Note]
    @Binding var draft: String
    let busy: Bool
    let loaded: Bool
    let error: String?
    let add: () -> Void
    let clear: () -> Void
    let refresh: () -> Void
    var findPaneKey: String? = nil
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0
    @State private var findIndex = 0
    @State private var findMemo = PaneDocumentFind.Memo()

    var body: some View {
        let document = Self.document(entries)
        let matches = findMemo.matches(in: document.string, query: findQuery)
        let index = matches.isEmpty ? 0 : min(max(0, findIndex), matches.count - 1)
        let match = matches.isEmpty ? nil : matches[index]
        let window = PaneDocumentFind.window(in: document.string, around: match)
        let localSelection = match.map { hit -> NSRange in
            let intersection = NSIntersectionRange(window, hit)
            return NSRange(location: intersection.location - window.location, length: intersection.length)
        }
        VStack(spacing: 0) {
            if showsFind {
                PaneFilterBar(placeholder: "Find loaded notes…", query: $findQuery,
                              request: findRequest, closeLabel: "Close find",
                              onSubmit: { findIndex = PaneDocumentFind.step(index, by: 1, count: matches.count) }) {
                    showsFind = false; findIndex = 0
                }
                HStack {
                    Text(matches.isEmpty ? "0 matches in loaded notes"
                         : "\(index + 1) of \(matches.count) matches in loaded notes")
                        .font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    Button("Previous match") { findIndex = PaneDocumentFind.step(index, by: -1, count: matches.count) }
                        .accessibilityIdentifier("notes.find.previous")
                        .disabled(matches.isEmpty)
                    Button("Next match") { findIndex = PaneDocumentFind.step(index, by: 1, count: matches.count) }
                        .accessibilityIdentifier("notes.find.next")
                        .disabled(matches.isEmpty)
                }.padding(.horizontal, 8).padding(.bottom, 6)
                Divider()
            }
            if entries.isEmpty && !loaded {
                VStack(spacing: 8) {
                    if busy { ProgressView("Loading private notes…") }
                    Text(error == nil ? "Private notes have not loaded yet."
                         : "Private notes are unavailable. This is not an empty scratchpad.")
                        .font(.caption).foregroundStyle(.secondary)
                        .accessibilityIdentifier("notes.not-loaded")
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if entries.isEmpty && loaded {
                VStack(spacing: 8) {
                    Image(systemName: ConversationLanguage.privateNotesIcon)
                        .font(.largeTitle).foregroundStyle(.secondary)
                    Text("No private notes for \(project) yet.").foregroundStyle(.secondary)
                    Text("A private per-project scratchpad for decisions, TODOs, links.")
                        .font(.caption).foregroundStyle(.tertiary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                VStack(spacing: 0) {
                    if window.length < document.length {
                        HStack {
                            Text("Excerpt shown. Find searches all loaded notes.")
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            Button("Copy all loaded notes") { copy(document.string) }.font(.caption)
                        }.padding(8)
                    }
                    PaneTextDocument(text: document.attributedSubstring(from: window), selection: localSelection,
                                     identifier: "notes.find.document")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .contextMenu { Button("Copy all loaded notes") { copy(document.string) } }
                }
            }
            if let error {
                VStack(alignment: .leading, spacing: 6) {
                    Text(error).font(.caption).foregroundStyle(.red)
                        .accessibilityIdentifier("notes.error")
                    Button("Refresh notes", action: refresh)
                        .font(.caption).disabled(busy)
                        .accessibilityLabel("Retry reading private notes; no note is posted or cleared")
                }
                .frame(maxWidth: .infinity, alignment: .leading).padding(10)
            }
            Divider()
            HStack(spacing: 8) {
                TextField("Add a private note…", text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder).lineLimit(1...4)
                    .onSubmit(add)
                Button("Add", action: add)
                    .disabled(busy || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                if !entries.isEmpty {
                    Button(role: .destructive, action: clear) { Image(systemName: "trash") }
                        .disabled(busy)
                        .accessibilityLabel("Clear private notes for \(project)")
                }
            }
            .padding(10).themedSurface(.surface, fallback: .bar)
        }
        .onPaneFind(paneKey: findPaneKey, tab: .notes) { showsFind = true; findRequest &+= 1 }
        .onChange(of: findQuery) { findIndex = 0 }
    }

    private func copy(_ text: String) {
        NSPasteboard.general.clearContents(); NSPasteboard.general.setString(text, forType: .string)
    }

    // Search covers loaded text; only the TextKit window is bounded.
    static func document(_ entries: [CommandemNotes.Note]) -> NSAttributedString {
        let out = NSMutableAttributedString(string: "")
        for (i, note) in entries.enumerated() {
            if !note.ts.isEmpty {
                out.append(NSAttributedString(string: note.ts + "  ", attributes: [
                    .foregroundColor: NSColor.secondaryLabelColor,
                    .font: NSFont.monospacedSystemFont(ofSize: NSFont.smallSystemFontSize, weight: .regular)]))
            }
            out.append(NSAttributedString(string: note.text, attributes: [
                .foregroundColor: NSColor.labelColor,
                .font: NSFont.systemFont(ofSize: NSFont.systemFontSize)]))
            if i < entries.count - 1 { out.append(NSAttributedString(string: "\n")) }
        }
        return out
    }
}
