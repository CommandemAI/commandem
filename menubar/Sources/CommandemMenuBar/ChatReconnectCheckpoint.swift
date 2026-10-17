import Foundation
import CryptoKit

// Inactive adoption prerequisite: no application transport or reducer is wired here.
// The snapshot must contain complete reducer state AND its command outbox.
// This file supplies no filesystem writer and cannot certify disk durability.
struct ChatReconnectCheckpoint: Sendable, Equatable {
    struct Payload: Codable, Sendable, Equatable {
        let version: Int
        let scope: String
        let epoch: String
        let offset: UInt64
        let snapshot: Data
    }
    struct Envelope: Codable { let payload: Payload; let digest: String }
    struct Receipt: Sendable, Equatable {
        let scope: String
        let epoch: String
        let offset: UInt64
        let digest: String
    }
    let payload: Payload
    let digest: String

    enum Refusal: Error, Equatable {
        case invalidLimit, invalidIdentity, oversized, malformed, wrongVersion
        case wrongScope, wrongEpoch, changedDigest, noncontiguous, busy
        case reloadRequired, unmatchedCommitReceipt, privateRetentionRefused, directoryBindingChanged
    }

    static func canonical(_ payload: Payload) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(payload)
    }
    static func hash(_ bytes: Data) -> String {
        SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
    }
    static func checkIdentity(scope: String, epoch: String) throws {
        guard scope.utf8.count == 64,
              scope.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              !epoch.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              epoch.utf8.count <= 256 else { throw Refusal.invalidIdentity }
    }
    static func make(scope: String, epoch: String, offset: UInt64,
                     snapshot: Data, maximumSnapshotBytes: Int) throws -> Self {
        guard maximumSnapshotBytes > 0 else { throw Refusal.invalidLimit }
        try checkIdentity(scope: scope, epoch: epoch)
        guard snapshot.count <= maximumSnapshotBytes else { throw Refusal.oversized }
        let payload = Payload(version: 1, scope: scope, epoch: epoch,
                              offset: offset, snapshot: snapshot)
        return Self(payload: payload, digest: hash(try canonical(payload)))
    }
    func encoded(maximumFileBytes: Int) throws -> Data {
        guard maximumFileBytes > 0 else { throw Refusal.invalidLimit }
        let bytes = try JSONEncoder().encode(Envelope(payload: payload, digest: digest))
        guard bytes.count <= maximumFileBytes else { throw Refusal.oversized }
        return bytes
    }
    static func restore(_ bytes: Data, scope: String, epoch: String,
                        maximumFileBytes: Int, maximumSnapshotBytes: Int) throws -> Self {
        guard maximumFileBytes > 0, maximumSnapshotBytes > 0 else { throw Refusal.invalidLimit }
        guard bytes.count <= maximumFileBytes else { throw Refusal.oversized }
        let envelope: Envelope
        do { envelope = try JSONDecoder().decode(Envelope.self, from: bytes) }
        catch { throw Refusal.malformed }
        guard envelope.payload.version == 1 else { throw Refusal.wrongVersion }
        guard envelope.payload.scope == scope else { throw Refusal.wrongScope }
        guard envelope.payload.epoch == epoch else { throw Refusal.wrongEpoch }
        let rebuilt = try make(scope: scope, epoch: epoch, offset: envelope.payload.offset,
                               snapshot: envelope.payload.snapshot,
                               maximumSnapshotBytes: maximumSnapshotBytes)
        guard rebuilt.digest == envelope.digest else { throw Refusal.changedDigest }
        return rebuilt
    }
    var receipt: Receipt {
        Receipt(scope: payload.scope, epoch: payload.epoch,
                offset: payload.offset, digest: digest)
    }
}

