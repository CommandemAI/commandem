import AppKit
import CollaborationSyncContract
import SwiftUI

@MainActor
final class CollaborationRecoveryInboxModel: ObservableObject {
    static let arguments = ["sync", "collaboration", "--inspect-recovery-inbox", "--json"]
    static let disconnected = "A connected Commandem CLI is required to inspect retained recovery evidence."
    static let readFailure = "The recovery inbox could not be read. Retry loading to inspect retained local evidence."
    static let contractFailure = "The recovery inbox response is invalid or incompatible. Retry loading with a compatible Commandem CLI."
    @Published private(set) var inbox: CollaborationRecoveryInbox?
    @Published private(set) var error: String?
    @Published private(set) var loading = false
    let commandemPath: String
    private let runner: CollaborationCatalogRunner
    private var generation: UInt64 = 0

    init(commandemPath: String, inbox: CollaborationRecoveryInbox? = nil,
         runner: CollaborationCatalogRunner? = nil) {
        self.commandemPath = commandemPath
        self.inbox = inbox
        self.runner = runner ?? { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 15)
        }
    }

    func load() async {
        guard !loading else { return }
        let token = generation
        guard !commandemPath.isEmpty else {
            inbox = nil
            error = Self.disconnected
            return
        }
        loading = true
        defer { if generation == token { loading = false } }
        let result = await runner(Self.arguments)
        guard generation == token, !Task.isCancelled else { return }
        guard result.ok else {
            inbox = nil
            error = Self.readFailure
            return
        }
        do {
            inbox = try CollaborationRecoveryInboxEnvelope.decode(Data(result.output.utf8)).recoveryInbox
            error = nil
        } catch {
            inbox = nil
            self.error = Self.contractFailure
        }
    }

    func cancel() {
        generation &+= 1
        inbox = nil; error = nil; loading = false
    }
}

struct CollaborationRecoveryInboxDocument {
    static let entryLimit = 40
    static let fieldByteLimit = 512
    static let byteLimit = 64 * 1024
    let text: NSAttributedString
    let bounded: Bool

