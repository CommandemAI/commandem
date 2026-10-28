import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
private final class S3bManualScheduler: SettingsAutosaveScheduling {
    struct Job { let due: Int64; let action: @MainActor () -> Void; var cancelled = false }
    private var now: Int64 = 0
    private var nextID = 0
    private var jobs: [Int: Job] = [:]
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
        nextID += 1
        let id = nextID
        jobs[id] = Job(due: now + Int64((delay * 1_000_000_000).rounded()), action: action)
        return SettingsAutosaveCancellation { [weak self] in self?.jobs[id]?.cancelled = true }
    }
    func deliverCancelled() {
        let cancelled = jobs.filter { $0.value.cancelled }
        cancelled.keys.forEach { jobs.removeValue(forKey: $0) }
        cancelled.values.forEach { $0.action() }
    }
    func advance(nanoseconds: Int64) {
        now += nanoseconds
        while let id = jobs.filter({ !$0.value.cancelled && $0.value.due <= now }).keys.sorted().first {
            let job = jobs.removeValue(forKey: id)!
            job.action()
        }
    }
}

@MainActor
private final class S3bAdapterProbe {
    let canary = "PRIVATE_DRAFT_ERROR_CANARY"
    var stored: SettingsFileObservation = .regular(bytes: Data("old".utf8), version: Data([0]))
    var version: UInt8 = 0
    var validations: [String] = []
    var commits: [String] = []
    var applyCalls = 0
    var publishAttempts = 0
    var holdValidation: String?
    var validationWaiters: [CheckedContinuation<SettingsFileDraftValidation, Never>] = []
    var holdPublish = false
    var publishWaiters: [CheckedContinuation<Void, Error>] = []
    var onValidation: (() -> Void)?
    var onPublish: (() -> Void)?
    var invalid = false
    var failRead = false
    var holdRead = false
    var readCount = 0
    var onRead: (() -> Void)?
    var readWaiters: [CheckedContinuation<SettingsFileObservation, Error>] = []
    var failApply = false
    var failPublish: SettingsFileStoreFailure?
    var partialPublishFailure = false
    var mutateDuringRefetch = false
    var publishActive = 0
    var maximumPublishActive = 0
    func replaceStore(_ text: String) {
        version &+= 1
        stored = .regular(bytes: Data(text.utf8), version: Data([version]))
    }
    func dependencies() -> SettingsFileAutosaveDependencies {
        SettingsFileAutosaveDependencies(validate: { [self] text in
            validations.append(text); onValidation?()
            if holdValidation == text { return await withCheckedContinuation { validationWaiters.append($0) } }
            return invalid ? .rejected(.invalidTOML) : .valid
        }, read: { [self] in
            readCount += 1; onRead?()
            if holdRead { return try await withCheckedThrowingContinuation { readWaiters.append($0) } }
            if failRead { throw NSError(domain: canary, code: 1, userInfo: [NSLocalizedDescriptionKey: canary]) }
            return stored
        }, publish: { [self] expected, bytes in
            publishAttempts += 1
            publishActive += 1; maximumPublishActive = max(maximumPublishActive, publishActive)
            defer { publishActive -= 1 }
            onPublish?()
            if holdPublish { try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in publishWaiters.append(c) } }
            if let failPublish { self.failPublish = nil; throw failPublish }
            guard expected == stored else { throw SettingsFileStoreFailure.conflict }
            replaceStore(String(decoding: bytes, as: UTF8.self))
            commits.append(String(decoding: bytes, as: UTF8.self))
            if partialPublishFailure { partialPublishFailure = false; throw SettingsFileStoreFailure.publicationUncertain }
            return stored
        }, refetchRuntime: { [self] in
            if mutateDuringRefetch { replaceStore("external") }
            return Data("synthetic-runtime-json".utf8)
        }, applyRuntimeJSON: { [self] _ in
            if failApply { throw NSError(domain: canary, code: 1) }
            applyCalls += 1
            return SavedSettingsAdoption(statusMessage: "Saved: synthetic.")
        })
    }
}

