import SwiftUI

// Project identity prevents an in-flight append or draft crossing pane switches.
struct NotesPaneView: View {
    let project: String
    let model: CommandemModel
    var body: some View {
        NotesPaneContent(project: project, commandemPath: model.commandemPath).id(project)
    }
}

struct NotesPaneContent: View {
    @State private var notes: CommandemNotes
    let commandemPath: String?

    init(project: String, commandemPath: String?) {
        self.commandemPath = commandemPath
        _notes = State(initialValue: CommandemNotes(project: project, commandemPath: commandemPath))
    }
    var body: some View {
        @Bindable var notes = notes
        NotesPaneBody(project: notes.project, entries: notes.notes, draft: $notes.draft,
                      busy: notes.busy, loaded: notes.loaded, error: notes.error,
                      add: { notes.add() }, clear: { notes.clear() },
                      refresh: { Task { await notes.reload() } })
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

    var body: some View {
        VStack(spacing: 0) {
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
                    Text("A private per-project scratchpad — decisions, TODOs, links.")
                        .font(.caption).foregroundStyle(.tertiary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    Text(rendered).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading).padding(12)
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
    }

    // One document, not composed scrolled rows.
    private var rendered: AttributedString {
        var out = AttributedString("")
        for (i, note) in entries.enumerated() {
            if !note.ts.isEmpty {
                var timestamp = AttributedString(note.ts + "  ")
                timestamp.foregroundColor = .secondary
                timestamp.font = .caption.monospaced()
                out += timestamp
            }
            out += AttributedString(note.text)
            if i < entries.count - 1 { out += AttributedString("\n") }
        }
        return out
    }
}
