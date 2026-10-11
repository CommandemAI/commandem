import CollaborationSyncContract
import Combine
import Foundation

@MainActor
protocol MobileRecoveryInboxServing: AnyObject {
    var recoveryInboxContext: MobileDestinationsContext { get }
    func recoveryInbox() async throws -> CollaborationRecoveryInboxEnvelope
}

/// A captured connection owns one read. No recovery mutation is offered here.
@MainActor
final class MobileRecoveryInboxModel: ObservableObject {
    enum State: Equatable { case idle, loading, ready, empty, unavailable, failed }
    @Published private(set) var state: State = .idle
    @Published private(set) var document = ""
    @Published private(set) var errorMessage: String?
    @Published private(set) var demo = false
    private var context: MobileDestinationsContext?
    private var generation: UInt64 = 0

    func reset() {
        generation &+= 1
        context = nil
        clear()
        state = .idle
    }

    func refresh(_ service: any MobileRecoveryInboxServing) async {
        let captured = service.recoveryInboxContext
        guard state != .loading || context != captured else { return }
        generation &+= 1
        let requestGeneration = generation
        context = captured
        clear()
        demo = captured.demo
        guard captured.configured || captured.demo else {
            state = .unavailable
            errorMessage = "Connect to a Mac to inspect its retained recovery evidence."
            return
        }
        state = .loading
        do {
            let envelope = try await service.recoveryInbox()
            guard accept(requestGeneration, captured, service) else { return }
            guard !Task.isCancelled else { state = .idle; return }
            document = MobileRecoveryInboxDocument.render(envelope.recoveryInbox)
            state = envelope.recoveryInbox.retries.isEmpty && envelope.recoveryInbox.conflicts.isEmpty ? .empty : .ready
        } catch {
            guard accept(requestGeneration, captured, service) else { return }
            guard !Task.isCancelled, !(error is CancellationError) else { state = .idle; return }
            if case APIError.status(404) = error {
                state = .unavailable
                errorMessage = "This Mac does not expose the read-only recovery inbox yet."
            } else {
                state = .failed
                errorMessage = Self.message(error)
            }
        }
    }

    private func accept(_ request: UInt64, _ captured: MobileDestinationsContext,
                        _ service: any MobileRecoveryInboxServing) -> Bool {
        guard request == generation, context == captured else { return false }
        guard service.recoveryInboxContext == captured else {
            context = nil
            clear()
            state = .unavailable
            errorMessage = "The Mac connection changed. Load its recovery evidence again."
            return false
        }
        return true
    }

    private func clear() {
        document = ""
        errorMessage = nil
        demo = false
    }

    private static func message(_ error: Error) -> String {
        if case APIError.status(401) = error { return "The Mac refused authentication. Check this connection and try again." }
        if error is CollaborationRecoveryInboxError || error is DecodingError {
            return "The Mac returned incompatible recovery evidence."
        }
        return "Recovery evidence could not be loaded. Check the connection and try again."
    }
}

/// One bounded document, with unknowns preserved and no speculative joins.
enum MobileRecoveryInboxDocument {
    static let entryLimit = 40
    static let fieldLimit = 512
    static let evidenceLimit = 8
    static let unknownLimit = 32
    static let byteLimit = 64 * 1024

    static func render(_ inbox: CollaborationRecoveryInbox) -> String {
        var lines = ["Retained recovery evidence", "Read-only snapshot for this Mac connection; not project-filtered.",
                     "Retry load only refreshes this document. It never retries delivery or resolves a conflict.", ""]
        for (title, entries) in [("Retries", inbox.retries), ("Conflicts", inbox.conflicts)] {
            lines.append("\(title): \(entries.count) retained, showing \(min(entries.count, entryLimit))")
            if entries.isEmpty { lines.append("None retained in this snapshot.") }
            for entry in entries.prefix(entryLimit) {
                lines.append("")
                for (name, value) in [("ID", entry.id), ("Binding", entry.bindingID),
                    ("Source kind", entry.sourceKind), ("Source ID", entry.sourceID),
                    ("Inbox event", entry.inboxEventID ?? ""), ("State", entry.state),
                    ("Trigger", entry.trigger), ("Mechanism", entry.mechanism),
                    ("Recorded at", entry.at), ("Local revision", entry.localRevision),
                    ("Base revision", entry.baseRevision), ("Remote ID", entry.remoteID),
                    ("Remote revision", entry.remoteRevision), ("Failure code", entry.failureCode ?? ""),
                    ("Next attempt (retained)", entry.nextAttemptAt ?? "")] {
                    lines.append("\(name): \(field(value))")
                }
                lines.append("Attempts (retained): \(entry.attempts.map(String.init) ?? "Unknown")")
                lines.append("Evidence:")
                if entry.evidence.isEmpty { lines.append("  Unknown") }
                for pair in entry.evidence.prefix(evidenceLimit) {
                    lines.append("  \(field(pair.name)): \(field(pair.value))")
                }
                if entry.evidence.count > evidenceLimit { lines.append("  [Evidence pairs truncated]") }
                lines.append("Unknown fields: " + (entry.unknown.isEmpty ? "None explicitly listed; empty values still mean Unknown." :
                    entry.unknown.prefix(unknownLimit).map(field).joined(separator: ", ")))
                if entry.unknown.count > unknownLimit { lines.append("[Unknown-field list truncated]") }
            }
            if entries.count > entryLimit { lines.append("[Entry list truncated; inspect remaining evidence on the Mac]") }
            lines.append("")
        }
        let result = lines.joined(separator: "\n")
        let notice = "\n[Document truncated; inspect remaining evidence on the Mac]"
        guard result.utf8.count > byteLimit else { return result }
        return prefix(result, bytes: byteLimit - notice.utf8.count) + notice
    }

    private static func field(_ value: String) -> String {
        guard !value.isEmpty else { return "Unknown" }
        let escaped = value.unicodeScalars.map { scalar -> String in
            switch scalar.properties.generalCategory {
            case .control, .format, .lineSeparator, .paragraphSeparator:
                return "\\u{\(String(scalar.value, radix: 16))}"
            default: return String(scalar)
            }
        }.joined()
        let marker = " [Field truncated]"
        guard escaped.utf8.count > fieldLimit else { return escaped }
        return prefix(escaped, bytes: fieldLimit - marker.utf8.count) + marker
    }

    private static func prefix(_ value: String, bytes: Int) -> String {
        var data = Data(value.utf8.prefix(bytes))
        while !data.isEmpty {
            if let result = String(data: data, encoding: .utf8) { return result }
            data.removeLast()
        }
        return ""
    }
}
