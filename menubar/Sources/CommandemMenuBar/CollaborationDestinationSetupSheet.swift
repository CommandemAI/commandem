import AppKit
import SwiftUI

/// Configuration only. The existing CLI owns directory validation and the
/// create-only transaction; this view never exports a Note or Comment.
struct CollaborationDestinationSetupSheet: View {
    @StateObject private var model: CollaborationDestinationSetupModel
    @State private var draft = CollaborationDestinationSetupDraft(
        bindingID: "markdown:" + UUID().uuidString.lowercased(), account: "local-folder",
        profile: "Default", projectID: "", directory: "", acknowledged: false)
    @State private var privacyMode = PrivacyMode.standard.rawValue
    let referenceChoices: CollaborationDestinationReferenceChoices
    let close: () -> Void
    let onSaved: () -> Void

    init(commandemPath: String, referenceChoices: CollaborationDestinationReferenceChoices = .init(),
         close: @escaping () -> Void, onSaved: @escaping () -> Void) {
        _model = StateObject(wrappedValue: CollaborationDestinationSetupModel(commandemPath: commandemPath))
        self.referenceChoices = referenceChoices
        self.close = close
        self.onSaved = onSaved
    }

    var body: some View {
        CollaborationDestinationSetupContent(draft: $draft, privacyMode: privacyMode,
            plan: model.plan, result: model.result, working: model.working, error: model.error,
            referenceChoices: referenceChoices,
            chooseDirectory: chooseDirectory, close: { model.cancel(); close() },
            back: model.invalidate, preview: {
                let capturedDraft = draft
                let capturedPrivacy = PrivacyModePrefs.effective(project: draft.projectID).rawValue
                privacyMode = capturedPrivacy
                Task { await model.preview(draft: capturedDraft, privacyMode: capturedPrivacy) }
            }, apply: {
                let currentDraft = draft
                let currentPrivacy = PrivacyModePrefs.effective(project: draft.projectID).rawValue
                privacyMode = currentPrivacy
                Task {
                    if await model.apply(draft: currentDraft, privacyMode: currentPrivacy) { onSaved() }
                }
            })
        .onAppear { privacyMode = PrivacyModePrefs.effective(project: draft.projectID).rawValue }
        .onChange(of: draft) { _, _ in
            model.invalidate()
            privacyMode = PrivacyModePrefs.effective(project: draft.projectID).rawValue
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            let current = PrivacyModePrefs.effective(project: draft.projectID).rawValue
            guard current != privacyMode else { return }
            privacyMode = current
            model.invalidate()
        }
        .interactiveDismissDisabled(model.working)
        .onDisappear { model.cancel() }
    }

    private func chooseDirectory() {
        let picker = NSOpenPanel()
        picker.canChooseDirectories = true
        picker.canChooseFiles = false
        picker.allowsMultipleSelection = false
        picker.canCreateDirectories = false
        picker.prompt = "Choose existing folder"
        picker.message = "Setup saves configuration only. It does not export notes or create files in this folder."
        picker.begin { response in
            guard response == .OK, let url = picker.url else { return }
            draft.directory = url.path
        }
    }
}

