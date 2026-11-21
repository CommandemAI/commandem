import Foundation
import Observation

// Optional recovery metadata must never make the original privacy refusal
// undecodable. Invalid recovery is reported as incomplete coverage instead.
struct PrivacyRecoveryPayload<Value: Decodable>: Decodable {
    let value: Value?
    init(from decoder: Decoder) throws { value = try? Value(from: decoder) }
}

// Mirrors Go's content-free Episode. The ordinary three-key privacy object is
// deliberately independent of this recovery projection.
struct PrivacyRecoveryDescriptor: Codable, Equatable {
    enum Kind: String, Codable { case blocked, reviewRequired = "review_required", checkFailed = "check_failed" }
    enum Scope: String, Codable { case startup, turn, steer, continuation, mixed, unknown }
    enum Retention: String, Codable, Sendable { case standard, ephemeral }
    let schemaVersion: Int
    let id: String
    let project: String
    let createdAt: String
    let kind: Kind
    let scope: Scope
    let auditFailed: Bool
    let retention: Retention

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", id, project, createdAt = "created_at", kind, scope
        case auditFailed = "audit_failed", retention
    }

    var isValid: Bool {
        guard schemaVersion == 1, Self.isEpisodeID(id),
              !project.isEmpty, project.utf8.count <= 256,
              project == project.trimmingCharacters(in: .whitespacesAndNewlines),
              !project.contains("/"), !project.contains("\\"),
              !project.unicodeScalars.contains(where: {
                  CharacterSet.controlCharacters.contains($0) || $0.value == 0x2028 || $0.value == 0x2029
              }), createdAt.utf8.count <= 64, Self.utcDate(createdAt) != nil,
              createdAt != "0001-01-01T00:00:00Z",
              let bytes = try? JSONEncoder().encode(self) else { return false }
        // Go's canonical encoder escapes HTML punctuation in project labels.
        let goEscapingBytes = project.utf8.reduce(0) { count, byte in
            count + ((byte == 0x3c || byte == 0x3e || byte == 0x26) ? 5 : 0)
        }
        guard bytes.count + goEscapingBytes <= 1024 else { return false }
        return true
    }

    static func isEpisodeID(_ id: String) -> Bool {
        id.utf8.count == 28 && id.hasPrefix("pvr-")
            && id.dropFirst(4).allSatisfy { ("0"..."9").contains($0) || ("a"..."f").contains($0) }
    }

    static func utcDate(_ value: String) -> Date? {
        guard value.hasSuffix("Z") || value.hasSuffix("+00:00") else { return nil }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = formatter.date(from: value) { return date }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: value)
    }
}

struct PrivacyRecoveryEpisode: Codable, Equatable {
    enum Publication: String, Codable {
        case saved, ephemeral, unavailable, persistenceUnknown = "persistence_unknown"
    }
    enum Reason: String, Codable {
        case none = "", busy, deadline, unsafeSource = "unsafe_source", corruptSource = "corrupt_source"
        case unsupportedSchema = "unsupported_schema", capacity, ioFailed = "io_failed"
        case identityFailed = "identity_failed", invalidDescriptor = "invalid_descriptor"
        case workerUnresolved = "worker_unresolved"
    }
    enum ReviewState: String, Codable { case unreviewed, reviewed }
    let descriptor: PrivacyRecoveryDescriptor
    let publication: Publication
    let reason: Reason
    let reviewState: ReviewState
    let reviewedAt: String?

    enum CodingKeys: String, CodingKey {
        case descriptor, publication, reason, reviewState = "review_state", reviewedAt = "reviewed_at"
    }

    var isValid: Bool {
        guard descriptor.isValid else { return false }
        switch publication {
        case .ephemeral: guard descriptor.retention == .ephemeral, reason == .none else { return false }
        case .saved: guard descriptor.retention == .standard, reason == .none else { return false }
        case .unavailable, .persistenceUnknown:
            guard descriptor.retention == .standard, reason != .none else { return false }
        }
        switch reviewState {
        case .unreviewed: return reviewedAt == nil
        case .reviewed:
            guard let reviewedAt, reviewedAt.utf8.count <= 64,
                  let reviewed = PrivacyRecoveryDescriptor.utcDate(reviewedAt),
                  let created = PrivacyRecoveryDescriptor.utcDate(descriptor.createdAt) else { return false }
            return reviewed >= created
        }
    }

    func confirmsReview(of original: Self) -> Bool {
        isValid && descriptor == original.descriptor && publication == original.publication
            && reason == original.reason && original.reviewState == .unreviewed && reviewState == .reviewed
    }
}

