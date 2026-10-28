// EXTERNAL DETERMINISTIC CANDIDATE CONTROLS ONLY: UNCOMPILED / UNRUN.
import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
private final class PendingReloadClock: SettingsAutosaveScheduling {
    private struct Job { let due: Int64; let action: @MainActor () -> Void; var cancelled = false }
    private var now: Int64 = 0, nextID = 0
    private var jobs: [Int: Job] = [:]
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
        nextID += 1; let id = nextID
        jobs[id] = Job(due: now + Int64((delay * 1_000_000_000).rounded()), action: action)
        return SettingsAutosaveCancellation { [weak self] in self?.jobs[id]?.cancelled = true }
    }
    func deliverCancelled() {
        let cancelled = jobs.filter { $0.value.cancelled }
        cancelled.keys.forEach { jobs.removeValue(forKey: $0) }
        cancelled.keys.sorted().forEach { cancelled[$0]?.action() }
    }
    func advanceTo400ms() {
        now = 400_000_000
        while let id = jobs.filter({ !$0.value.cancelled && $0.value.due <= now }).keys.sorted().first {
            let job = jobs.removeValue(forKey: id)!
            job.action()
        }
    }
}

@MainActor
private final class PendingReloadProbe {
    enum Invalid: Error { case fixture }
    enum Value: String { case old, pending, newer }
    enum Event: String {
        case editedPending, editedNewer, reloadRequested, clock400
        case readOld, readPending, readNewer, readOldHeld, reloadReadReleased
        case validationPending, validationPendingHeld, validationNewer, validationReleased
        case publishPending, publishNewer, runtimeRead, applyRuntime, baselineAccepted
        case reloadAccepted, reloadRefused, unexpected
    }
    var value: Value = .old
    var log: [Event] = [], validations: [Value] = [], publications: [Value] = []
    var readCount = 0, runtimeCount = 0, applyCount = 0, baselineCount = 0
    var holdFirstRead = false, holdPendingValidation = false
    private var closed = false
    var onReadHeld: (() -> Void)?, onValidationHeld: (() -> Void)?
    private(set) var readWaiter: CheckedContinuation<SettingsFileObservation, Error>?
    private(set) var validationWaiter: CheckedContinuation<SettingsFileDraftValidation, Never>?
    private var readSnapshot: SettingsFileObservation?
    var observation: SettingsFileObservation { .regular(bytes: Data(value.rawValue.utf8), version: Data()) }

    func releaseRead() throws {
        guard let waiter = readWaiter, let snapshot = readSnapshot else { throw Invalid.fixture }
        readWaiter = nil; readSnapshot = nil; log.append(.reloadReadReleased)
        waiter.resume(returning: snapshot)
    }
    func releaseValidation() throws {
        guard let waiter = validationWaiter else { throw Invalid.fixture }
        validationWaiter = nil; log.append(.validationReleased); waiter.resume(returning: .valid)
    }
    func closeAndReleaseUnfinishedAsInvalid() {
        // Fence future dependency entry BEFORE resuming installed continuations.
        // A late request after failed admission must never install another hold.
        closed = true
        if let waiter = readWaiter {
            readWaiter = nil; readSnapshot = nil; waiter.resume(throwing: Invalid.fixture)
        }
        if let waiter = validationWaiter {
            validationWaiter = nil; waiter.resume(returning: .rejected(.validationUnavailable))
        }
    }
    func dependencies() -> SettingsFileAutosaveDependencies {
        .init(validate: { [self] text in
            guard !closed else { return .rejected(.validationUnavailable) }
            guard let token = Value(rawValue: text), token != .old else {
                log.append(.unexpected); return .rejected(.invalidTOML)
            }
            validations.append(token)
            if token == .pending && holdPendingValidation {
                log.append(.validationPendingHeld)
                return await withCheckedContinuation { continuation in
                    validationWaiter = continuation; onValidationHeld?()
                }
            }
            log.append(token == .pending ? .validationPending : .validationNewer)
            return .valid
        }, read: { [self] in
            guard !closed else { throw Invalid.fixture }
            readCount += 1
            if readCount == 1 && holdFirstRead {
                guard value == .old else { log.append(.unexpected); throw Invalid.fixture }
                log.append(.readOldHeld); readSnapshot = observation
                return try await withCheckedThrowingContinuation { continuation in
                    readWaiter = continuation; onReadHeld?()
                }
            }
            switch value {
            case .old: log.append(.readOld)
            case .pending: log.append(.readPending)
            case .newer: log.append(.readNewer)
            }
            return observation
        }, publish: { [self] expected, bytes in
            guard !closed else { throw Invalid.fixture }
            guard expected.bytes == observation.bytes,
                  let token = Value(rawValue: String(decoding: bytes, as: UTF8.self)), token != .old else {
                log.append(.unexpected); throw Invalid.fixture
            }
            value = token; publications.append(token)
            log.append(token == .pending ? .publishPending : .publishNewer)
            return observation
        }, refetchRuntime: { [self] in
            guard !closed else { throw Invalid.fixture }
            runtimeCount += 1; log.append(.runtimeRead)
            return Data("{\"settings\":{}}".utf8)
        }, applyRuntimeJSON: { [self] data in
            guard !closed else { throw Invalid.fixture }
            guard data == Data("{\"settings\":{}}".utf8) else { log.append(.unexpected); throw Invalid.fixture }
            applyCount += 1; log.append(.applyRuntime); return SavedSettingsAdoption()
        })
    }
    func baseline(_ data: Data) {
        if data != Data("{\"settings\":{}}".utf8) { log.append(.unexpected) }
        baselineCount += 1; log.append(.baselineAccepted)
    }
    func emit(role: String, accepted: Bool) throws {
        let row: [String: Any] = [
            "schema_version": 1, "kind": "S3B_PENDING_RELOAD_CONTROL", "role": role,
            "events": log.map { $0.rawValue }, "accepted": accepted,
            "saved_value": value.rawValue, "read_count": readCount,
            "validation_count": validations.count, "publication_count": publications.count,
            "runtime_count": runtimeCount, "apply_count": applyCount, "baseline_count": baselineCount
        ]
        let data = try JSONSerialization.data(withJSONObject: row, options: [.sortedKeys])
        FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
    }
}

