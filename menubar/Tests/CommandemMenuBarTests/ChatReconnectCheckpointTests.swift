import XCTest
@testable import CommandemMenuBar

// Actor/codec controls first qualified in an isolated native package.
// Physical writer tests separately qualify the real filesystem boundary.
@MainActor
final class ChatReconnectCheckpointTests: XCTestCase {
    typealias Checkpoint = ChatReconnectCheckpoint
    private let scope = String(repeating: "a", count: 64)
    private let epoch = "synthetic-proxy-epoch"
    private enum SyntheticFailure: Error { case commit, acknowledgement }

    actor Ports {
        struct Observed: Sendable {
            let committedBytes: [Data]
            let acknowledgements: [UInt64]
            let bindingChecks: Int
        }
        private var committedBytes: [Data] = []
        private var acknowledgements: [UInt64] = []
        private var bindingChecks = 0
        private let failBinding: Bool
        private var releaseContinuation: CheckedContinuation<Void, Never>?
        private let hold: Bool
        private let failCommit: Bool
        private let changedReceipt: Bool
        private var failNextAcknowledgement: Bool
        private let entered: @Sendable () -> Void

        init(hold: Bool = false, failCommit: Bool = false,
             changedReceipt: Bool = false, failFirstAcknowledgement: Bool = false,
             failBinding: Bool = false,
             entered: @escaping @Sendable () -> Void = {}) {
            self.hold = hold; self.failCommit = failCommit; self.failBinding = failBinding
            self.changedReceipt = changedReceipt
            self.failNextAcknowledgement = failFirstAcknowledgement
            self.entered = entered
        }
        func commit(_ bytes: Data, previous: Checkpoint.Receipt?, expected: Checkpoint.Receipt) async throws -> Checkpoint.Receipt {
            committedBytes.append(bytes)
            // Publish readiness only after the release continuation exists.
            // This prevents release-before-registration from stranding a test.
            if hold {
                await withCheckedContinuation { continuation in
                    releaseContinuation = continuation
                    entered()
                }
            } else { entered() }
            if failCommit { throw SyntheticFailure.commit }
            if changedReceipt {
                return .init(scope: expected.scope, epoch: expected.epoch,
                             offset: expected.offset, digest: expected.digest + "-changed")
            }
            return expected
        }
        func release() {
            let continuation = releaseContinuation
            releaseContinuation = nil
            continuation?.resume()
        }
        func acknowledge(_ offset: UInt64) throws {
            acknowledgements.append(offset)
            if failNextAcknowledgement {
                failNextAcknowledgement = false
                throw SyntheticFailure.acknowledgement
            }
        }
        func confirmBinding() throws {
            bindingChecks += 1
            if failBinding { throw Checkpoint.Refusal.directoryBindingChanged }
        }
        func observed() -> Observed {
            Observed(committedBytes: committedBytes, acknowledgements: acknowledgements, bindingChecks: bindingChecks)
        }
    }
    private func fence(_ ports: Ports, restored: Data? = nil) throws -> ChatReconnectCheckpointFence {
        try .init(scope: scope, epoch: epoch, privacyMode: .standard, effectiveIncognito: false,
                  maximumFileBytes: 8192,
                  maximumSnapshotBytes: 4096, restored: restored,
                  commit: { try await ports.commit($0, previous: $1, expected: $2) },
                  acknowledge: { try await ports.acknowledge($0) },
                  confirmDirectoryBinding: { try await ports.confirmBinding() })
    }