private struct PrivacyRecoveryWireKey: CodingKey {
    let stringValue: String
    init?(stringValue: String) { self.stringValue = stringValue }
    var intValue: Int? { nil }
    init?(intValue: Int) { return nil }
}

extension PrivacyRecoveryDescriptor {
    init(from decoder: Decoder) throws {
        let keys = try decoder.container(keyedBy: PrivacyRecoveryWireKey.self)
        let expected: Set<String> = ["schema_version", "id", "project", "created_at", "kind", "scope", "audit_failed", "retention"]
        guard Set(keys.allKeys.map(\.stringValue)) == expected else {
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "Invalid privacy recovery descriptor fields"))
        }
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(schemaVersion: try c.decode(Int.self, forKey: .schemaVersion),
                  id: try c.decode(String.self, forKey: .id), project: try c.decode(String.self, forKey: .project),
                  createdAt: try c.decode(String.self, forKey: .createdAt), kind: try c.decode(Kind.self, forKey: .kind),
                  scope: try c.decode(Scope.self, forKey: .scope), auditFailed: try c.decode(Bool.self, forKey: .auditFailed),
                  retention: try c.decode(Retention.self, forKey: .retention))
        guard isValid else {
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "Invalid privacy recovery descriptor"))
        }
    }
}

extension PrivacyRecoveryEpisode {
    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(descriptor, forKey: .descriptor)
        try c.encode(publication, forKey: .publication)
        try c.encode(reason, forKey: .reason)
        try c.encode(reviewState, forKey: .reviewState)
        if let reviewedAt { try c.encode(reviewedAt, forKey: .reviewedAt) }
        else { try c.encodeNil(forKey: .reviewedAt) }
    }

    init(from decoder: Decoder) throws {
        let keys = try decoder.container(keyedBy: PrivacyRecoveryWireKey.self)
        let expected: Set<String> = ["descriptor", "publication", "reason", "review_state", "reviewed_at"]
        guard Set(keys.allKeys.map(\.stringValue)) == expected else {
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "Invalid privacy recovery episode fields"))
        }
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(descriptor: try c.decode(PrivacyRecoveryDescriptor.self, forKey: .descriptor),
                  publication: try c.decode(Publication.self, forKey: .publication),
                  reason: try c.decode(Reason.self, forKey: .reason), reviewState: try c.decode(ReviewState.self, forKey: .reviewState),
                  reviewedAt: try c.decodeIfPresent(String.self, forKey: .reviewedAt))
        guard isValid else {
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "Invalid privacy recovery episode"))
        }
    }
}

struct EffectiveReviewProjection: Equatable {
    enum Health: String { case complete, unavailable, incomplete }
    let items: [CommandemInbox.Item]
    let knownCount: Int
    let health: Health
    let warnings: [String]
    var isComplete: Bool { health == .complete }
    var countLabel: String { "\(knownCount)" + (isComplete ? "" : "+") }
    var statusText: String? {
        if isComplete { return nil }
        return warnings.first ?? "Inbox unavailable. Showing known items; the count is a lower bound."
    }
}

// One app-lifetime memory owner. No persistence, preferences, history, provider
// or poller is reachable here. A stop retires a stream; only an explicit epoch
// end removes the private records, including bounded reviewed tombstones.
@Observable
@MainActor
final class PrivacyRecoveryInboxStore {
    // The model explicitly refreshes its cross-scene notification badge after
    // a projection mutation. This callback performs no polling or OS delivery.
    @ObservationIgnored var onChange: (() -> Void)?
    struct LifetimeToken: Hashable, Sendable { fileprivate let id = UUID() }
    struct Registration: Equatable, Sendable {
        fileprivate let lifetime: LifetimeToken
        fileprivate let generation: UInt64
        let project: String
        let retention: PrivacyRecoveryDescriptor.Retention
    }
    enum ReviewResult {
        case confirmed(PrivacyRecoveryEpisode)
        case unavailable
        case unresolved
    }
    typealias ReviewReceiver = @MainActor (PrivacyRecoveryEpisode) async -> ReviewResult
    enum StatusResult {
        case confirmed(PrivacyRecoveryEpisode)
        case closed
        case unavailable
        case unresolved
    }
    typealias StatusReceiver = @MainActor (PrivacyRecoveryEpisode?) async -> StatusResult
    static let perChatLimit = 64
    static let appLimit = 256
    static let byteLimit = 256 * 1024
    static let capacityWarning = "Some privacy recovery items could not be retained in memory. Review coverage is incomplete."
    static let conflictWarning = "A privacy recovery identity conflicted with an existing item. Review coverage is incomplete."
    static let invalidWarning = "A privacy recovery item could not be validated. Review coverage is incomplete."

