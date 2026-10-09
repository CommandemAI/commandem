import AppKit
import CollaborationSyncContract
import SwiftUI

@MainActor
final class CollaborationRecoveryRetryPreviewModel: ObservableObject {
    static let arguments = ["sync", "collaboration", "--preview-recovery-retries", "-", "--dry-run", "--json"]
    static let selectionFailure = "The selected retries lack exact original proof. Refresh the inbox before selecting again. No retry was started."
    static let readFailure = "The retry preview could not be read. Retry preview repeats only this captured selection. No retry was started."
    static let contractFailure = "The retry preview did not match the captured selection or its contract. Refresh the inbox or retry with a compatible CLI. No retry was started."
    static let disconnected = "A connected Commandem CLI is required to preview retained retries."
    @Published private(set) var preview: CollaborationRecoveryRetryPreview?
    @Published private(set) var request: CollaborationRecoveryRetryPreviewRequest?
    @Published private(set) var error: String?
    @Published private(set) var working = false
    let commandemPath: String
    private let runner: CollaborationResolutionRunner

    init(commandemPath: String, runner: CollaborationResolutionRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { args, input in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: input, timeout: 15)
        }
    }

    func select(_ inbox: CollaborationRecoveryInbox) async {
        guard capture(inbox) else { return }
        await reload()
    }

    @discardableResult
    func capture(_ inbox: CollaborationRecoveryInbox) -> Bool {
        guard !working else { return false }
        preview = nil; request = nil; error = nil
        do { request = try CollaborationRecoveryRetryPreviewRequest(inbox: inbox) }
        catch { self.error = Self.selectionFailure }
        return true
    }

    func reload() async {
        guard !working, let request else { return }
        preview = nil; error = nil
        guard !commandemPath.isEmpty else { error = Self.disconnected; return }
        working = true
        defer { working = false }
        guard let input = try? request.encoded() else { error = Self.selectionFailure; return }
        let result = await runner(Self.arguments, input)
        guard result.ok else { error = Self.readFailure; return }
        do {
            preview = try CollaborationRecoveryRetryPreviewEnvelope.decode(Data(result.output.utf8), expected: request).preview
        } catch { self.error = Self.contractFailure }
    }
}

struct CollaborationRecoveryRetryPreviewDocument {
    static let fieldByteLimit = 512
    static let byteLimit = 64 * 1024
    let text: NSAttributedString
    let bounded: Bool

    init(_ preview: CollaborationRecoveryRetryPreview) {
        let doc = NSMutableAttributedString()
        var bytes = 0, clipped = false
        func append(_ text: String) {
            guard bytes + text.utf8.count <= Self.byteLimit else { clipped = true; return }
            doc.append(NSAttributedString(string: text, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 11, weight: .regular), .foregroundColor: NSColor.labelColor,
            ]))
            bytes += text.utf8.count
        }
        func field(_ label: String, _ value: String?) {
            let (escaped, truncated) = CollaborationOperationEvidence.escaped(value ?? "Unknown (not recorded)", limit: Self.fieldByteLimit)
            clipped = clipped || truncated
            append("\(label): \(escaped)\(truncated ? "… [bounded]" : "")\n")
        }
        field("Observed at", preview.observedAt)
        append("Selected: \(preview.selected) · Inspected: \(preview.inspected) · Omitted: \(preview.omitted)\n\n")
        clipped = clipped || preview.entries.count > CollaborationRecoveryRetryPreviewRequest.entryLimit
        for entry in preview.entries.prefix(CollaborationRecoveryRetryPreviewRequest.entryLimit) {
            guard bytes < Self.byteLimit - 2048 else { clipped = true; break }
            field("Operation", entry.selection.operationID)
            field("Binding", entry.selection.bindingID)
            field("Local revision", entry.selection.localRevision)
            field("Disposition", entry.disposition)
            field("Mechanism", entry.mechanism)
            field("Attempts", entry.attempts.map(String.init))
            field("Effective not before", entry.notBefore)
            field("Deadline observation", entry.deadline)
            field("Original preview proof", entry.selection.previewDigest)
            field("Original review proof", entry.selection.reviewDigest)
            field("Original payload proof", entry.selection.payloadDigest)
            append("\n")
        }
        if clipped { append("Display bounded; the captured selection is unchanged.\n") }
        text = doc; bounded = clipped
    }
}

struct CollaborationRecoveryRetryPreviewContent: View {
    let preview: CollaborationRecoveryRetryPreview?
    let working: Bool
    let error: String?
    let canReload: Bool
    let reload: () -> Void
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Retry batch preview").font(.headline)
            Text("Captured selection only. An elapsed deadline does not authorize delivery or verify destination health. A fresh individual original-delivery review is still required.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if let preview {
                let document = CollaborationRecoveryRetryPreviewDocument(preview)
                DecoratedDocView(text: document.text)
                    .accessibilityIdentifier("collaboration.retry-batch.document")
                if document.bounded {
                    Text("Display bounded. The CLI preview retains the complete selected metadata.")
                        .font(.caption).foregroundStyle(.orange)
                }
            } else if working {
                ProgressView("Previewing captured retries…").frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableView {
                    Label("Retry preview unavailable", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error ?? CollaborationRecoveryRetryPreviewModel.readFailure)
                } actions: {
                    Button("Retry preview", action: reload).disabled(!canReload)
                        .accessibilityIdentifier("collaboration.retry-batch.retry")
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            HStack {
                Text("Read only · No retry started").font(.caption2).foregroundStyle(.secondary)
                Spacer()
                if preview != nil {
                    Button("Preview again", action: reload).disabled(working || !canReload)
                        .accessibilityIdentifier("collaboration.retry-batch.refresh")
                }
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(18).frame(width: 660, height: 740)
    }
}