    init(_ inbox: CollaborationRecoveryInbox) {
        let doc = NSMutableAttributedString()
        var clipped = false
        var documentBytes = 0
        func append(_ text: String, heading: Bool = false) {
            let bytes = text.utf8.count
            guard documentBytes + bytes <= Self.byteLimit else {
                clipped = true
                return
            }
            doc.append(NSAttributedString(string: text, attributes: [
                .font: heading ? NSFont.systemFont(ofSize: 13, weight: .semibold)
                    : NSFont.monospacedSystemFont(ofSize: 11, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
            documentBytes += bytes
        }
        func field(_ label: String, _ value: String?) {
            let value = value.flatMap { $0.isEmpty ? nil : $0 } ?? "Unknown (not recorded)"
            let (escaped, truncated) = CollaborationOperationEvidence.escaped(value, limit: Self.fieldByteLimit)
            clipped = clipped || truncated
            append("\(label): \(escaped)\(truncated ? "… [bounded]" : "")\n")
        }
        for (title, entries) in [("Pending retries", inbox.retries), ("Pending conflicts", inbox.conflicts)] {
            append("\(title): \(entries.count)\n\n", heading: true)
            if entries.isEmpty { append("No retained entries.\n\n") }
            clipped = clipped || entries.count > Self.entryLimit
            for entry in entries.prefix(Self.entryLimit) {
                // Stop after the document budget is exhausted, even when the
                // next omitted field happens to be shorter than a previous one.
                guard documentBytes < Self.byteLimit - 2048 else {
                    clipped = true
                    break
                }
                field("ID", entry.id)
                field("Binding", entry.bindingID)
                field("Trigger", entry.trigger)
                field("Mechanism", entry.mechanism)
                field("State", entry.state)
                field("Recorded at", entry.at)
                field("Source kind", entry.sourceKind)
                field("Source ID", entry.sourceID)
                field("Local revision", entry.localRevision)
                field("Base revision", entry.baseRevision)
                field("Remote ID", entry.remoteID)
                field("Remote revision", entry.remoteRevision)
                if title == "Pending retries" {
                    field("Attempts", entry.attempts.map(String.init))
                    field("Not before", entry.nextAttemptAt)
                    field("Failure code", entry.failureCode)
                } else { field("Inbox event", entry.inboxEventID) }
                if entry.evidence.isEmpty { field("Evidence", nil) }
                for evidence in entry.evidence.prefix(8) {
                    field("Evidence name", evidence.name)
                    field("Evidence value", evidence.value)
                }
                for unknown in entry.unknown.prefix(32) { field("Unknown field", unknown) }
                clipped = clipped || entry.evidence.count > 8 || entry.unknown.count > 32
                append("\n")
            }
        }
        text = doc
        bounded = clipped
    }
}

struct CollaborationRecoveryInboxContent: View {
    let inbox: CollaborationRecoveryInbox?
    let connected: Bool
    let loading: Bool
    let error: String?
    let reload: () -> Void
    let close: () -> Void
    var previewRetries: (() -> Void)? = nil
    var previewWorking = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Recovery inbox").font(.headline)
            Text("Captured local retry and conflict evidence. Missing revisions remain unknown; retained digests do not prove fresh review or delivery.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let inbox {
                let document = CollaborationRecoveryInboxDocument(inbox)
                DecoratedDocView(text: document.text)
                    .accessibilityIdentifier("collaboration.recovery-inbox.document")
                if document.bounded {
                    Text("Display bounded. The CLI inspection retains the complete metadata.")
                        .font(.caption).foregroundStyle(.orange)
                }
            } else if loading {
                ProgressView("Loading recovery inbox…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableView {
                    Label("Recovery inbox unavailable", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error ?? (connected ? CollaborationRecoveryInboxModel.readFailure
                        : CollaborationRecoveryInboxModel.disconnected))
                } actions: {
                    Button("Retry loading", action: reload)
                        .disabled(!connected)
                        .accessibilityIdentifier("collaboration.recovery-inbox.retry")
                }
            }
            HStack {
                Text(loading ? "Reading retained local evidence…" : "Inspection starts no delivery or conflict repair.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                if let inbox, !inbox.retries.isEmpty, let previewRetries {
                    let count = min(inbox.retries.count, CollaborationRecoveryRetryPreviewRequest.entryLimit)
                    Button("Preview first \(count) \(count == 1 ? "retry" : "retries")", action: previewRetries)
                        .disabled(loading || previewWorking || !connected)
                        .accessibilityIdentifier("collaboration.recovery-inbox.preview-retries")
                }
                if inbox != nil {
                    Button("Refresh", action: reload).disabled(loading || !connected)
                        .accessibilityIdentifier("collaboration.recovery-inbox.refresh")
                }
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(18).frame(width: 660, height: 740)
    }
}

struct CollaborationRecoveryInboxSheet: View {
    private struct Capture: Identifiable {
        let generation: UInt64
        var id: UInt64 { generation }
    }
    @StateObject private var model: CollaborationRecoveryInboxModel
    @StateObject private var retryModel: CollaborationRecoveryRetryPreviewModel
    @StateObject private var delivery: CollaborationDeliveryRetryModel
    @State private var retryCapture: Capture?
    let close: () -> Void

    init(commandemPath: String, close: @escaping () -> Void) {
        _model = StateObject(wrappedValue: .init(commandemPath: commandemPath))
        _retryModel = StateObject(wrappedValue: .init(commandemPath: commandemPath))
        _delivery = StateObject(wrappedValue: .init(commandemPath: commandemPath))
        self.close = close
    }

    init(model: CollaborationRecoveryInboxModel, retryModel: CollaborationRecoveryRetryPreviewModel,
         delivery: CollaborationDeliveryRetryModel, close: @escaping () -> Void) {
        _model = StateObject(wrappedValue: model)
        _retryModel = StateObject(wrappedValue: retryModel)
        _delivery = StateObject(wrappedValue: delivery)
        self.close = close
    }

    var body: some View {
        CollaborationRecoveryInboxContent(inbox: model.inbox, connected: !model.commandemPath.isEmpty,
            loading: model.loading, error: model.error,
            reload: { Task { await model.load() } }, close: {
                model.cancel(); retryModel.cancel(); delivery.cancel(); retryCapture = nil
                close()
            },
            previewRetries: {
                guard let inbox = model.inbox, retryModel.capture(inbox) else { return }
                let capture = Capture(generation: retryModel.generation)
                retryCapture = capture
                Task {
                    guard retryModel.generation == capture.generation else { return }
                    await retryModel.reload()
                }
            }, previewWorking: retryModel.working)
            .task { await model.load() }
            .sheet(item: previewBinding(retryCapture)) { capture in
                CollaborationRecoveryRetryPreviewContent(preview: retryModel.preview,
                    working: retryModel.working, error: retryModel.error,
                    canReload: !retryModel.commandemPath.isEmpty && retryModel.request != nil,
                    reload: {
                        Task {
                            guard retryModel.generation == capture.generation else { return }
                            delivery.cancel()
                            await retryModel.reload()
                        }
                    }, close: { closePreview(capture) },
                    review: { selection in
                        Task {
                            guard retryModel.generation == capture.generation,
                                  retryModel.preview?.entries.contains(where: {
                                      $0.selection == selection && $0.disposition == "review_available"
                                  }) == true else { return }
                            await delivery.preview(selection: selection)
                        }
                    }, reviewWorking: delivery.working, reviewError: delivery.plan == nil ? delivery.error : nil)
                    .id(capture.generation)
                    .onDisappear { closePreview(capture) }
                    .sheet(item: delivery.presentationBinding()) { review in
                        CollaborationDeliveryRetrySheet(plan: review.plan, working: delivery.working,
                            error: delivery.error,
                            close: { delivery.cancel(generation: review.generation) },
                            apply: {
                                Task {
                                    await delivery.apply(review, capturedPreview: retryModel,
                                        captureGeneration: capture.generation) {
                                        if retryCapture?.generation == capture.generation { retryCapture = nil }
                                        await model.load()
                                    }
                                }
                            })
                            .onDisappear { delivery.cancel(generation: review.generation) }
                    }
            }
            .onDisappear {
                model.cancel(); retryModel.cancel(); delivery.cancel(); retryCapture = nil
            }
    }

    private func closePreview(_ capture: Capture) {
        guard retryCapture?.generation == capture.generation else { return }
        retryCapture = nil
        retryModel.cancel(generation: capture.generation)
        delivery.cancel()
    }

    private func previewBinding(_ presented: Capture?) -> Binding<Capture?> {
        Binding(get: { retryCapture }, set: { value in
            if value == nil, let presented { closePreview(presented) }
        })
    }
}