    private struct Lifetime {
        var generation: UInt64 = 0
        var registration: Registration?
        var warning: String?
    }
    private struct Entry {
        var owner: LifetimeToken?
        let item: CommandemInbox.Item
        var episode: PrivacyRecoveryEpisode
        let bytes: Int
        var observedPersistent = false
    }
    private var lifetimes: [LifetimeToken: Lifetime] = [:]
    private var entries: [String: Entry] = [:]
    private var persistentItems: [CommandemInbox.Item] = []
    private var snapshotHealth: EffectiveReviewProjection.Health = .unavailable
    private var snapshotSeen = false
    private var persistentWarning: String?
    private var reviewing: Set<String> = []
    private(set) var mutationUnresolved = false
    private var unknownReview: PrivacyRecoveryEpisode?
    private var reviewHoldGeneration: UInt64 = 0
    private(set) var checkingReviewStatus = false
    var pendingReviewEpisode: PrivacyRecoveryEpisode? { unknownReview }

    func openLifetime() -> LifetimeToken {
        let token = LifetimeToken()
        lifetimes[token] = Lifetime()
        return token
    }

    func register(_ token: LifetimeToken, project: String,
                  retention: PrivacyRecoveryDescriptor.Retention) -> Registration? {
        guard var lifetime = lifetimes[token], lifetime.generation < UInt64.max else { return nil }
        lifetime.generation += 1
        let registration = Registration(lifetime: token, generation: lifetime.generation,
                                        project: project, retention: retention)
        lifetime.registration = registration
        lifetimes[token] = lifetime
        return registration
    }

    func retire(_ registration: Registration) {
        guard lifetimes[registration.lifetime]?.registration == registration else { return }
        lifetimes[registration.lifetime]?.registration = nil
    }

    func endLifetime(_ token: LifetimeToken) {
        defer { onChange?() }
        if let unknownReview, unknownReview.descriptor.retention == .ephemeral,
           entries[unknownReview.descriptor.id]?.owner == token { self.unknownReview = nil }
        lifetimes.removeValue(forKey: token)
        // A Standard mutation already admitted to its finite worker is now
        // app-owned until its outcome is reconciled, even if its chat closes.
        for id in Array(entries.keys) where entries[id]?.owner == token && reviewing.contains(id)
            && entries[id]?.episode.descriptor.retention == .standard {
            entries[id]?.owner = nil
        }
        entries = entries.filter { $0.value.owner != token }
        // An unknown worker retains its process-scoped mutation hold even when
        // the owning private epoch closes. Closing is never proof of reaping.
    }

    func coverageWarning(for token: LifetimeToken) -> String? { lifetimes[token]?.warning }

    func rejectPayload(registration: Registration) {
        guard lifetimes[registration.lifetime]?.registration == registration else { return }
        lifetimes[registration.lifetime]?.warning = Self.invalidWarning
        onChange?()
    }

    @discardableResult
    func receive(_ episode: PrivacyRecoveryEpisode, item: CommandemInbox.Item?, registration: Registration) -> Bool {
        guard lifetimes[registration.lifetime]?.registration == registration else { return false }
        defer { onChange?() }
        guard let item, Self.recoveryBindingIsValid(item, episode: episode),
              episode.descriptor.project == registration.project,
              registration.retention != .ephemeral || episode.descriptor.retention == .ephemeral else {
            lifetimes[registration.lifetime]?.warning = Self.invalidWarning
            return false
        }
        let id = episode.descriptor.id
        if let existing = entries[id] {
            guard existing.episode.descriptor == episode.descriptor else {
                lifetimes[registration.lifetime]?.warning = Self.conflictWarning
                return false
            }
            // Reviewed tombstones never accept a repeated unreviewed event.
            return true
        }
        if let persisted = persistentItems.first(where: { $0.recovery?.descriptor.id == id })?.recovery {
            guard persisted.descriptor == episode.descriptor else {
                lifetimes[registration.lifetime]?.warning = Self.conflictWarning
                return false
            }
            return true
        }
        guard let bytes = Self.retainedBytes(item: item, episode: episode) else {
            lifetimes[registration.lifetime]?.warning = Self.capacityWarning
            return false
        }
        guard entries.count < Self.appLimit,
              entries.values.filter({ $0.owner == registration.lifetime }).count < Self.perChatLimit,
              entries.values.reduce(0, { $0 + $1.bytes }) + bytes <= Self.byteLimit else {
            lifetimes[registration.lifetime]?.warning = Self.capacityWarning
            return false
        }
        entries[id] = Entry(owner: registration.lifetime, item: item, episode: episode, bytes: bytes)
        return true
    }