// A successful commit port must mean the exact bytes and directory entry are
// durably committed, with the expected previous receipt compared under the
// same store lock as replacement. An exception is unresolved, not evidence
// nothing changed. nil previous means expected file absence, never overwrite-any.
// The transport ACK port must be scoped to the same authenticated proxy epoch.
actor ChatReconnectCheckpointFence {
    typealias Checkpoint = ChatReconnectCheckpoint
    typealias Commit = @Sendable (Data, Checkpoint.Receipt?, Checkpoint.Receipt) async throws -> Checkpoint.Receipt
    typealias Acknowledge = @Sendable (UInt64) async throws -> Void
    typealias ConfirmDirectoryBinding = @Sendable () async throws -> Void
    private let scope: String
    private let epoch: String
    private let maximumFileBytes: Int
    private let maximumSnapshotBytes: Int
    private let commit: Commit
    private let acknowledge: Acknowledge
    private let confirmDirectoryBinding: ConfirmDirectoryBinding
    private var durable: Checkpoint?
    private var operationInFlight = false
    private var storageUnresolved = false

    init(scope: String, epoch: String, privacyMode: PrivacyMode, effectiveIncognito: Bool,
         maximumFileBytes: Int, maximumSnapshotBytes: Int, restored: Data? = nil,
         commit: @escaping Commit, acknowledge: @escaping Acknowledge,
         confirmDirectoryBinding: @escaping ConfirmDirectoryBinding) throws {
        guard privacyMode == .standard, !effectiveIncognito else {
            throw Checkpoint.Refusal.privateRetentionRefused
        }
        try Checkpoint.checkIdentity(scope: scope, epoch: epoch)
        guard maximumFileBytes > 0, maximumSnapshotBytes > 0 else {
            throw Checkpoint.Refusal.invalidLimit
        }
        self.scope = scope; self.epoch = epoch
        self.maximumFileBytes = maximumFileBytes
        self.maximumSnapshotBytes = maximumSnapshotBytes
        self.commit = commit; self.acknowledge = acknowledge
        self.confirmDirectoryBinding = confirmDirectoryBinding
        if let restored {
            durable = try Checkpoint.restore(restored, scope: scope, epoch: epoch,
                maximumFileBytes: maximumFileBytes, maximumSnapshotBytes: maximumSnapshotBytes)
        }
    }
    var durableOffset: UInt64 { durable?.payload.offset ?? 0 }
    var requiresReload: Bool { storageUnresolved }

    // Receipt acknowledgment may fail after durable state advances. That is
    // retained progress; retryCommittedAcknowledgement never reapplies events.
    func checkpoint(sequences: [UInt64], snapshot: Data) async throws {
        guard !storageUnresolved else { throw Checkpoint.Refusal.reloadRequired }
        guard !operationInFlight else { throw Checkpoint.Refusal.busy }
        let previous = durableOffset
        guard previous < UInt64.max, sequences.first == previous + 1 else {
            throw Checkpoint.Refusal.noncontiguous
        }
        var preceding = previous
        for sequence in sequences {
            guard preceding < UInt64.max, sequence == preceding + 1 else {
                throw Checkpoint.Refusal.noncontiguous
            }
            preceding = sequence
        }
        let next = try Checkpoint.make(scope: scope, epoch: epoch, offset: preceding,
            snapshot: snapshot, maximumSnapshotBytes: maximumSnapshotBytes)
        let encoded = try next.encoded(maximumFileBytes: maximumFileBytes)
        operationInFlight = true
        defer { operationInFlight = false }
        do {
            let receipt = try await commit(encoded, durable?.receipt, next.receipt)
            guard receipt == next.receipt else {
                throw Checkpoint.Refusal.unmatchedCommitReceipt
            }
        } catch {
            storageUnresolved = true
            throw error
        }
        durable = next
        try Task.checkCancellation()
        try await checkAcknowledgementDirectory()
        try Task.checkCancellation()
        try await acknowledge(preceding)
    }

    // A successful write to an old held directory descriptor is insufficient
    // when a relaunch resolves the canonical path to a replacement directory.
    // Writer receipt and this ACK-boundary check both verify that binding.
    // This recheck is not atomic with a hostile external rename or ACK send.
    private func checkAcknowledgementDirectory() async throws {
        do { try await confirmDirectoryBinding() }
        catch {
            storageUnresolved = true
            throw error
        }
    }

    func retryCommittedAcknowledgement() async throws {
        guard !storageUnresolved else { throw Checkpoint.Refusal.reloadRequired }
        guard !operationInFlight else { throw Checkpoint.Refusal.busy }
        guard let durable else { return }
        operationInFlight = true
        defer { operationInFlight = false }
        try Task.checkCancellation()
        try await checkAcknowledgementDirectory()
        try Task.checkCancellation()
        try await acknowledge(durable.payload.offset)
    }
}
