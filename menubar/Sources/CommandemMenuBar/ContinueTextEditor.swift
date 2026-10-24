import SwiftUI

// The public value carries no pending writer. A target change replaces its
// keyed owner, so an old close flush retains its original project/store while
// the new editor loads the new target. No external conflict/CAS is implied.
@MainActor
struct ContinueTextEditor: View {
    let chat: CommandemChat
    let project: String
    private let defaults: UserDefaults

    init(chat: CommandemChat, project: String, defaults: UserDefaults = .standard) {
        self.chat = chat
        self.project = project
        self.defaults = defaults
    }

    enum Scope: String, CaseIterable, Identifiable {
        case chat, all
        var id: String { rawValue }
        var label: String { self == .chat ? "This chat" : "All chats" }
    }
    fileprivate static func key(_ scope: Scope, project: String) -> String {
        scope == .all ? CommandemChat.continueTextGlobalKey : CommandemChat.continueTextProjectKey(project)
    }

    // Preserve the existing pure scoped/trimmed/removal semantics. A scope not
    // touched by this editor is absent and is never written by a normal save.
    nonisolated static func resolvedWrites(drafts: [Scope: String]) -> [Scope: String?] {
        var out: [Scope: String?] = [:]
        for (s, d) in drafts {
            let t = d.trimmingCharacters(in: .whitespacesAndNewlines)
            out[s] = t.isEmpty ? String?.none : t
        }
        return out
    }

    var body: some View {
        ContinueTextEditorContents(chat: chat, project: project, defaults: defaults)
            .id(ContinueTextEditorIdentity(project: project, defaults: ObjectIdentifier(defaults)))
    }
}

private struct ContinueTextEditorIdentity: Hashable {
    let project: String
    let defaults: ObjectIdentifier
}

// Actual text edits persist after400ms quiet; scope/blur/close flushes pending
// changes. This owner lives exactly as long as its project/defaults identity.
@MainActor
private struct ContinueTextEditorContents: View {
    typealias Scope = ContinueTextEditor.Scope
    let chat: CommandemChat
    let project: String
    private let defaults: UserDefaults
    @Environment(\.dismiss) private var dismiss
    @State private var scopeWriter: ContinueTextScopeWriter
    @StateObject private var autosave: SettingsAutosaveController<[Scope: String]>
    @State private var scope: Scope = .chat
    @State private var text: String = ""
    @FocusState private var editorFocused: Bool

    init(chat: CommandemChat, project: String, defaults: UserDefaults = .standard) {
        self.chat = chat
        self.project = project
        self.defaults = defaults
        let writer = ContinueTextScopeWriter(project: project, defaults: defaults)
        _scopeWriter = State(initialValue: writer)
        _autosave = StateObject(wrappedValue: SettingsAutosaveController(
            initialValue: [:], writer: { values in
                writer.write(values)
            }))
    }

    private func load(_ scope: Scope) {
        text = autosave.draft[scope] ?? defaults.string(forKey: ContinueTextEditor.key(scope, project: project)) ?? ""
    }

    private func edit(_ value: String) {
        text = value
        var values = autosave.draft
        values[scope] = value
        autosave.edit(values, kind: .text)
    }

    private func resetCurrentScope() {
        text = ""
        var values = autosave.draft
        values[scope] = ""
        let writer = scopeWriter
        let resetScope = scope
        // The override preserves deletion intent and forces it even when the
        // logical dictionary equals the last acknowledged value. It is ordered
        // behind any owned older write, never a racing direct removeObject.
        autosave.reset(values, writer: { values in
            writer.write(values, resetting: resetScope)
        })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Auto-continue message").font(.headline)
            Text("What the chat sends itself on each auto-continue turn. Leave empty to use the automatic prompt, which carries your goal plus a next-step directive.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            Picker("Scope", selection: $scope) {
                ForEach(Scope.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .onChange(of: scope) { _, new in
                autosave.flush()
                load(new)
            }

            TextEditor(text: Binding(get: { text }, set: { edit($0) }))
                .font(.body.monospaced())
                .focused($editorFocused)
                .frame(minWidth: 440, minHeight: 150)
                .overlay(RoundedRectangle(cornerRadius: 6)
                    .stroke(Color.secondary.opacity(0.3)))
                .onChange(of: editorFocused) { old, new in
                    if old && !new { autosave.flush() }
                }

            Text(scope == .chat
                 ? "Applies to \(project) only, overriding the All-chats default."
                 : "Applies to every chat that has no per-chat override.")
                .font(.caption2).foregroundStyle(.secondary)

            HStack {
                Button("Reset to automatic") { resetCurrentScope() }
                SettingsAutosaveStatus(controller: autosave)
                Spacer()
                Button("Done") { autosave.flush(); dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 520)
        .onAppear { load(scope) }
        .onDisappear { autosave.flush() }
    }
}
// This editor owns raw draft revisions, not every future value of a key. After
// accepting one scope, another scope's save/reset must not replay that old value
// over a later external edit. The same retained writer serves normal and Reset
// operations, which the autosave controller orders one at a time.
@MainActor
final class ContinueTextScopeWriter {
    private let project: String
    private let defaults: UserDefaults
    private var lastAcceptedRaw: [ContinueTextEditor.Scope: String] = [:]

    init(project: String, defaults: UserDefaults) {
        self.project = project
        self.defaults = defaults
    }

    func write(_ values: [ContinueTextEditor.Scope: String],
               resetting scope: ContinueTextEditor.Scope? = nil) {
        var changed = values.filter { lastAcceptedRaw[$0.key] != $0.value }
        if let scope { changed[scope] = "" } // Deletion intent is always applied.
        for (scope, value) in ContinueTextEditor.resolvedWrites(drafts: changed) {
            let key = ContinueTextEditor.key(scope, project: project)
            if let value { defaults.set(value, forKey: key) }
            else { defaults.removeObject(forKey: key) }
            lastAcceptedRaw[scope] = changed[scope]
        }
        // UserDefaults accepts the API call; this does not promise disk fsync or
        // detect concurrent external changes to a scope actively edited here.
    }
}
