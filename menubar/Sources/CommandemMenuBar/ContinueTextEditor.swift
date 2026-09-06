import SwiftUI

// Editor for the auto-continue "continue text" -- the message the chat sends
// itself on each auto-continue turn. Scoped: "This chat" (a per-project
// override) or "All chats" (the global default). Empty falls through to the
// composed ContinuationPrompt (the standing goal + a tail-classified next-step
// directive). Presented by the chat pane when the auto-continue button's menu
// sets chat.showContinueEditor.
struct ContinueTextEditor: View {
    let chat: CommandemChat
    let project: String
    @Environment(\.dismiss) private var dismiss

    enum Scope: String, CaseIterable, Identifiable {
        case chat, all
        var id: String { rawValue }
        var label: String { self == .chat ? "This chat" : "All chats" }
    }
    @State private var scope: Scope = .chat
    @State private var text: String = ""
    // Unsaved typing, PER SCOPE. Switching This chat <-> All chats used to
    // reload straight from UserDefaults, silently discarding whatever was typed
    // on the tab being left (owner report 2026-09-06: "why does it lose your
    // text if you switch between the windows"). The switch now STASHES the
    // visible text here and restores it on the way back; Save commits every
    // scope the user actually touched, so editing both tabs then saving once
    // loses nothing.
    @State private var drafts: [Scope: String] = [:]

    private func key(_ s: Scope) -> String {
        s == .all
            ? CommandemChat.continueTextGlobalKey
            : CommandemChat.continueTextProjectKey(project)
    }
    private func load(_ s: Scope) {
        text = drafts[s] ?? UserDefaults.standard.string(forKey: key(s)) ?? ""
    }
    // resolvedWrites: the pure save semantics, extracted so the no-text-loss
    // contract is unit-testable (ContinueTextEditorTests). nil value = remove
    // the key (empty text falls back to the composed automatic prompt); a
    // scope with no draft was never visited and is left untouched.
    static func resolvedWrites(drafts: [Scope: String]) -> [Scope: String?] {
        var out: [Scope: String?] = [:]
        for (s, d) in drafts {
            let t = d.trimmingCharacters(in: .whitespacesAndNewlines)
            out[s] = t.isEmpty ? String?.none : t
        }
        return out
    }
    private func save() {
        drafts[scope] = text
        for (s, v) in Self.resolvedWrites(drafts: drafts) {
            if let t = v {
                UserDefaults.standard.set(t, forKey: key(s))
            } else {
                UserDefaults.standard.removeObject(forKey: key(s))
            }
        }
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
            .onChange(of: scope) { old, new in
                drafts[old] = text   // stash, never discard (the reported bug)
                load(new)
            }

            TextEditor(text: $text)
                .font(.body.monospaced())
                .frame(minWidth: 440, minHeight: 150)
                .overlay(RoundedRectangle(cornerRadius: 6)
                    .stroke(Color.secondary.opacity(0.3)))

            Text(scope == .chat
                 ? "Applies to \(project) only, overriding the All-chats default."
                 : "Applies to every chat that has no per-chat override.")
                .font(.caption2).foregroundStyle(.secondary)

            HStack {
                Button("Reset to automatic") {
                    UserDefaults.standard.removeObject(forKey: key(scope))
                    text = ""
                    drafts[scope] = ""
                }
                Spacer()
                Button("Cancel") { dismiss() }
                Button("Save") { save(); dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 520)
        .onAppear { load(scope) }
    }
}