    @discardableResult
    func accept(_ result: CommandemInbox.FetchResult) -> Bool {
        defer { onChange?() }
        switch result {
        case .unavailable:
            snapshotHealth = .unavailable
            return false
        case .report(let report):
            guard report.isComplete else { snapshotHealth = .unavailable; return false }
            var identities: Set<String> = []
            for item in report.items {
                guard identities.insert(item.id).inserted else { snapshotHealth = .unavailable; return false }
                if let recovery = item.recovery {
                    guard Self.recoveryBindingIsValid(item, episode: recovery), Self.retainedBytes(item: item, episode: recovery) != nil,
                          recovery.descriptor.retention == .standard, recovery.publication == .saved else {
                        snapshotHealth = .unavailable; return false
                    }
                    if let existing = entries[recovery.descriptor.id], existing.episode.descriptor != recovery.descriptor {
                        persistentWarning = Self.conflictWarning
                        snapshotHealth = .unavailable
                        return false
                    }
                }
            }
            persistentItems = report.items
            snapshotSeen = true
            snapshotHealth = .complete
            let recoveryIDs = Set(report.items.compactMap { $0.recovery?.descriptor.id })
            // A confirmed Standard receipt with no native chat owner only
            // needs a tombstone until a complete canonical read reconciles it.
            entries = entries.filter {
                !($0.value.owner == nil && $0.value.episode.reviewState == .reviewed && !recoveryIDs.contains($0.key))
            }
            for item in report.items {
                if let recovery = item.recovery { entries[recovery.descriptor.id]?.observedPersistent = true }
            }
            return true
        }
    }

    var projection: EffectiveReviewProjection {
        var byID: [String: CommandemInbox.Item] = [:]
        for item in persistentItems where item.recovery?.reviewState != .reviewed {
            if let recovery = item.recovery, entries[recovery.descriptor.id]?.episode.reviewState == .reviewed { continue }
            byID[item.id] = item
        }
        for entry in entries.values where entry.episode.reviewState == .unreviewed
            && (!entry.observedPersistent || reviewing.contains(entry.episode.descriptor.id)
                || unknownReview?.descriptor.id == entry.episode.descriptor.id) {
            let item = entry.item
            if byID[item.id] == nil { byID[item.id] = item }
        }
        var warnings = Array(Set(lifetimes.values.compactMap(\.warning))).sorted()
        if let persistentWarning { warnings.append(persistentWarning) }
        if mutationUnresolved { warnings.append("A privacy recovery review has an unknown outcome. The item remains until confirmed.") }
        let items = byID.values.sorted { $0.urgency == $1.urgency ? $0.id < $1.id : $0.urgency > $1.urgency }
        let health: EffectiveReviewProjection.Health = warnings.isEmpty ? snapshotHealth : .incomplete
        return EffectiveReviewProjection(items: items, knownCount: items.count, health: health, warnings: warnings)
    }

    var hasSnapshot: Bool { snapshotSeen }
    var knownRecoveryIDs: Set<String> {
        Set(entries.keys).union(persistentItems.compactMap { $0.recovery?.descriptor.id })
    }
    func removeOrdinaryItem(id: String) {
        defer { onChange?() }
        persistentItems.removeAll { $0.id == id && $0.recovery == nil }
    }

    // The Go reducer owns the transition. Native only validates the receipt
    // against its still-open epoch; failed/stale output never removes a row.
    func review(_ id: String, receiver: ReviewReceiver) async -> Bool {
        guard !mutationUnresolved, !reviewing.contains(id),
              let item = projection.items.first(where: { $0.recovery?.descriptor.id == id }),
              let original = item.recovery else { return false }
        defer { onChange?() }
        // Reserve the canonical row before a mutation begins. Inbox omits
        // reviewed records; an empty poll cannot acknowledge an unknown write.
        let reserved = entries[id] == nil
        if reserved {
            guard let bytes = Self.retainedBytes(item: item, episode: original), entries.count < Self.appLimit,
                  entries.values.reduce(0, { $0 + $1.bytes }) + bytes <= Self.byteLimit else { return false }
            entries[id] = Entry(owner: nil, item: item, episode: original, bytes: bytes, observedPersistent: true)
        }
        let owner = entries[id]?.owner
        reviewing.insert(id)
        let result = await receiver(original)
        reviewing.remove(id)
        switch result {
        case .unavailable:
            if reserved { entries.removeValue(forKey: id) }
            return false
        case .unresolved:
            mutationUnresolved = true
            reviewHoldGeneration &+= 1
            unknownReview = original.descriptor.retention == .standard || owner.flatMap({ lifetimes[$0] }) != nil ? original : nil
            if original.descriptor.retention == .standard {
                entries[id]?.owner = nil
                entries[id]?.observedPersistent = false
            }
            return false
        case .confirmed(let updated):
            guard updated.confirmsReview(of: original) else { return false }
            if original.descriptor.retention == .ephemeral {
                guard let owner, lifetimes[owner] != nil, entries[id]?.owner == owner,
                      entries[id]?.episode == original else { return false }
                entries[id]?.episode = updated
            } else {
                if var entry = entries[id] { entry.episode = updated; entries[id] = entry }
                else { return false }
                persistentItems.removeAll { $0.recovery?.descriptor.id == id }
            }
            return true
        }
    }

