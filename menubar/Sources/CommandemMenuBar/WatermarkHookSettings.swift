import SwiftUI

@MainActor
struct WatermarkHookSettings: View {
    let project: String
    let onClose: () -> Void
    @StateObject private var model: WatermarkHookSettingsModel
    @State private var bundlePath = ""
    @State private var pythonPath = ""

    init(project: String, commandemPath: String?, onClose: @escaping () -> Void,
         model: WatermarkHookSettingsModel? = nil) {
        self.project = project
        self.onClose = onClose
        _model = StateObject(wrappedValue: model ?? WatermarkHookSettingsModel(
            project: project, commandemPath: commandemPath))
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Watermark hook").font(.title2.bold())
                Spacer()
                if model.busy { ProgressView().controlSize(.small) }
                Button("Done", action: onClose).keyboardShortcut(.cancelAction).disabled(model.busy)
            }.padding()
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(project).font(.headline)
                    Text("Optional, project-scoped processing after supported file writes. Off until you explicitly apply a mode.")
                    if let status = model.status {
                        LabeledContent("Saved mode", value: status.mode.title)
                        LabeledContent("Availability", value: status.state.rawValue.capitalized)
                        Text(status.projectRoot).font(.caption.monospaced()).textSelection(.enabled)
                        if let reason = status.reason, !reason.isEmpty {
                            Text(reason).font(.callout).foregroundStyle(.secondary)
                        }
                        Text(status.coverageNote).font(.callout)
                        Text("Supported agents: " + (status.supportedAgents.isEmpty ? "None" : status.supportedAgents.joined(separator: ", ")))
                            .font(.caption)
                        if let pin = status.bundleSHA256, !pin.isEmpty {
                            Text("Local pin: " + pin).font(.caption.monospaced()).textSelection(.enabled)
                        }
                    } else if !model.busy {
                        Text("Configuration status unavailable").foregroundStyle(.secondary)
                    }
                    Divider()
                    Text("Bind reviewed local files").font(.headline)
                    TextField("Reviewed checkout directory (absolute path)", text: $bundlePath)
                        .textFieldStyle(.roundedBorder).accessibilityIdentifier("watermark.bundle")
                    TextField("Local Python executable (absolute path)", text: $pythonPath)
                        .textFieldStyle(.roundedBorder).accessibilityIdentifier("watermark.python")
                    Text("The checkout must contain service/scripts/hook_written_file.py. Binding pins the local script closure and Python; it does not install software or verify an upstream revision. Binding saves Off.")
                        .font(.caption).foregroundStyle(.secondary)
                    Button("Bind local files (leave Off)") {
                        let bundle = bundlePath, python = pythonPath
                        Task { await model.bind(bundle: bundle, python: python) }
                    }.disabled(!model.canBind(bundle: bundlePath, python: pythonPath))
                        .accessibilityIdentifier("watermark.bind")
                    Divider()
                    Picker("Desired mode", selection: $model.desiredMode) {
                        Text("Off").tag(WatermarkHookMode.off)
                        Text("Check (report only)").tag(WatermarkHookMode.check)
                        Text("Clean (changes files)").tag(WatermarkHookMode.clean)
                    }.disabled(!model.canChange).accessibilityIdentifier("watermark.mode")
                    Button("Apply mode") { Task { await model.requestApply() } }
                        .disabled(!model.canApply).accessibilityIdentifier("watermark.apply")
                    Text("Saving stops checks in already-running chats. Restart them to use Check or Clean; new supported chats use the saved mode. Off disables future checks. No automatic restart. Private/Incognito and unattended runs are excluded. Other agents, shell writes, MCP writes and external editors are not covered.")
                        .font(.caption).foregroundStyle(.secondary)
                    Text("Some formats may be skipped by the restricted Python runtime. A successful process exit alone does not certify a file is clean. This screen shows configuration, not a file inspection result.")
                        .font(.caption).foregroundStyle(.secondary)
                    if let message = model.message {
                        Text(message).font(.callout).textSelection(.enabled)
                            .accessibilityIdentifier("watermark.feedback")
                    }
                }.padding()
            }
        }
        .frame(width: 580, height: 680)
        .interactiveDismissDisabled(model.busy)
        .task { await model.load() }
        .onChange(of: model.status, initial: true) { _, status in
            if bundlePath.isEmpty { bundlePath = status?.bundlePath ?? "" }
            if pythonPath.isEmpty { pythonPath = status?.pythonPath ?? "" }
        }
        .onDisappear { model.invalidate() }
        .confirmationDialog("Enable Clean for this project?", isPresented: Binding(
            get: { model.awaitingCleanConfirmation },
            set: { if !$0 { model.cancelClean() } })) {
                Button("Enable Clean", role: .destructive) { model.confirmClean() }
                Button("Cancel", role: .cancel) { model.cancelClean() }
            } message: {
                Text("Clean can change future files written by supported tools. It does not grant tool permission. Saving stops checks in existing chats until they restart; new supported chats use Clean. No chat will restart now.")
            }
    }
}
