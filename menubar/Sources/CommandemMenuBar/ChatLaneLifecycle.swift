import Foundation

/// Projects only observed chat transitions into the additive lane metadata.
/// No transcript or token input reaches this type. The binding owns background
/// persistence; this main-actor projection performs no file or process lookup.
@MainActor
final class ChatLaneLifecycle {
    static var initialMetadata: ChatProcessLedger.Metadata {
        ChatProcessLedger.Metadata(preview: "No observed turn yet")
    }

    private let publish: (ChatProcessLedger.Metadata) -> Void
    private let now: () -> Date
    private var omitSessionID: Bool
    private var sessionID: String?
    private var busy = false
    private var awaitingApproval = false
    private var completedTurn = false
    private var lastTurnEnd: String?
    private var published = ChatLaneLifecycle.initialMetadata

    init(ephemeral: Bool, now: @escaping () -> Date = Date.init,
         publish: @escaping (ChatProcessLedger.Metadata) -> Void) {
        omitSessionID = ephemeral
        self.now = now
        self.publish = publish
    }

    func observedBusy(_ value: Bool) {
        guard busy != value else { return }
        let ended = busy && !value
        busy = value
        if ended {
            completedTurn = true
            // This is an observed busy-to-not-busy edge, including failures.
            // It does not assert successful work or current process liveness.
            lastTurnEnd = ISO8601DateFormatter().string(from: now())
        }
        publishIfChanged()
    }

    func observedApproval(_ value: Bool) {
        guard awaitingApproval != value else { return }
        awaitingApproval = value
        publishIfChanged()
    }

    func observedSession(_ value: String?) {
        let next = omitSessionID || value?.isEmpty != false ? nil : value
        guard sessionID != next else { return }
        sessionID = next
        // Providers may assign or replace IDs after turn start. Fold those
        // observations into the next state boundary rather than adding a
        // durable write in the middle of every streamed turn.
        if !busy { publishIfChanged() }
    }

    func observedPrivacy(ephemeral: Bool) {
        guard ephemeral, !omitSessionID else { return }
        // A negotiated incognito hello can strengthen the requested mode.
        // Within this process binding privacy never weakens again, and an
        // ID already published is removed immediately, even during a turn.
        omitSessionID = true
        sessionID = nil
        publishIfChanged()
    }

    private func publishIfChanged() {
        let state: ChatLaneStateVocab?
        let preview: String
        if awaitingApproval {
            state = .awaitingApproval
            preview = "Waiting for approval"
        } else if busy {
            state = .busy
            preview = "Turn in progress"
        } else if completedTurn {
            state = .idle
            preview = "Turn ended"
        } else {
            state = nil
            preview = "No observed turn yet"
        }
        // Every preview is a fixed single-line state description under 120
        // characters. User text, tool arguments and provider output are absent.
        let metadata = ChatProcessLedger.Metadata(
            sessionID: sessionID, state: state?.rawValue,
            lastTurnEnd: lastTurnEnd, preview: preview)
        guard metadata != published else { return }
        published = metadata
        publish(metadata)
    }
}
