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
    // Mission m-60289f3a: set once at adoption-capable spawn time and on every
    // bridge-reported generation bump thereafter; never cleared. Carried
    // through every publish (the same always-resend discipline sessionID
    // already uses) so an ordinary turn-boundary event never wipes it.
    private var transportDir: String?
    private var model: String?
    private var mode: String?
    private var autonomy: String?
    private var transportGeneration: UInt64?
    private var published = ChatLaneLifecycle.initialMetadata

    init(ephemeral: Bool, now: @escaping () -> Date = Date.init,
         publish: @escaping (ChatProcessLedger.Metadata) -> Void) {
        omitSessionID = ephemeral
        self.now = now
        self.publish = publish
    }

    /// Read-only evidence for the relaunch dialog.
    var isAwaitingApproval: Bool { awaitingApproval }
    var hasCompletedTurn: Bool { completedTurn }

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
        // A tool can file an owner step before the turn ends. Publish its
        // session identity as soon as the provider assigns or replaces it.
        // Duplicate events are filtered above, and the binding writes off-main.
        if next != nil || !busy { publishIfChanged() }
    }

    /// The model an init event reported. Empty never overwrites a known value;
    /// an unchanged value publishes nothing (publishIfChanged filters it).
    func observedModel(_ value: String?) {
        guard let value, !value.isEmpty, value != model else { return }
        model = value
        publishIfChanged()
    }

    /// XP-1: the chat's permission mode and autonomy tier. Called at spawn and
    /// at adoption; an unchanged pair publishes nothing. Empty mode clears.
    func observedMode(_ newMode: String?, autonomy newAutonomy: String?) {
        let m = newMode?.isEmpty == false ? newMode : nil
        let a = newAutonomy?.isEmpty == false ? newAutonomy : nil
        guard m != mode || a != autonomy else { return }
        mode = m
        autonomy = a
        publishIfChanged()
    }

    /// Called once right after a transport-capable spawn (dir known, generation
    /// 0 or whatever the host reported for the first attach) and again every
    /// time the bridge's own "attached"/"ready"/"offset" control line reports
    /// a new generation (an owner swap, including THIS instance adopting a
    /// surviving proxy). dir is write-once in practice -- a transport-capable
    /// proxy never changes which directory it lives in.
    func observedTransport(dir: String?, generation: UInt64?) {
        guard transportDir != dir || transportGeneration != generation else { return }
        transportDir = dir
        transportGeneration = generation
        publishIfChanged()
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
            lastTurnEnd: lastTurnEnd, preview: preview,
            transportDir: transportDir, transportGeneration: transportGeneration,
            model: model, mode: mode, autonomy: autonomy)
        guard metadata != published else { return }
        published = metadata
        publish(metadata)
    }
}
