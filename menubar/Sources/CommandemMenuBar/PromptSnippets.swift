import Foundation
import SwiftUI

// PromptSnippet -- a reusable prompt fragment the user inserts into the chat
// composer (the prompt-era equivalent of VS Code snippets). Unlike a recipe (a
// full template DISPATCHED as a run) or a slash command (SENT to claude), a
// snippet INSERTS text into the draft for the user to edit before sending.
// `{project}` is filled at insert time; the rest is verbatim.
struct PromptSnippet: Codable, Identifiable, Equatable {
    var id: String = UUID().uuidString
    var title: String          // menu label
    var body: String           // the fragment; may contain {project}

    func rendered(project: String) -> String {
        body.replacingOccurrences(of: "{project}", with: project)
    }
}

// PromptSnippetStore persists the user's snippets (user-level, one list). Kept
// dead simple: a JSON array under one UserDefaults key, hand-seedable, edited
// via the Settings > Chat > Prompt snippets section.
enum PromptSnippetStore {
    static let key = "commandem.promptSnippets"

    static let defaults: [PromptSnippet] = [
        .init(title: "Explain the diff", body: "Explain the current uncommitted diff at a high level -- what changed and why."),
        .init(title: "Review like fable", body: "Review this critically like the fable auditor: grade every claim by evidence, and flag anything asserted but unverified."),
        .init(title: "Finish + verify", body: "Finish this, then verify it: run the build and tests locally and report the actual output, not an assumption."),
        .init(title: "Update the roadmap", body: "Update the {project} roadmap for the work just done: mark finished missions done and flip the current one to now."),
    ]

    static func load() -> [PromptSnippet] {
        guard let data = UserDefaults.standard.data(forKey: key),
              let list = try? JSONDecoder().decode([PromptSnippet].self, from: data)
        else { return defaults }
        return list
    }

    static func save(_ list: [PromptSnippet]) {
        if let data = try? JSONEncoder().encode(list) {
            UserDefaults.standard.set(data, forKey: key)
        }
    }
}

// PromptSnippetsSettingsSection -- manage the snippet list (Settings > Chat).
// Saves on any edit; the composer / menu reads the store fresh each open.
struct PromptSnippetsSettingsSection: View {
    @State private var snippets: [PromptSnippet] = PromptSnippetStore.load()

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Reusable prompt fragments -- insert them into the chat composer from the / menu (\"Prompt snippets\"). {project} is filled at insert; you edit before sending.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            ForEach($snippets) { $s in
                VStack(alignment: .leading, spacing: 3) {
                    HStack {
                        TextField("Title", text: $s.title).textFieldStyle(.roundedBorder)
                        Button {
                            snippets.removeAll { $0.id == s.id }
                        } label: { Image(systemName: "trash").foregroundStyle(.red) }
                        .buttonStyle(.borderless).help("Delete snippet")
                    }
                    TextEditor(text: $s.body)
                        .frame(height: 40).font(.system(.caption, design: .monospaced))
                        .overlay(RoundedRectangle(cornerRadius: 4).stroke(Color.secondary.opacity(0.2)))
                }
            }
            Button { snippets.append(.init(title: "New snippet", body: "")) } label: {
                Label("Add snippet", systemImage: "plus")
            }
        }
        .onChange(of: snippets) { PromptSnippetStore.save(snippets) }
    }
}
