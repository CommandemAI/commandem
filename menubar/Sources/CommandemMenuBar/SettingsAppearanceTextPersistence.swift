import Foundation
import SwiftUI

/// A stable, deliberately unobserved owner. Only the narrow controls below
/// subscribe to each draft, never the whole Settings form.
@MainActor
final class SettingsAppearanceTextPersistence {
    typealias Writer = @MainActor (String, String) async throws -> Void
    typealias Remover = @MainActor (String) async throws -> Void
    static let rowTemplateKey = "commandem.rowTemplate"
    static let globallyResetKeys: Set<String> = [ChatAppearancePrefs.thinkingIconKey, rowTemplateKey]

    let icon: SettingsAutosaveController<String>
    let thinkingWords: SettingsAutosaveController<String>
    let replyingLabel: SettingsAutosaveController<String>
    let rowTemplate: SettingsAutosaveController<String>
    private let defaults: UserDefaults
    private let remove: Remover

    init(defaults supplied: UserDefaults? = nil,
         scheduler: (any SettingsAutosaveScheduling)? = nil,
         writer: Writer? = nil, remover: Remover? = nil) {
        let defaults = supplied ?? TestPrefsOverride.defaults
        self.defaults = defaults
        let write: Writer = writer ?? { key, value in defaults.set(value, forKey: key) }
        let remove: Remover = remover ?? { key in defaults.removeObject(forKey: key) }
        self.remove = remove
        func make(_ key: String, fallback: String) -> SettingsAutosaveController<String> {
            SettingsAutosaveController(initialValue: defaults.string(forKey: key) ?? fallback,
                scheduler: scheduler, writer: { value in try await write(key, value) })
        }
        icon = make(ChatAppearancePrefs.thinkingIconKey, fallback: "")
        thinkingWords = make(CustomMessages.thinkingWordsKey, fallback: "")
        replyingLabel = make(CustomMessages.replyingLabelKey, fallback: "")
        rowTemplate = make(Self.rowTemplateKey, fallback: "{action}")
    }

    func flush() {
        icon.flush(); thinkingWords.flush(); replyingLabel.flush(); rowTemplate.flush()
    }

    /// Keep resettableKeys membership unchanged. The caller skips these two
    /// keys in its bulk clear; deletion is serialized after any owned write.
    func resetGlobal() {
        let remove = self.remove
        icon.reset("", writer: { _ in try await remove(ChatAppearancePrefs.thinkingIconKey) })
        rowTemplate.reset("{action}", writer: { _ in try await remove(Self.rowTemplateKey) })
    }

    func apply(_ preset: ChatStylePreset) {
        preset.apply(to: defaults)
        // The explicit preset replaces pending custom icon text. If an older
        // write was held, this correction runs after it in the same queue.
        icon.reset(preset.values.thinkingIcon)
    }
}

@MainActor
struct SettingsChatStyleDraftControls: View {
    @ObservedObject var icon: SettingsAutosaveController<String>
    let persistedValues: ChatStylePreset.Values
    let apply: @MainActor (ChatStylePreset) -> Void

    private var current: ChatStylePreset? {
        var values = persistedValues
        values.thinkingIcon = icon.draft
        return ChatStylePreset.matching(values)
    }

    var body: some View {
        ChatStylePresetControls(current: current, onApply: apply)
    }
}

@MainActor
struct SettingsThinkingIconControl: View {
    @ObservedObject var controller: SettingsAutosaveController<String>
    @FocusState private var focused: Bool

    private var text: Binding<String> {
        Binding(get: { controller.draft }, set: { controller.edit($0, kind: .text) })
    }

