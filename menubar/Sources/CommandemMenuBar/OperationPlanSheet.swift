import AppKit
import SwiftUI

/// A passive document over the CLI's returned plan. Only explicit footer
/// actions request a preview or save; appearing, refreshing the board and
/// dismissing never authorize or start an Operation.
struct OperationPlanSheet: View {
    @Environment(\.renderContext) private var renderContext
    @ObservedObject var controller: CommandemOperationPlan
    let onClose: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("OperationPlanSheet", context: renderContext)
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "rectangle.3.group")
                Text("Operation preview").font(.title2).bold()
                Spacer()
                if controller.isBusy { ProgressView().controlSize(.small) }
            }
            Text(statusText)
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("operation.plan.status")
            if let message = controller.message, !message.isEmpty {
                Text(message)
                    .font(.callout).foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(Space.sm)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
                    .accessibilityIdentifier("operation.plan.issue")
            }
            if let response = controller.response {
                PaneTextDocument(text: response.document, identifier: "operation.plan.document")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.secondary.opacity(0.035), in: RoundedRectangle(cornerRadius: Radius.sm))
            } else {
                VStack(alignment: .leading, spacing: Space.sm) {
                    Text(controller.isBusy ? "Reading the selected Missions…" : "No current plan")
                        .font(.headline)
                    Text("Preview reads current eligibility, dependencies and quota inputs. Save draft reads them again and shows the draft actually saved. Neither action starts an agent.")
                        .font(.callout).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
                .padding(Space.lg)
            }
            if controller.phase == .saved, let id = controller.response?.operationID {
                inspectionCommand("commandem op show \(id) --json")
            } else if controller.phase == .unknown {
                inspectionCommand("commandem op ls --json")
            }
            Divider()
            HStack(spacing: Space.sm) {
                Text("No authorization or execution")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer(minLength: Space.sm)
                Button("Done", action: onClose).keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("operation.plan.close")
                Button(controller.response == nil ? "Preview" : "Refresh preview") {
                    Task { await controller.preview() }
                }
                .disabled(controller.isBusy || !controller.canPreview)
                .accessibilityIdentifier("operation.plan.refresh")
                Button("Save draft") { Task { await controller.save() } }
                    .disabled(!controller.canSave)
                    .accessibilityIdentifier("operation.plan.save")
                    .help("Save a fresh draft for the same selected Missions. Nothing is authorized or started.")
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 560, idealWidth: 760, minHeight: 440, idealHeight: 620)
    }

    private var statusText: String {
        switch controller.phase {
        case .idle: return "Preview the selected Missions before saving a draft."
        case .previewing: return "Reading a fresh preview. Nothing is being saved."
        case .preview: return "Preview only. No draft has been saved."
        case .saving: return "Saving a fresh draft. No agents will start."
        case .saved: return "Draft saved. Review it before authorization."
        case .failure: return "The preview is unavailable. Review the cause before trying again."
        case .unknown: return "The save result is unknown. Inspect Operations before saving again."
        }
    }

    private func inspectionCommand(_ command: String) -> some View {
        HStack(spacing: Space.sm) {
            Text(command).font(.caption.monospaced()).textSelection(.enabled)
                .lineLimit(2).accessibilityIdentifier("operation.plan.inspect-command")
            Spacer(minLength: 0)
            Button("Copy command") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(command, forType: .string)
            }
            .help("Copy this read-only inspection command. It is not run automatically.")
        }
        .padding(.vertical, Space.xs)
    }
}
