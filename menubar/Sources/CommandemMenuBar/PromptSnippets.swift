import Combine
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
        try? saveThrowing(list)
    }

    static func saveThrowing(_ list: [PromptSnippet]) throws {
        let data = try JSONEncoder().encode(list)
        UserDefaults.standard.set(data, forKey: key)
    }
}

/// The comparison is a synchronous MainActor observation, not an interprocess
/// CAS. Re-encoding the same list or changing another preference is harmless.
@MainActor
final class PromptSnippetPersistence: ObservableObject {
    typealias Loader = @MainActor () -> [PromptSnippet]
    typealias Saver = @MainActor ([PromptSnippet]) throws -> Void
    typealias BeforeCommit = @MainActor () async throws -> Void

    private enum StoreError: LocalizedError {
        case changed
        var errorDescription: String? {
            "Snippets changed elsewhere. Your edits are still here. Retry or reload saved snippets."
        }
    }

    @MainActor
    private final class WriterState {
        var acknowledged: [PromptSnippet]
        var isWriting = false
        var changedStore = false
        let load: Loader
        let save: Saver
        let beforeCommit: BeforeCommit?
        init(initial: [PromptSnippet], load: @escaping Loader, save: @escaping Saver,
             beforeCommit: BeforeCommit?) {
            acknowledged = initial; self.load = load; self.save = save; self.beforeCommit = beforeCommit
        }
        func write(_ value: [PromptSnippet]) async throws {
            isWriting = true; changedStore = false
            defer { isWriting = false }
            // Production has no asynchronous step here. The injected gate is
            // for deterministic held-writer controls, before compare+publish.
            if let beforeCommit { try await beforeCommit() }
            guard load() == acknowledged else { changedStore = true; throw StoreError.changed }
            try save(value)
            acknowledged = value
        }
    }

    @Published private(set) var controller: SettingsAutosaveController<[PromptSnippet]>
    private var writerState: WriterState
    private var observation: AnyCancellable?
    private let load: Loader
    private let save: Saver
    private let scheduler: (any SettingsAutosaveScheduling)?
    private let beforeCommit: BeforeCommit?

    init(scheduler: (any SettingsAutosaveScheduling)? = nil,
         load: Loader? = nil, save: Saver? = nil, beforeCommit: BeforeCommit? = nil) {
        let load: Loader = load ?? { PromptSnippetStore.load() }
        let save: Saver = save ?? { try PromptSnippetStore.saveThrowing($0) }
        let initial = load()
        let state = WriterState(initial: initial, load: load, save: save, beforeCommit: beforeCommit)
        self.load = load; self.save = save; self.scheduler = scheduler; self.beforeCommit = beforeCommit
        writerState = state
        controller = SettingsAutosaveController(initialValue: initial, scheduler: scheduler,
            writer: { try await state.write($0) })
        observeController()
    }

    private func observeController() {
        // This subscription is owned by the small snippets editor only. It
        // does not propagate draft changes to the SettingsWindow parent.
        observation = controller.objectWillChange.sink { [weak self] _ in self?.objectWillChange.send() }
    }

    var canReloadSaved: Bool { writerState.changedStore && !writerState.isWriting && !controller.isWriterInFlight }

    func editTitle(id: String, value: String) { edit(id: id) { $0.title = value } }
    func editBody(id: String, value: String) { edit(id: id) { $0.body = value } }
    private func edit(id: String, mutate: (inout PromptSnippet) -> Void) {
        var rows = controller.draft
        guard let index = rows.firstIndex(where: { $0.id == id }) else { return }
        mutate(&rows[index])
        controller.edit(rows, kind: .text)
    }
    func add() {
        var rows = controller.draft
        rows.append(.init(title: "New snippet", body: ""))
        controller.edit(rows, kind: .discrete)
    }
    func delete(id: String) {
        let rows = controller.draft.filter { $0.id != id }
        guard rows != controller.draft else { return }
        controller.edit(rows, kind: .discrete)
    }
    func flush() { controller.flush() }

    @discardableResult
    func reloadSaved() -> Bool {
        guard canReloadSaved else { return false }
        let initial = load()
        // No owned writer is running; cancel old pending/debounced work with
        // a non-publishing operation before retiring this controller identity.
        controller.reset(initial, writer: { _ in })
        let state = WriterState(initial: initial, load: load, save: save, beforeCommit: beforeCommit)
        writerState = state
        controller = SettingsAutosaveController(initialValue: initial, scheduler: scheduler,
            writer: { try await state.write($0) })
        observeController()
        return true
    }
}

// PromptSnippetsSettingsSection -- manage the snippet list (Settings > Chat).
// Text coalesces; explicit Add/Delete remain immediate, without a Save action.
@MainActor
struct PromptSnippetsSettingsSection: View {
    @StateObject private var persistence: PromptSnippetPersistence
    @FocusState private var focused: String?
    #if DEBUG
    private var testDriverAttachment: AppTestDriverSnippetAttachment? = nil
    #endif

    init(persistence: PromptSnippetPersistence? = nil) {
        _persistence = StateObject(wrappedValue: persistence ?? PromptSnippetPersistence())
    }

    #if DEBUG
    init(persistence: PromptSnippetPersistence, testDriverAttachment: AppTestDriverSnippetAttachment) {
        _persistence = StateObject(wrappedValue: persistence)
        self.testDriverAttachment = testDriverAttachment
    }
    #endif

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Reusable prompt fragments -- insert them into the chat composer from the / menu (\"Prompt snippets\"). {project} is filled at insert; you edit before sending.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            ForEach(persistence.controller.draft) { snippet in
                VStack(alignment: .leading, spacing: 3) {
                    HStack {
                        TextField("Title", text: titleBinding(snippet))
                            .textFieldStyle(.roundedBorder)
                            .focused($focused, equals: snippet.id + ":title")
                            .onSubmit { persistence.flush() }
                        Button { persistence.delete(id: snippet.id) } label: {
                            Image(systemName: "trash").foregroundStyle(.red)
                        }
                        .buttonStyle(.borderless).help("Delete snippet")
                    }
                    TextEditor(text: bodyBinding(snippet))
                        .focused($focused, equals: snippet.id + ":body")
                        .frame(height: 40).font(.system(.caption, design: .monospaced))
                        .overlay(RoundedRectangle(cornerRadius: 4).stroke(Color.secondary.opacity(0.2)))
                }
            }
            Button { persistence.add() } label: { Label("Add snippet", systemImage: "plus") }
            SettingsAutosaveStatus(controller: persistence.controller)
            if persistence.canReloadSaved {
                Button("Reload saved (discard edits)") { persistence.reloadSaved() }
                    .buttonStyle(.link)
            }
        }
        #if DEBUG
        .background {
            if let testDriverAttachment {
                AppTestDriverSnippetMount(persistence: persistence, attachment: testDriverAttachment)
                    .frame(width: 0, height: 0)
            }
        }
        #endif
        .onChange(of: focused) { old, new in
            if old != nil && old != new { persistence.flush() }
        }
        .onDisappear { persistence.flush() }
    }

    private func titleBinding(_ snippet: PromptSnippet) -> Binding<String> {
        Binding(get: { persistence.controller.draft.first(where: { $0.id == snippet.id })?.title ?? snippet.title },
                set: { persistence.editTitle(id: snippet.id, value: $0) })
    }
    private func bodyBinding(_ snippet: PromptSnippet) -> Binding<String> {
        Binding(get: { persistence.controller.draft.first(where: { $0.id == snippet.id })?.body ?? snippet.body },
                set: { persistence.editBody(id: snippet.id, value: $0) })
    }
}