@MainActor
final class SettingsFileAutosaveAdapterTests: XCTestCase {
    private func phase(_ adapter: SettingsFileAutosaveAdapter, _ expected: SettingsAutosavePhase) async {
        if adapter.phase == expected { return }
        let event = expectation(description: "S3b phase \(expected)")
        var fulfilled = false
        let observation = adapter.controller.$phase.sink { value in
            if value == expected && !fulfilled { fulfilled = true; event.fulfill() }
        }
        await fulfillment(of: [event], timeout: 5)
        observation.cancel()
    }
    private func validation(_ probe: S3bAdapterProbe, count: Int) async {
        if probe.validations.count >= count { return }
        let event = expectation(description: "S3b validation delivered")
        var fulfilled = false
        probe.onValidation = {
            if probe.validations.count >= count && !fulfilled { fulfilled = true; event.fulfill() }
        }
        await fulfillment(of: [event], timeout: 5)
        probe.onValidation = nil
    }
    private func publishing(_ probe: S3bAdapterProbe) async {
        if probe.publishAttempts > 0 { return }
        let event = expectation(description: "S3b publish delivered")
        probe.onPublish = { event.fulfill() }
        await fulfillment(of: [event], timeout: 5)
        probe.onPublish = nil
    }
    private func make(_ probe: S3bAdapterProbe, _ clock: S3bManualScheduler) throws -> SettingsFileAutosaveAdapter {
        try SettingsFileAutosaveAdapter(initial: probe.stored, scheduler: clock, dependencies: probe.dependencies())
    }
    func testManual400msCoalescesAndFlushPublishesLatestOnly() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(), a = try make(p, clock)
        a.edit("A"); a.edit("B"); a.edit("C")
        clock.advance(nanoseconds: 399_000_000)
        XCTAssertTrue(p.validations.isEmpty); XCTAssertTrue(p.commits.isEmpty)
        clock.advance(nanoseconds: 1_000_000)
        await phase(a, .saved)
        XCTAssertEqual(p.validations, ["C"]); XCTAssertEqual(p.commits, ["C"])
        XCTAssertEqual(a.statusMessage, "Saved: synthetic.")
        a.edit("D"); a.flush(); await phase(a, .saved)
        XCTAssertEqual(p.commits, ["C", "D"])
    }
    func testInvalidDraftKeepsTextAndRetryWithNoEarlyPublish() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.invalid = true
        let a = try make(p, clock)
        a.edit("invalid"); a.flush(); await phase(a, .failed)
        XCTAssertEqual(a.draft, "invalid"); XCTAssertTrue(p.commits.isEmpty); XCTAssertEqual(p.applyCalls, 0)
        p.invalid = false; await a.retry(); await phase(a, .saved)
        XCTAssertEqual(p.commits, ["invalid"]); XCTAssertFalse(a.hasUnsavedChanges)
    }
    func testOldAValidationCannotPublishAfterBThenA() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.holdValidation = "A"
        let a = try make(p, clock)
        a.edit("A"); a.flush(); await validation(p, count: 1)
        a.edit("B"); a.edit("A"); a.flush()
        p.holdValidation = nil
        p.validationWaiters.removeFirst().resume(returning: .valid)
        await phase(a, .saved)
        XCTAssertEqual(p.validations, ["A", "A"])
        XCTAssertEqual(p.commits, ["A"]); XCTAssertEqual(p.applyCalls, 1)
    }
    func testApplyFailureRetryDoesNotRepublishAcceptedBytes() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.failApply = true
        let a = try make(p, clock)
        a.edit("new"); a.flush(); await phase(a, .failed)
        XCTAssertEqual(p.commits, ["new"]); XCTAssertEqual(a.draft, "new")
        XCTAssertEqual(a.statusMessage, "Saved, but could not apply. Your draft is kept; Retry.")
        p.failApply = false; await a.retry(); await phase(a, .saved)
        XCTAssertEqual(p.commits, ["new"]); XCTAssertEqual(p.applyCalls, 1)
    }
    func testUncertainWriteRetryAcknowledgesExactObservedBytesWithoutWritingAgain() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.partialPublishFailure = true
        let a = try make(p, clock)
        a.edit("new"); a.flush(); await phase(a, .failed)
        await a.retry(); await phase(a, .saved)
        XCTAssertEqual(p.publishAttempts, 1); XCTAssertEqual(p.commits, ["new"]); XCTAssertEqual(p.applyCalls, 1)
    }
    func testExternalConflictAndReadErrorKeepDraftWithoutRawErrorLeak() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(), a = try make(p, clock)
        p.replaceStore("external")
        a.edit("mine"); a.flush(); await phase(a, .failed)
        XCTAssertEqual(a.draft, "mine"); XCTAssertEqual(p.publishAttempts, 0)
        p.failRead = true; await a.retry(); await phase(a, .failed)
        XCTAssertFalse(a.statusMessage.contains(p.canary)); XCTAssertEqual(a.draft, "mine")
        p.failRead = false
        let reloaded = await a.reloadSaved()
        XCTAssertTrue(reloaded); XCTAssertEqual(a.draft, "external")
        XCTAssertEqual(p.publishAttempts, 0)
    }
    func testQuiescentReloadRetiresEvenDeliveredCancelledTimer() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(), a = try make(p, clock)
        a.edit("pending"); p.replaceStore("saved")
        let reloaded = await a.reloadSaved()
        XCTAssertTrue(reloaded)
        clock.deliverCancelled(); clock.advance(nanoseconds: 1_000_000_000)
        XCTAssertEqual(a.draft, "saved"); XCTAssertTrue(p.validations.isEmpty); XCTAssertTrue(p.commits.isEmpty)
    }
    func testReloadRefusesInFlightWithoutCancellingWriter() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.holdPublish = true
        let a = try make(p, clock)
        a.edit("A"); a.flush(); await publishing(p)
        let reloaded = await a.reloadSaved()
        XCTAssertFalse(reloaded); XCTAssertEqual(a.draft, "A")
        p.holdPublish = false; p.publishWaiters.removeFirst().resume(returning: ())
        await phase(a, .saved)
        XCTAssertEqual(p.commits, ["A"]); XCTAssertEqual(p.maximumPublishActive, 1)
    }
    func testTypedBusyKeepsDraftAndRetryCanPublish() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.failPublish = .busy
        let a = try make(p, clock)
        a.edit("mine"); a.flush(); await phase(a, .failed)
        XCTAssertEqual(a.draft, "mine"); XCTAssertTrue(p.commits.isEmpty)
        XCTAssertEqual(a.statusMessage, "Settings are busy. Your draft is kept; Retry.")
        await a.retry(); await phase(a, .saved)
        XCTAssertEqual(p.commits, ["mine"])
    }
    func testReloadFailureRetainsDraftAndRetryRepeatsOnlyReload() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(), a = try make(p, clock)
        a.edit("mine"); p.failRead = true
        let failed = await a.reloadSaved()
        XCTAssertFalse(failed); XCTAssertEqual(a.draft, "mine"); XCTAssertTrue(a.hasRecoverableDraft)
        p.failRead = false; p.replaceStore("external")
        await a.retry()
        XCTAssertEqual(a.draft, "external"); XCTAssertFalse(a.hasUnsavedChanges)
        clock.deliverCancelled(); clock.advance(nanoseconds: 1_000_000_000)
        XCTAssertTrue(p.commits.isEmpty)
    }
    func testTypingDuringReloadRefusesStaleFreshRead() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(), a = try make(p, clock)
        p.holdRead = true
        let delivered = expectation(description: "Reload read delivered")
        p.onRead = { delivered.fulfill() }
        let request = Task { await a.reloadSaved() }
        await fulfillment(of: [delivered], timeout: 5)
        p.onRead = nil
        a.edit("newer draft")
        p.holdRead = false; p.readWaiters.removeFirst().resume(returning: p.stored)
        let accepted = await request.value
        XCTAssertFalse(accepted); XCTAssertEqual(a.draft, "newer draft")
        XCTAssertTrue(p.commits.isEmpty)
    }
    func testReloadClearsFailedIntentWithoutRetryingIt() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.invalid = true
        let a = try make(p, clock)
        a.edit("invalid"); a.flush(); await phase(a, .failed)
        p.replaceStore("saved externally")
        let accepted = await a.reloadSaved()
        XCTAssertTrue(accepted); XCTAssertEqual(a.draft, "saved externally")
        await a.retry(); clock.deliverCancelled(); clock.advance(nanoseconds: 1_000_000_000)
        XCTAssertTrue(p.commits.isEmpty); XCTAssertEqual(p.validations, ["invalid"])
    }
    func testStoreChangeDuringRefetchPreventsRuntimeAdoption() async throws {
        let p = S3bAdapterProbe(), clock = S3bManualScheduler(); p.mutateDuringRefetch = true
        let a = try make(p, clock)
        a.edit("mine"); a.flush(); await phase(a, .failed)
        XCTAssertEqual(a.draft, "mine"); XCTAssertEqual(p.applyCalls, 0)
    }
}