    // Explicit exact-ID reconciliation only; time, EOF and closing a tab do
    // not release an unresolved mutation. The transport owns terminal Wait.
    func reconcileReview(_ confirmed: PrivacyRecoveryEpisode, workerTerminal: Bool) -> Bool {
        guard workerTerminal, let original = unknownReview, confirmed.confirmsReview(of: original) else { return false }
        defer { onChange?() }
        let id = confirmed.descriptor.id
        if var entry = entries[id], entry.episode.descriptor == confirmed.descriptor {
            entry.episode = confirmed; entries[id] = entry
        }
        persistentItems.removeAll { $0.recovery?.descriptor.id == id }
        unknownReview = nil
        mutationUnresolved = false
        reviewHoldGeneration &+= 1
        return true
    }

    func reconcileUnreviewed(_ confirmed: PrivacyRecoveryEpisode, workerTerminal: Bool) -> Bool {
        guard workerTerminal, let original = unknownReview, confirmed.isValid,
              confirmed == original, confirmed.reviewState == .unreviewed else { return false }
        defer { onChange?() }
        if confirmed.descriptor.retention == .ephemeral {
            guard let entry = entries[confirmed.descriptor.id], let owner = entry.owner,
                  lifetimes[owner] != nil, entry.episode == original else { return false }
        }
        entries[confirmed.descriptor.id]?.observedPersistent = false
        // Canonical proof of an unchanged record releases the mutation hold,
        // never the notice. A later Reviewed is another explicit user action.
        unknownReview = nil
        mutationUnresolved = false
        reviewHoldGeneration &+= 1
        return true
    }

    func reconcileClosedReviewWorker(workerTerminal: Bool) -> Bool {
        guard workerTerminal, mutationUnresolved, unknownReview == nil else { return false }
        defer { onChange?() }
        mutationUnresolved = false
        reviewHoldGeneration &+= 1
        return true
    }

    func checkReviewStatus(receiver: StatusReceiver) async -> Bool {
        guard mutationUnresolved, !checkingReviewStatus else { return false }
        checkingReviewStatus = true
        let generation = reviewHoldGeneration
        let original = unknownReview
        let result = await receiver(original)
        checkingReviewStatus = false
        guard mutationUnresolved, generation == reviewHoldGeneration else { return false }
        switch result {
        case .unavailable, .unresolved: return false
        case .closed: return reconcileClosedReviewWorker(workerTerminal: true)
        case .confirmed(let episode):
            guard let original, episode == original || episode.confirmsReview(of: original) else { return false }
            if original.descriptor.retention == .ephemeral, unknownReview == nil {
                return reconcileClosedReviewWorker(workerTerminal: true)
            }
            if episode.reviewState == .reviewed { return reconcileReview(episode, workerTerminal: true) }
            return reconcileUnreviewed(episode, workerTerminal: true)
        }
    }

    private static func recoveryBindingIsValid(_ item: CommandemInbox.Item, episode: PrivacyRecoveryEpisode) -> Bool {
        episode.isValid && item.recovery == episode && item.kind == "blocked" && !item.notify
            && item.project == episode.descriptor.project && item.ref == episode.descriptor.id
            && item.episode == episode.descriptor.id
    }

    private static func retainedBytes(item: CommandemInbox.Item, episode: PrivacyRecoveryEpisode) -> Int? {
        guard let presentation = try? JSONEncoder().encode([item.title, item.detail ?? "", item.action, item.episode,
                  item.project, item.ref, item.url ?? "", item.age ?? "", item.node ?? ""]), presentation.count <= 4096,
              let descriptor = try? JSONEncoder().encode(episode) else { return nil }
        return presentation.count + descriptor.count
    }

}
