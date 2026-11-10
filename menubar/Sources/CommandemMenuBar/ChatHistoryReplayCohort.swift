import Foundation

/// A bounded source browsing projection. The live transcript remains owned by
/// CommandemChat's existing replay, reconciliation and ready-drain paths.
@MainActor
final class ChatHistoryReplayCohort {
    enum Rejection: Error { case scope, metadata, repeatedMetadata, rows, identities, bytes, retired, untypedHistory }

    /// Captured from the launch owner, never reconstructed from a source ID.
    struct Context: Equatable {
        let project: String
        let provider: String
        let account: String
        var isValid: Bool { !project.isEmpty && ["codex", "claude"].contains(provider) && !account.isEmpty }
    }
    /// The caller validates hello attribution and the resolved session event
    /// against its launch context before supplying this binding.
    struct Scope: Equatable {
        let context: Context
        let session: String
        var isValid: Bool { context.isValid && !session.isEmpty && session != "@latest" }
    }
    /// Only an owner that retained the exact scope of these rows may construct
    /// this reuse input. A bare cached array never proves that binding.
    struct BoundMessages {
        let scope: Scope
        let messages: [CommandemChat.ChatMessage]
    }
    struct Projection {
        let generation: Int
        let scope: Scope
        let rows: [HistoryPageWire.Row]
        let messages: [CommandemChat.ChatMessage]
        let metadata: ChatHistoryPageMetadata
        let initialIDs: Set<UUID>
        let replayIDs: Set<UUID>
        var sourceIDs: [String: UUID] {
            Dictionary(uniqueKeysWithValues: messages.map { ($0.sourceID, $0.id) })
        }

        /// Recompute from the live owner's CURRENT committed messages after
        /// ready drains and later live updates. A frozen ready-time copy would
        /// omit a resend/held dispatch and become stale during live streaming.
        func localMessages(currentMessages: [CommandemChat.ChatMessage],
                           protectedLocalIDs: Set<UUID>) -> [CommandemChat.ChatMessage] {
            currentMessages.filter { message in
                guard message.sourceID.isEmpty, !replayIDs.contains(message.id) else { return false }
                return !initialIDs.contains(message.id) || protectedLocalIDs.contains(message.id)
            }
        }
    }

    private(set) var generation: Int?
    private(set) var rejection: Rejection?
    private var context: Context?
    private var recordScope: Scope?
    private var initialIDs: Set<UUID> = []
    private var rows: [HistoryPageWire.Row] = []
    private var staged: [CommandemChat.ChatMessage] = []
    private var sourceIDs: Set<String> = []
    private var normalizedBytes = 0
    private var metadata: ChatHistoryPageMetadata?
    private var metadataSeen = false
    private var sealed = false

    /// Called at prepareTranscriptForStart END, after every cache preload.
    func begin(generation: Int, context: Context, priorMessages: [CommandemChat.ChatMessage]) {
        self.generation = generation
        self.context = context
        initialIDs = Set(priorMessages.map(\.id))
        recordScope = nil
        rows = []; staged = []; sourceIDs = []; normalizedBytes = 0
        metadata = nil; metadataSeen = false; sealed = false
        rejection = context.isValid ? nil : .scope
    }

    /// Called before LEGACY handling of any historical event that did not
    /// successfully enter the typed source-row path. Its new UUID could otherwise
    /// masquerade as a local creation. Observe through seal because locals are
    /// derived later; a late legacy replay must revoke an existing projection.
    /// Legacy handling itself still runs.
    func observeUntypedHistorical(generation: Int) {
        guard self.generation == generation else { return }
        rejection = .untypedHistory
    }

    /// The owner checks this together with its exact current generation/scope
    /// on every browse/currentScope admission. A retained value cannot revoke
    /// itself after a late untyped event or retirement.
    func isAdmitted(_ projection: Projection) -> Bool {
        generation == projection.generation && sealed && rejection == nil
            && context == projection.scope.context
            && metadata?.session == projection.scope.session
    }

    /// Return this SAME message to the ordinary replay buffer. No source ID is
    /// inferred from text. UUID reuse requires full matching owner scope.
    func record(_ row: HistoryPageWire.Row, generation: Int, scope: Scope,
                existing: BoundMessages? = nil) throws -> CommandemChat.ChatMessage {
        guard self.generation == generation, !sealed else { throw Rejection.retired }
        guard rejection == nil else { throw rejection! }
        guard scope.isValid, scope.context == context,
              recordScope == nil || recordScope == scope else { return try reject(.scope) }
        guard !metadataSeen, rows.count < HistoryPageWire.rowLimit,
              !sourceIDs.contains(row.sourceID) else { return try reject(.rows) }
        let reusable = existing?.scope == scope ? existing!.messages : []
        let matches = reusable.filter { !$0.sourceID.isEmpty && $0.sourceID == row.sourceID }
        guard matches.count <= 1 else { return try reject(.identities) }
        let payload = try JSONEncoder().encode(row)
        guard payload.count <= HistoryPageWire.normalizedPayloadLimit - normalizedBytes else {
            return try reject(.bytes)
        }
        let message: CommandemChat.ChatMessage
        do { message = try ChatHistoryRows.message(row, preserving: matches.first?.id) }
        catch { return try reject(.rows) }
        recordScope = scope
        normalizedBytes += payload.count
        rows.append(row); staged.append(message); sourceIDs.insert(row.sourceID)
        return message
    }

    func recordMetadata(_ envelope: ChatHistoryPageMetadataEnvelope?, generation: Int) {
        guard self.generation == generation, !sealed else { return }
        guard !metadataSeen else { rejection = .repeatedMetadata; return }
        metadataSeen = true
        guard let value = envelope?.metadata else { rejection = .metadata; return }
        metadata = value
    }

    /// Call after existing reconcileHistory/commitLive, before or after the
    /// unchanged ready drains. Retained ID sets support later local derivation.
    func finish(generation: Int, scope: Scope) throws -> Projection {
        guard self.generation == generation, !sealed else { throw Rejection.retired }
        sealed = true
        guard rejection == nil else { throw rejection! }
        guard scope.isValid, scope.context == context,
              recordScope == nil || recordScope == scope else { return try reject(.scope) }
        guard metadataSeen, let metadata else { return try reject(.metadata) }
        guard metadata.provider == scope.context.provider else { return try reject(.scope) }
        do { _ = try metadata.validated(account: scope.context.account, session: scope.session, provider: scope.context.provider) }
        catch { return try reject(.metadata) }
        guard Set(staged.map(\.id)).count == staged.count else {
            return try reject(.identities)
        }
        return Projection(generation: generation, scope: scope, rows: rows, messages: staged,
                          metadata: metadata, initialIDs: initialIDs, replayIDs: Set(staged.map(\.id)))
    }

    func retire() {
        generation = nil; context = nil; recordScope = nil
        initialIDs = []; rows = []; staged = []; sourceIDs = []
        normalizedBytes = 0; metadata = nil; metadataSeen = false; sealed = true
        rejection = nil
    }

    private func reject<T>(_ reason: Rejection) throws -> T {
        rejection = reason
        throw reason
    }
}