    func selectIcon(_ value: String) {
        controller.edit(value, kind: .discrete)
        // An explicit click on the same value as an uncommitted text draft
        // is still an immediate action, rather than another400ms wait.
        controller.flush()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Thinking icon")
                Spacer()
                ForEach(ChatAppearancePrefs.thinkingIcons, id: \.self) { icon in
                    Button { selectIcon(icon) } label: {
                        Group {
                            if icon.isEmpty {
                                ProgressView().controlSize(.small).frame(width: 18, height: 18)
                            } else {
                                Text(icon).font(.system(size: 14)).frame(width: 18, height: 18)
                            }
                        }
                        .padding(4)
                        .background(RoundedRectangle(cornerRadius: Radius.sm)
                            .fill(controller.draft == icon ? Color.accentColor.opacity(0.25) : Color.clear))
                    }
                    .buttonStyle(.plain)
                    .help(icon.isEmpty ? "System spinner" : icon)
                }
            }
            HStack {
                Text("Custom icon").foregroundStyle(.secondary)
                Spacer()
                TextField("emoji", text: text)
                    .textFieldStyle(.roundedBorder).frame(width: 96)
                    .focused($focused)
                    .onSubmit { controller.flush() }
                    .help("Any emoji or short text; empty = the system spinner")
            }
            SettingsAutosaveStatus(controller: controller)
        }
        .onChange(of: focused) { if !$0 { controller.flush() } }
        .onDisappear { controller.flush() }
    }
}

@MainActor
struct SettingsThinkingWordsControl: View {
    @ObservedObject var controller: SettingsAutosaveController<String>
    @FocusState private var focused: Bool
    private var text: Binding<String> {
        Binding(get: { controller.draft }, set: { controller.edit($0, kind: .text) })
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("\"Thinking\" words")
                Spacer()
                Button("Reset") { controller.reset("") }
                    .buttonStyle(.link).font(.caption)
                    .disabled(controller.draft.isEmpty)
            }
            TextEditor(text: text)
                .font(.system(.callout, design: .monospaced)).frame(height: 68)
                .focused($focused)
                .overlay(RoundedRectangle(cornerRadius: Radius.sm).strokeBorder(.secondary.opacity(0.25)))
            Text("The rotating status words shown while an agent replies (e.g. \"cerebrating…\"). One per line or comma-separated. Blank uses the built-in set.")
                .font(.caption).foregroundStyle(.secondary)
            SettingsAutosaveStatus(controller: controller)
        }
        .onChange(of: focused) { if !$0 { controller.flush() } }
        .onDisappear { controller.flush() }
    }
}

@MainActor
struct SettingsReplyingLabelControl: View {
    @ObservedObject var controller: SettingsAutosaveController<String>
    @FocusState private var focused: Bool
    private var text: Binding<String> {
        Binding(get: { controller.draft }, set: { controller.edit($0, kind: .text) })
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                TextField(CustomMessages.defaultReplyingLabel(), text: text)
                    .focused($focused).onSubmit { controller.flush() }
                Button("Reset") { controller.reset("") }
                    .buttonStyle(.link).font(.caption).disabled(controller.draft.isEmpty)
            }
            Text("The idle label under the composer. Blank uses \"\(CustomMessages.defaultReplyingLabel())\".")
                .font(.caption).foregroundStyle(.secondary)
            SettingsAutosaveStatus(controller: controller)
        }
        .onChange(of: focused) { if !$0 { controller.flush() } }
        .onDisappear { controller.flush() }
    }
}

@MainActor
struct SettingsRowTemplateControl: View {
    @ObservedObject var controller: SettingsAutosaveController<String>
    @FocusState private var focused: Bool
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            TextField("Sidebar row text",
                text: Binding(get: { controller.draft }, set: { controller.edit($0, kind: .text) }))
                .textFieldStyle(.roundedBorder).focused($focused)
                .onSubmit { controller.flush() }
                .help("Placeholders: {name} {branch} {ahead} {behind} {dirty} {stall} {action} {ago} {tags}")
            Text("What each project row in the sidebar shows. Hover the field to see the placeholders you can use.")
                .font(.caption).foregroundStyle(.secondary)
            SettingsAutosaveStatus(controller: controller)
        }
        .onChange(of: focused) { if !$0 { controller.flush() } }
        .onDisappear { controller.flush() }
    }
}