@MainActor
final class SettingsFilePendingReloadInterleavingTests: XCTestCase {
    private func make(_ p: PendingReloadProbe, _ clock: PendingReloadClock) throws -> SettingsFileAutosaveAdapter {
        try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies(),
                                       acceptReloadRuntimeBaseline: { p.baseline($0) })
    }
    private func saved(_ adapter: SettingsFileAutosaveAdapter) async throws {
        if adapter.phase == .saved { return }
        let event = expectation(description: "Actual existing controller reached saved terminal")
        var once = false
        let observer = adapter.controller.$phase.sink {
            if $0 == .saved && !once { once = true; event.fulfill() }
        }
        await fulfillment(of: [event], timeout: 5); observer.cancel()
        guard adapter.phase == .saved else { throw PendingReloadProbe.Invalid.fixture }
    }

    func testFastPendingReloadDiscardsUnstartedIntentBefore400msAndPreservesSavedBytes() async throws {
        let p = PendingReloadProbe(), clock = PendingReloadClock(), adapter = try make(p, clock)
        defer { p.closeAndReleaseUnfinishedAsInvalid() }
        adapter.edit("pending"); p.log.append(.editedPending)
        p.log.append(.reloadRequested); let accepted = await adapter.reloadSaved()
        p.log.append(accepted ? .reloadAccepted : .reloadRefused)
        XCTAssertTrue(accepted); XCTAssertEqual(adapter.draft, "old"); XCTAssertEqual(p.value, .old)
        XCTAssertEqual(p.baselineCount, 1); XCTAssertEqual(p.applyCount, 0)
        p.log.append(.clock400); clock.deliverCancelled(); clock.advanceTo400ms()
        XCTAssertFalse(adapter.isWriterInFlight); XCTAssertFalse(adapter.hasUnsavedChanges)
        XCTAssertTrue(p.validations.isEmpty); XCTAssertTrue(p.publications.isEmpty)
        XCTAssertEqual(p.log, [.editedPending, .reloadRequested, .readOld, .runtimeRead,
                              .readOld, .baselineAccepted, .reloadAccepted, .clock400])
        try p.emit(role: "fast", accepted: accepted)
    }

    func testTimerDuringHeldReloadReadRefusesThenPendingWriterCompletesUnderCurrentContract() async throws {
        let p = PendingReloadProbe(), clock = PendingReloadClock(), adapter = try make(p, clock)
        defer { p.closeAndReleaseUnfinishedAsInvalid() }
        p.holdFirstRead = true; p.holdPendingValidation = true
        let read = expectation(description: "First Reload read continuation actually held")
        let validation = expectation(description: "Actual pending validation continuation held")
        p.onReadHeld = { read.fulfill() }; p.onValidationHeld = { validation.fulfill() }
        adapter.edit("pending"); p.log.append(.editedPending); p.log.append(.reloadRequested)
        let request = Task { await adapter.reloadSaved() }
        do {
            await fulfillment(of: [read], timeout: 5); p.onReadHeld = nil
            guard p.readWaiter != nil else { throw PendingReloadProbe.Invalid.fixture }
            p.log.append(.clock400); clock.advanceTo400ms()
            await fulfillment(of: [validation], timeout: 5); p.onValidationHeld = nil
            guard p.validationWaiter != nil, adapter.isWriterInFlight else { throw PendingReloadProbe.Invalid.fixture }
            try p.releaseRead(); let accepted = await request.value
            p.log.append(accepted ? .reloadAccepted : .reloadRefused)
            XCTAssertFalse(accepted); XCTAssertEqual(adapter.draft, "pending"); XCTAssertEqual(p.value, .old)
            XCTAssertEqual(p.baselineCount, 0); XCTAssertEqual(p.applyCount, 0); XCTAssertTrue(adapter.isWriterInFlight)
            try p.releaseValidation(); try await saved(adapter)
            XCTAssertEqual(p.value, .pending); XCTAssertEqual(adapter.draft, "pending")
            XCTAssertEqual(p.validations, [.pending]); XCTAssertEqual(p.publications, [.pending])
            XCTAssertEqual(p.applyCount, 1); XCTAssertEqual(p.baselineCount, 0)
            XCTAssertEqual(p.log, [.editedPending, .reloadRequested, .readOldHeld, .clock400,
                .validationPendingHeld, .reloadReadReleased, .reloadRefused, .validationReleased,
                .readOld, .publishPending, .runtimeRead, .readPending, .applyRuntime])
            try p.emit(role: "timer-read", accepted: accepted)
            // This is existing safe refusal + later publication, NOT a verdict on
            // a native click's discard intent or authorization to cancel a writer.
        } catch {
            p.closeAndReleaseUnfinishedAsInvalid()
            _ = await request.value // Join the one request even after failed admission.
            throw error
        }
    }

    func testNewerEditDuringHeldReloadSurvivesAndOnlyNewerIntentPublishes() async throws {
        let p = PendingReloadProbe(), clock = PendingReloadClock(), adapter = try make(p, clock)
        defer { p.closeAndReleaseUnfinishedAsInvalid() }
        p.holdFirstRead = true
        let read = expectation(description: "Reload read continuation held before newer input")
        p.onReadHeld = { read.fulfill() }
        adapter.edit("pending"); p.log.append(.editedPending); p.log.append(.reloadRequested)
        let request = Task { await adapter.reloadSaved() }
        do {
            await fulfillment(of: [read], timeout: 5); p.onReadHeld = nil
            guard p.readWaiter != nil else { throw PendingReloadProbe.Invalid.fixture }
            adapter.edit("newer"); p.log.append(.editedNewer)
            try p.releaseRead(); let accepted = await request.value
            p.log.append(accepted ? .reloadAccepted : .reloadRefused)
            XCTAssertFalse(accepted); XCTAssertEqual(adapter.draft, "newer"); XCTAssertEqual(p.value, .old)
            XCTAssertEqual(p.baselineCount, 0); XCTAssertEqual(p.applyCount, 0)
            p.log.append(.clock400); clock.deliverCancelled(); clock.advanceTo400ms(); try await saved(adapter)
            XCTAssertEqual(adapter.draft, "newer"); XCTAssertEqual(p.value, .newer)
            XCTAssertEqual(p.validations, [.newer]); XCTAssertEqual(p.publications, [.newer])
            XCTAssertEqual(p.log, [.editedPending, .reloadRequested, .readOldHeld, .editedNewer,
                .reloadReadReleased, .reloadRefused, .clock400, .validationNewer,
                .readOld, .publishNewer, .runtimeRead, .readNewer, .applyRuntime])
            try p.emit(role: "newer", accepted: accepted)
        } catch {
            p.closeAndReleaseUnfinishedAsInvalid()
            _ = await request.value // Join the one request even after failed admission.
            throw error
        }
    }
}