/// Value-only presentation also used by hermetic offscreen captures.
struct CollaborationDestinationSetupContent: View {
    @Binding var draft: CollaborationDestinationSetupDraft
    let privacyMode: String
    let plan: CollaborationDestinationSetupPlan?
    let result: CollaborationDestinationSetupResult?
    let working: Bool
    let error: String?
    var referenceChoices: CollaborationDestinationReferenceChoices = .init()
    let chooseDirectory: () -> Void
    let close: () -> Void
    let back: () -> Void
    let preview: () -> Void
    let apply: () -> Void
    @State private var projectCustom = false
    @State private var profileCustom = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label(result == nil ? "Add destination" : "Destination configured",
                  systemImage: result == nil ? "folder.badge.plus" : "checkmark.circle")
                .font(.title3.weight(.semibold))
            Text("Local Markdown · Configuration only")
                .font(.subheadline.weight(.medium))
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let result {
                        confirmation(result)
                    } else if let plan {
                        review(plan)
                    } else {
                        form
                    }
                    if let error {
                        Text(error).font(.caption).foregroundStyle(.red)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("collaboration.setup.error")
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Divider()
            HStack {
                Button(result == nil ? "Cancel" : "Done", action: close)
                    .keyboardShortcut(.cancelAction)
                    .disabled(working)
                if plan != nil && result == nil {
                    Button("Edit configuration", action: back).disabled(working)
                }
                Spacer()
                if working { ProgressView().controlSize(.small) }
                if let plan, result == nil {
                    Button("Save destination", action: apply)
                        .buttonStyle(.borderedProminent)
                        .disabled(working || !plan.wire.allowed || privacyMode == "incognito")
                        .accessibilityIdentifier("collaboration.setup.save")
                        .accessibilityLabel("Save reviewed destination configuration without exporting content")
                } else if result == nil {
                    Button("Review configuration", action: preview)
                        .buttonStyle(.borderedProminent)
                        .disabled(working || !draft.acknowledged || privacyMode == "incognito")
                        .accessibilityIdentifier("collaboration.setup.preview")
                }
            }
        }
        .padding(20)
        .frame(width: 620, height: 660)
    }

    private var form: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Save a new push-only destination for future reviewed exports. Local only remains the default; no content is sent now.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 10) {
                field("Binding ID", value: $draft.bindingID, hint: "Unique destination identifier")
                referenceField("Project", value: $draft.projectID, catalog: referenceChoices.projects,
                    custom: $projectCustom, hint: "Exact project reference", origin: "Local project catalog",
                    identifier: "project")
                field("Account", value: $draft.account, hint: "Logical account reference")
                referenceField("Profile", value: $draft.profile, catalog: referenceChoices.profiles,
                    custom: $profileCustom, hint: "Exact Profile reference", origin: "Saved Local Markdown destination references",
                    identifier: "profile")
                GridRow {
                    Text("Folder").font(.caption.weight(.medium))
                    VStack(alignment: .leading, spacing: 6) {
                        TextField("Existing Markdown directory", text: $draft.directory)
                            .textFieldStyle(.roundedBorder)
                            .accessibilityIdentifier("collaboration.setup.directory")
                        Button("Choose folder…", systemImage: "folder", action: chooseDirectory)
                            .accessibilityIdentifier("collaboration.setup.choose-folder")
                    }
                }
            }
            .disabled(working)
            Text("Choices are local metadata, not proof of project availability, authentication or folder access. Saved destination Profiles are logical references, not AI account Profiles. Existing destinations cannot be replaced here.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            GroupBox {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Push-only · Local-primary · Local filesystem retention")
                        .font(.caption.weight(.semibold))
                    Text("Project privacy: \(PrivacyMode(rawValue: privacyMode)?.label ?? privacyMode)")
                        .font(.caption)
                    if privacyMode == "incognito" {
                        Text("Incognito refuses persistent destination setup. No configuration command can be started.")
                            .font(.caption).foregroundStyle(.orange)
                    }
                    Toggle("I understand folder permissions and outside replication are not verified.",
                           isOn: $draft.acknowledged)
                        .toggleStyle(.checkbox).font(.caption)
                        .disabled(working)
                        .accessibilityIdentifier("collaboration.setup.acknowledgement")
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func field(_ title: String, value: Binding<String>, hint: String) -> some View {
        GridRow {
            Text(title).font(.caption.weight(.medium))
            TextField(hint, text: value).textFieldStyle(.roundedBorder)
                .accessibilityLabel(title)
        }
    }

    private func referenceField(_ title: String, value: Binding<String>,
                                catalog: CollaborationDestinationReferenceChoices.Catalog,
                                custom: Binding<Bool>, hint: String, origin: String,
                                identifier: String) -> some View {
        GridRow(alignment: .top) {
            Text(title).font(.caption.weight(.medium))
            VStack(alignment: .leading, spacing: 5) {
                Picker(title, selection: Binding(
                    get: { custom.wrappedValue ? CollaborationDestinationReferenceChoices.Catalog.customID
                        : catalog.selectedID(for: value.wrappedValue) },
                    set: { selectedID in
                        if selectedID == CollaborationDestinationReferenceChoices.Catalog.customID {
                            custom.wrappedValue = true
                        } else {
                            value.wrappedValue = catalog.reference(forSelectedID: selectedID,
                                preserving: value.wrappedValue)
                            custom.wrappedValue = false
                        }
                    })) {
                    Text("Custom reference").tag(CollaborationDestinationReferenceChoices.Catalog.customID)
                    ForEach(catalog.options) { option in
                        Text(option.label).tag(option.id)
                    }
                }
                .labelsHidden()
                .accessibilityIdentifier("collaboration.setup.\(identifier)-choice")
                .accessibilityLabel("\(title) exact reference from \(origin), or custom reference")
                if custom.wrappedValue || catalog.selectedID(for: value.wrappedValue) == CollaborationDestinationReferenceChoices.Catalog.customID {
                    TextField(hint, text: value).textFieldStyle(.roundedBorder)
                        .accessibilityIdentifier("collaboration.setup.\(identifier)-custom")
                        .accessibilityLabel("Custom \(title) reference")
                } else {
                    Text(value.wrappedValue).font(.caption2.monospaced()).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                        .help(value.wrappedValue)
                }
                Text(origin).font(.caption2).foregroundStyle(.secondary)
                if !catalog.status.isEmpty {
                    Text(catalog.status).font(.caption2).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                let currentStatus = catalog.currentReferenceStatus(value.wrappedValue)
                if !currentStatus.isEmpty {
                    Text(currentStatus).font(.caption2).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private func review(_ plan: CollaborationDestinationSetupPlan) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Review the exact configuration").font(.headline)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                row("Binding", plan.wire.binding.id)
                row("Project", plan.wire.binding.localProjectID)
                row("Account", plan.wire.binding.connection.account)
                row("Profile", plan.wire.binding.connection.profile)
                row("Folder", plan.wire.binding.remoteContainer)
                row("Direction", "Push-only (\(plan.wire.binding.direction))")
                row("Authority", "Local-primary (\(plan.wire.binding.authority))")
                row("File mode", plan.wire.fileMode)
                row("Retention", plan.wire.retention)
                row("Privacy", plan.wire.request.privacyMode)
            }
            Divider()
            ForEach(Array(plan.wire.disclosures.enumerated()), id: \.offset) { _, disclosure in
                Text(disclosure).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(Array(plan.wire.denials.enumerated()), id: \.offset) { _, denial in
                Text(denial).font(.caption).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Text("Capability evidence: \(plan.wire.capabilityEvidence)")
                .font(.caption2.monospaced()).foregroundStyle(.secondary)
                .textSelection(.enabled)
            Text("Configuration review: \(plan.id)")
                .font(.caption2.monospaced()).foregroundStyle(.secondary)
                .textSelection(.enabled)
        }
        .accessibilityIdentifier("collaboration.setup.review")
    }

    private func row(_ title: String, _ value: String) -> some View {
        GridRow(alignment: .top) {
            Text(title).font(.caption.weight(.medium)).foregroundStyle(.secondary)
            Text(value).font(.caption).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func confirmation(_ result: CollaborationDestinationSetupResult) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(result.created ? "New destination saved" : "This exact destination was already configured")
                .font(.headline)
            Text(result.bindingID).font(.caption.monospaced()).textSelection(.enabled)
            Text("No Note or Comment was exported. Setup did not start synchronization, enable a watcher, or change the default destination.")
                .font(.callout).fixedSize(horizontal: false, vertical: true)
            Text("The saved destination inventory is refreshing. Future exports still require their own content and privacy review.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityIdentifier("collaboration.setup.confirmed")
    }
}