    func testHeldCommitDoesNotAckOrPermitAConcurrentCheckpoint() async throws {
        let entered = expectation(description: "real commit port suspended")
        let ports = Ports(hold: true, entered: { entered.fulfill() })
        let subject = try fence(ports)
        let pending = Task { try await subject.checkpoint(sequences: [1, 2], snapshot: Data("full-state-and-outbox".utf8)) }
        await fulfillment(of: [entered], timeout: 2)
        let before = await ports.observed()
        XCTAssertEqual(before.committedBytes.count, 1)
        XCTAssertTrue(before.acknowledgements.isEmpty)
        let beforeOffset = await subject.durableOffset
        XCTAssertEqual(beforeOffset, 0)
        do {
            try await subject.checkpoint(sequences: [1], snapshot: Data())
            XCTFail("concurrent checkpoint bypassed the in-flight fence")
        } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .busy) }
        await ports.release()
        try await pending.value
        let after = await ports.observed()
        XCTAssertEqual(after.acknowledgements, [2])
        let restored = try Checkpoint.restore(try XCTUnwrap(after.committedBytes.first),
            scope: scope, epoch: epoch, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)
        XCTAssertEqual(restored.payload.offset, 2)
        XCTAssertEqual(restored.payload.snapshot, Data("full-state-and-outbox".utf8))
        // Required mutation control: ACK-before-commit must fail the observed
        // no-ACK assertion while the same real commit port is held.
    }

    func testFailedOrMismatchedCommitRequiresReloadAndNeverAcks() async throws {
        for changedReceipt in [false, true] {
            let ports = Ports(failCommit: !changedReceipt, changedReceipt: changedReceipt)
            let subject = try fence(ports)
            do {
                try await subject.checkpoint(sequences: [1], snapshot: Data("state".utf8))
                XCTFail("unconfirmed commit was admitted")
            } catch {
                if changedReceipt { XCTAssertEqual(error as? Checkpoint.Refusal, .unmatchedCommitReceipt) }
                else { XCTAssertTrue(error is SyntheticFailure) }
            }
            let unresolved = await subject.requiresReload
            XCTAssertTrue(unresolved)
            do {
                try await subject.checkpoint(sequences: [1], snapshot: Data("retry".utf8))
                XCTFail("unresolved disk outcome allowed overwrite")
            } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .reloadRequired) }
            let calls = await ports.observed()
            XCTAssertEqual(calls.committedBytes.count, 1)
            XCTAssertTrue(calls.acknowledgements.isEmpty)
        }
    }

    func testLostAcknowledgementRetainsCommitAndRetriesWithoutReapplying() async throws {
        let ports = Ports(failFirstAcknowledgement: true)
        let subject = try fence(ports)
        do {
            try await subject.checkpoint(sequences: [1, 2], snapshot: Data("durable".utf8))
            XCTFail("lost ACK response was hidden")
        } catch { XCTAssertTrue(error is SyntheticFailure) }
        let offset = await subject.durableOffset
        XCTAssertEqual(offset, 2)
        let unresolved = await subject.requiresReload
        XCTAssertFalse(unresolved)
        try await subject.retryCommittedAcknowledgement()
        let calls = await ports.observed()
        XCTAssertEqual(calls.committedBytes.count, 1)
        XCTAssertEqual(calls.acknowledgements, [2, 2])
    }

    func testGappedReorderedDuplicateOrEmptyBatchNeverReachesPorts() async throws {
        for batch: [UInt64] in [[], [0], [2], [1, 3], [1, 1], [2, 1]] {
            let ports = Ports()
            let subject = try fence(ports)
            do {
                try await subject.checkpoint(sequences: batch, snapshot: Data())
                XCTFail("noncontiguous event prefix admitted")
            } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .noncontiguous) }
            let calls = await ports.observed()
            XCTAssertTrue(calls.committedBytes.isEmpty)
            XCTAssertTrue(calls.acknowledgements.isEmpty)
        }
    }

    func testChangedDirectoryBindingBlocksNewAndRetriedAcknowledgement() async throws {
        for restored in [false, true] {
            let ports = Ports(failBinding: true)
            let initial = try Checkpoint.make(scope: scope, epoch: epoch, offset: 1,
                snapshot: Data("old-directory-state".utf8), maximumSnapshotBytes: 4096)
            let bytes = restored ? try initial.encoded(maximumFileBytes: 8192) : nil
            let subject = try fence(ports, restored: bytes)
            do {
                if restored { try await subject.retryCommittedAcknowledgement() }
                else { try await subject.checkpoint(sequences: [1], snapshot: Data("state".utf8)) }
                XCTFail("directory path rebind allowed ACK from old directory receipt")
            } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .directoryBindingChanged) }
            let unresolved = await subject.requiresReload
            XCTAssertTrue(unresolved)
            let calls = await ports.observed()
            XCTAssertEqual(calls.bindingChecks, 1)
            XCTAssertTrue(calls.acknowledgements.isEmpty)
            XCTAssertEqual(calls.committedBytes.count, restored ? 0 : 1)
        }
        // This port-level control requires a separate real-FS opposite:
        // held old-dirFD write succeeds after ancestor replacement, yet canonical
        // reload sees another root and ACK must remain absent. It is not run here.
    }

    func testByteCapsRefuseBeforeAnyCommitOrAcknowledgement() async throws {
        let ports = Ports()
        let subject = try fence(ports)
        do {
            try await subject.checkpoint(sequences: [1], snapshot: Data(repeating: 0, count: 4097))
            XCTFail("oversized snapshot reached persistence")
        } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .oversized) }
        let calls = await ports.observed()
        XCTAssertTrue(calls.committedBytes.isEmpty)
        XCTAssertTrue(calls.acknowledgements.isEmpty)
    }

    func testPrivateAndMixedIncognitoCannotConstructRetentionFence() async throws {
        let ports = Ports()
        for (mode, incognito): (PrivacyMode, Bool) in [(.incognito, false), (.strict, false), (.standard, true)] {
            XCTAssertThrowsError(try ChatReconnectCheckpointFence(
                scope: scope, epoch: epoch, privacyMode: mode, effectiveIncognito: incognito,
                maximumFileBytes: 8192, maximumSnapshotBytes: 4096,
                commit: { try await ports.commit($0, previous: $1, expected: $2) },
                acknowledge: { try await ports.acknowledge($0) },
                  confirmDirectoryBinding: { try await ports.confirmBinding() })) {
                XCTAssertEqual($0 as? Checkpoint.Refusal, .privateRetentionRefused)
            }
        }
        let calls = await ports.observed()
        XCTAssertTrue(calls.committedBytes.isEmpty)
        XCTAssertTrue(calls.acknowledgements.isEmpty)
    }

    func testRestoreRefusesWrongScopeEpochVersionDigestAndOversize() throws {
        let value = try Checkpoint.make(scope: scope, epoch: epoch, offset: 2,
                                       snapshot: Data("full-state".utf8), maximumSnapshotBytes: 4096)
        let bytes = try value.encoded(maximumFileBytes: 8192)
        XCTAssertThrowsError(try Checkpoint.restore(bytes, scope: String(repeating: "b", count: 64),
            epoch: epoch, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
            XCTAssertEqual($0 as? Checkpoint.Refusal, .wrongScope)
        }
        XCTAssertThrowsError(try Checkpoint.restore(bytes, scope: scope, epoch: "other-epoch",
            maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
            XCTAssertEqual($0 as? Checkpoint.Refusal, .wrongEpoch)
        }
        let altered = Checkpoint.Envelope(payload: value.payload, digest: "changed")
        XCTAssertThrowsError(try Checkpoint.restore(try JSONEncoder().encode(altered), scope: scope,
            epoch: epoch, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
            XCTAssertEqual($0 as? Checkpoint.Refusal, .changedDigest)
        }
        let wrongVersion = Checkpoint.Payload(version: 2, scope: scope, epoch: epoch,
                                              offset: 2, snapshot: Data())
        XCTAssertThrowsError(try Checkpoint.restore(try JSONEncoder().encode(
            Checkpoint.Envelope(payload: wrongVersion, digest: "unused")), scope: scope,
            epoch: epoch, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
            XCTAssertEqual($0 as? Checkpoint.Refusal, .wrongVersion)
        }
        XCTAssertThrowsError(try Checkpoint.restore(bytes, scope: scope, epoch: epoch,
            maximumFileBytes: 1, maximumSnapshotBytes: 4096)) {
            XCTAssertEqual($0 as? Checkpoint.Refusal, .oversized)
        }
    }

    func testRestoredOffsetCannotReapplyAnAlreadyCheckpointedEvent() async throws {
        let checkpoint = try Checkpoint.make(scope: scope, epoch: epoch, offset: 2,
            snapshot: Data("reducer-and-outbox".utf8), maximumSnapshotBytes: 4096)
        let ports = Ports()
        let subject = try fence(ports, restored: checkpoint.encoded(maximumFileBytes: 8192))
        do {
            try await subject.checkpoint(sequences: [2], snapshot: Data("reapplied".utf8))
            XCTFail("replayed event overwrote durable state")
        } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .noncontiguous) }
        try await subject.checkpoint(sequences: [3], snapshot: Data("next".utf8))
        let calls = await ports.observed()
        XCTAssertEqual(calls.committedBytes.count, 1)
        XCTAssertEqual(calls.acknowledgements, [3])
    }
}
