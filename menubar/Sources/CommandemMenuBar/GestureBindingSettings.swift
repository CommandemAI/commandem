import AppKit
import GestureContract
import SwiftUI

/// Reviews and explicitly edits local configuration files. This surface does
/// not install bindings, infer action eligibility, or enable gesture capture.
@MainActor
struct GestureBindingSettings: View {
    @ObservedObject var model: GestureBindingSettingsModel
    @State private var pendingDiscard: PendingDiscard?
    @State private var showDiscard = false

    private enum PendingDiscard {
        case load, reload, importFile(URL)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(GestureBindingSettingsModel.captureLimitation)
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Text(model.statusText)
                .font(.caption).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("gesture-bindings-status")
            if let protection = model.protectionText {
                Text(protection).font(.caption).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if model.isDirty {
                Label("Pending edits (not saved)", systemImage: "pencil.circle")
                    .font(.caption).foregroundStyle(.secondary)
            }

            ViewThatFits(in: .horizontal) {
                HStack { fileControls }
                VStack(alignment: .leading, spacing: 6) { fileControls }
            }
            ViewThatFits(in: .horizontal) {
                HStack { editingControls }
                VStack(alignment: .leading, spacing: 6) { editingControls }
            }
            NativeGestureSaveButton(isEnabled: model.canSave) { _ = model.save() }
                // SwiftUI also drives the native control through its environment.
                .disabled(!model.canSave)
                .frame(width: 72, height: 26)
            Text("Load for editing may create private storage or archive an invalid owned file. Import and inspection leave the selected source untouched.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            if model.rows.isEmpty {
                Text("No binding entries to display.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ForEach(model.rows) { row in
                    bindingRow(row)
                }
            }
        }
        .task { model.inspectIfNeeded() }
        .confirmationDialog("Discard pending edits?", isPresented: $showDiscard,
                            titleVisibility: .visible) {
            Button("Discard edits", role: .destructive) { discardAndContinue() }
            Button("Keep edits", role: .cancel) { pendingDiscard = nil }
        } message: {
            Text("The pending document will be replaced. Saved files and recovery archives remain on disk.")
        }
    }

    @ViewBuilder
    private var fileControls: some View {
        Button("Import file…") { chooseImport() }
            .accessibilityIdentifier("gesture-bindings-import")
        Button("Export copy…") { chooseExport() }
            .disabled(!model.canExport)
        Button("Reload") { request(.reload) }
            .accessibilityIdentifier("gesture-bindings-reload")
    }

    @ViewBuilder
    private var editingControls: some View {
        Button("Load for editing") { request(.load) }
            .accessibilityIdentifier("gesture-bindings-load")
        Button("Create empty") { _ = model.create() }
            .disabled(!model.canCreate)
        Button("Prepare recovery") { _ = model.recover() }
            .disabled(!model.canRecover)
    }

    private func bindingRow(_ row: GestureBindingSettingsModel.Row) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(row.layer == .defaults ? "Default" : "Override")
                    .font(.caption).foregroundStyle(.secondary)
                if row.disabled == true {
                    Text("Disabled").font(.caption).foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
            }
            if let input = row.input {
                Text(Self.inputLabel(input)).font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
            } else {
                Text("Unrecognized input (retained for inspection)")
                    .font(.callout).fixedSize(horizontal: false, vertical: true)
            }
            if let action = row.action {
                Text("\(action.family.rawValue): \(action.id)")
                    .font(.caption.monospaced()).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                if let hint = Self.shortcutHint(for: action) {
                    Text("Shortcut: \(hint)")
                        .font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if row.inertReason != nil {
                Text("Unrecognized metadata is preserved; this entry cannot be edited.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let input = row.input {
                HStack {
                    Button("Disable") { _ = model.disable(input) }
                        .disabled(!model.canEdit || row.disabled == true)
                    if row.layer == .overrides {
                        Button("Reset override") { _ = model.resetOverride(for: input) }
                            .disabled(!model.canEdit)
                    }
                }.controlSize(.small)
            }
        }
        .padding(.vertical, 4)
    }

    /// Dispatches on the ActionRef family to the matching keyboard registry
    /// (KBCommandAction vs the sidebar's KBAction); nil for a family with no
    /// keyboard-shortcut analog (mobileRootDestination).
    private static func shortcutHint(for action: ActionRef) -> String? {
        switch action.family {
        case .keyboardCommand: return KBShortcutHint.display(forCommandID: action.id)
        case .keyboardAction: return KBShortcutHint.display(forActionID: action.id)
        case .mobileRootDestination: return nil
        }
    }

    private static func inputLabel(_ input: GestureInput) -> String {
        let pattern: String
        switch input.pattern {
        case .stroke(let stroke): pattern = stroke.directions.map(\.rawValue).joined(separator: " → ")
        case .button(let button): pattern = "\(button.rawValue) button"
        case .tap(let tap): pattern = "\(tap.rawValue) tap"
        case .swipe(let direction): pattern = "\(direction.rawValue) swipe"
        }
        return "\(input.platform.rawValue) · \(input.surface.rawValue) · \(pattern)"
    }

    private func request(_ operation: PendingDiscard) {
        if model.isDirty && model.loadedRevision != nil {
            pendingDiscard = operation
            showDiscard = true
        } else {
            perform(operation, discard: false)
        }
    }

    private func discardAndContinue() {
        guard let operation = pendingDiscard else { return }
        pendingDiscard = nil
        perform(operation, discard: true)
    }

    private func perform(_ operation: PendingDiscard, discard: Bool) {
        switch operation {
        case .load: _ = model.loadForEditing(discardDraft: discard)
        case .reload: _ = model.reload(discardDraft: discard)
        case .importFile(let url): _ = model.importFile(from: url, discardDraft: discard)
        }
    }

    private func chooseImport() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.message = "Inspect a local binding document. Its source will remain unchanged."
        guard panel.runModal() == .OK, let url = panel.url else { return }
        if model.isDirty {
            pendingDiscard = .importFile(url)
            showDiscard = true
        } else {
            perform(.importFile(url), discard: false)
        }
    }

    private func chooseExport() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "bindings-copy.json"
        panel.message = "Export the exact inspected document to a new file. Existing files are never replaced."
        guard panel.runModal() == .OK, let url = panel.url else { return }
        _ = model.export(to: url)
    }
}

/// A native button makes the actual save callsite accessible to hosted controls
/// without depending on SwiftUI's private button implementation.
private struct NativeGestureSaveButton: NSViewRepresentable {
    let isEnabled: Bool
    let onSave: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onSave: onSave) }

    func makeNSView(context: Context) -> NSButton {
        let button = NSButton(title: "Save", target: context.coordinator,
                              action: #selector(Coordinator.save))
        button.isEnabled = isEnabled
        button.bezelStyle = .rounded
        button.setAccessibilityIdentifier("gesture-bindings-save")
        return button
    }

    func updateNSView(_ button: NSButton, context: Context) {
        context.coordinator.onSave = onSave
        button.isEnabled = isEnabled
    }

    @MainActor
    final class Coordinator: NSObject {
        var onSave: () -> Void
        init(onSave: @escaping () -> Void) { self.onSave = onSave }
        @objc func save() { onSave() }
    }
}
