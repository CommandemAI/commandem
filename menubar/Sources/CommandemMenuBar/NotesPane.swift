import SwiftUI

// NotesPaneView: the per-project scratchpad (phase 287), surfacing the existing
// `commandem notes` verb in the app. Shell-the-CLI, no business logic Swift-side:
// it reads `notes <project> --json`, appends via `notes <project> "text"`, and
// clears via `notes <project> --clear`. The notes list renders as ONE Text over
// an AttributedString (a document, not composed rows -- the scroll doctrine), so
// a long scratchpad never becomes a row-stack wedge.
struct NotesPaneView: View {
    let project: String
    let model: CommandemModel

    struct Note: Decodable, Equatable { let ts: String; let text: String }

    @State private var notes: [Note] = []
    @State private var draft = ""
    @State private var busy = false
    @State private var loaded = false

    var body: some View {
        VStack(spacing: 0) {
            if notes.isEmpty && loaded {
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
                    Text(rendered)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
            }
            Divider()
            HStack(spacing: 8) {
                TextField("Add a private note…", text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...4)
                    .onSubmit(add)
                Button("Add", action: add)
                    .disabled(busy || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                if !notes.isEmpty {
                    Button(role: .destructive) { clear() } label: { Image(systemName: "trash") }
                        .disabled(busy)
                }
            }
            .padding(10)
            .themedSurface(.surface, fallback: .bar)
        }
        .task(id: project) { await reload() }
    }

    // rendered builds the document: each note as "date — text", the timestamp
    // dimmed. One Text over an AttributedString = a single CoreText pass.
    private var rendered: AttributedString {
        var out = AttributedString("")
        for (i, n) in notes.enumerated() {
            if !n.ts.isEmpty {
                var ts = AttributedString(n.ts + "  ")
                ts.foregroundColor = .secondary
                ts.font = .caption.monospaced()
                out += ts
            }
            out += AttributedString(n.text)
            if i < notes.count - 1 { out += AttributedString("\n") }
        }
        return out
    }

    private func add() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        draft = ""
        Task {
            busy = true
            _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["notes", project, text])
            await reload()
            busy = false
        }
    }

    private func clear() {
        Task {
            busy = true
            _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["notes", project, "--clear"])
            await reload()
            busy = false
        }
    }

    private func reload() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["notes", project, "--json"])
        if r.ok, let data = r.output.data(using: .utf8) {
            struct Envelope: Decodable { let notes: [Note]? }
            if let env = try? JSONDecoder().decode(Envelope.self, from: data) {
                notes = env.notes ?? []
            }
        }
        loaded = true
    }
}