@MainActor
final class SettingsFileObservedAdoptionTests: XCTestCase {
    private func saved(_ controller: SettingsAutosaveController<String>, phase: SettingsAutosavePhase) async {
        if controller.phase == phase { return }
        let arrived = expectation(description: "Observed adoption phase")
        var once = false
        let observation = controller.$phase.sink { value in
            if value == phase && !once { once = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        observation.cancel()
    }
    func testAcceptedReloadRetiresOldTimerWithoutCallingWriter() {
        let clock = S3bManualScheduler()
        var writes: [String] = []
        let c = SettingsAutosaveController(initialValue: "old", scheduler: clock, writer: { writes.append($0) })
        c.edit("pending", kind: .text)
        XCTAssertTrue(c.adoptObservedValue("observed", ifRevision: c.revision))
        clock.deliverCancelled(); clock.advance(nanoseconds: 1_000_000_000)
        XCTAssertEqual(c.draft, "observed"); XCTAssertEqual(c.persisted, "observed")
        XCTAssertEqual(c.phase, .saved); XCTAssertTrue(writes.isEmpty); XCTAssertFalse(c.hasUnsavedChanges)
    }
    func testStaleRevisionRefusesAndOrdinaryNewerDraftStillPublishes() async {
        let clock = S3bManualScheduler()
        var writes: [String] = []
        let c = SettingsAutosaveController(initialValue: "old", scheduler: clock, writer: { writes.append($0) })
        c.edit("first", kind: .text); let oldRevision = c.revision
        c.edit("second", kind: .text)
        XCTAssertFalse(c.adoptObservedValue("observed", ifRevision: oldRevision))
        XCTAssertEqual(c.draft, "second"); XCTAssertEqual(c.persisted, "old")
        clock.deliverCancelled(); clock.advance(nanoseconds: 400_000_000)
        await saved(c, phase: .saved)
        XCTAssertEqual(writes, ["second"])
    }
    func testInFlightRefusesUnchangedThenQuiescentReloadAdmits() async {
        let clock = S3bManualScheduler(), started = expectation(description: "Owned writer started")
        var release: CheckedContinuation<Void, Never>?
        var writes: [String] = []
        let c = SettingsAutosaveController(initialValue: "old", scheduler: clock, writer: { value in
            writes.append(value)
            started.fulfill()
            await withCheckedContinuation { release = $0 }
        })
        c.edit("owned", kind: .discrete)
        await fulfillment(of: [started], timeout: 5)
        let revision = c.revision
        XCTAssertFalse(c.adoptObservedValue("observed", ifRevision: revision))
        XCTAssertEqual(c.draft, "owned"); XCTAssertEqual(c.revision, revision)
        release?.resume(); await saved(c, phase: .saved)
        XCTAssertTrue(c.adoptObservedValue("observed", ifRevision: c.revision))
        XCTAssertEqual(c.draft, "observed"); XCTAssertEqual(writes, ["owned"])
    }
}
