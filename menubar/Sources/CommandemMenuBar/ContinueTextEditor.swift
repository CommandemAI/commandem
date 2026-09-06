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

    private func key(_ s: Scope) -> String {
        s == .all
            ? CommandemChat.continueTextGlobalKey
            : CommandemChat.continueTextProjectKey(project)
    }
    private func load(_ s: Scope) {
        text = UserDefaults.standard.string(forKey: key(s)) ?? ""
    }
    private func save() {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty {
            UserDefaults.standard.removeObject(forKey: key(scope))
        } else {
            UserDefaults.standard.set(t, forKey: key(scope))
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
            .onChange(of: scope) { load($0) }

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
