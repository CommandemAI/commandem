#if DEBUG
import AppKit
import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

/// NSWindow lifetime stays entirely inside synchronous MainActor XCTest
/// methods. Bounded RunLoop pumping is a test-harness operation only.
@MainActor
final class SnippetTestDriverScenarioTests: XCTestCase {
    private let digest = String(repeating: "a", count: 64)
    private func composed() -> SnippetTestDriverScenario.CaptureFact {
        .init(source: .windowServer, opaqueFraction: 1, imageSHA256: digest, reason: nil)
    }
    private func pump(until condition: () -> Bool, timeout: TimeInterval = 3,
                      file: StaticString = #filePath, line: UInt = #line) {
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        while !condition() && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.005))
        }
        XCTAssertTrue(condition(), "Bounded test event delivery did not complete", file: file, line: line)
    }
    private func result(_ operation: @escaping @MainActor () async -> AppTestDriverRegistry.Result?,
                        file: StaticString = #filePath, line: UInt = #line) -> AppTestDriverRegistry.Result? {
        var value: AppTestDriverRegistry.Result?
        var finished = false
        let task = Task { @MainActor in
            value = await operation()
            finished = true
        }
        pump(until: { finished }, file: file, line: line)
        if !finished { task.cancel() }
        return value
    }
    @discardableResult
    private func cleanup(_ scenario: SnippetTestDriverScenario) -> SnippetTestDriverScenario.TeardownFact? {
        var fact: SnippetTestDriverScenario.TeardownFact?
        let task = Task { @MainActor in fact = await scenario.closeAndJoin() }
        pump(until: { fact != nil })
        if fact == nil { task.cancel() }
        return fact
    }
    private func host(_ scenario: SnippetTestDriverScenario,
                      file: StaticString = #filePath, line: UInt = #line) {
        _ = NSApplication.shared
        scenario.open()
        pump(until: {
            let state = scenario.state()
            return scenario.mount != nil && state.isMounted && state.isVisible && state.isSheetAttached
        }, file: file, line: line)
    }

    func testMountedActualSectionAddsOnceWithFreshSavedRevisionAndOwnedSheet() throws {
        let scenario = SnippetTestDriverScenario(capture: { [self] _, _ in composed() })
        defer { cleanup(scenario) }
        host(scenario)
        let initialRows = scenario.store.rows
        let generation = try XCTUnwrap(scenario.mount).generationID
        let parent = try XCTUnwrap(scenario.parent), sheet = try XCTUnwrap(scenario.sheet)
        XCTAssertTrue(parent.attachedSheet === sheet)
        XCTAssertTrue(sheet.sheetParent === parent)
        let ready = result { await scenario.ready() }
        XCTAssertEqual(ready?.status, .completed)
        XCTAssertEqual(ready?.state?.draftCount, 2)
        XCTAssertEqual(ready?.state?.writeAttempts, 0)
        scenario.observePhase(.mounted)
        var sawPreMutationCount = false
        let observation = scenario.persistence.controller.objectWillChange.sink { _ in
            if scenario.persistence.controller.draft.count == 2 { sawPreMutationCount = true }
        }
        let added = try XCTUnwrap(result { await scenario.add() })
        withExtendedLifetime(observation) {}
        XCTAssertTrue(sawPreMutationCount, "The real publisher must expose its pre-mutation timing")
        XCTAssertEqual(added.status, .completed)
        XCTAssertEqual(added.state?.phase, .saved)
        XCTAssertEqual(added.state?.draftCount, 3)
        XCTAssertEqual(added.state?.storedCount, 3)
        XCTAssertEqual(added.state?.writeAttempts, 1)
        XCTAssertEqual(added.state?.revision, 1)
        XCTAssertEqual(scenario.persistence.controller.acknowledgedRevision, 1)
        XCTAssertEqual(scenario.store.acceptedWrites, 1)
        XCTAssertTrue(Array(scenario.store.rows.prefix(2)) == initialRows)
        XCTAssertEqual(scenario.mount?.generationID, generation)
        XCTAssertTrue(scenario.parent === parent && scenario.sheet === sheet)
        scenario.recordAction(added)
        scenario.observePhase(.completed)
        XCTAssertTrue(cleanup(scenario)?.complete == true)
        let receipt = scenario.receipt()
        XCTAssertEqual(receipt.status, .completed)
        XCTAssertTrue(receipt.captureQualified)
        XCTAssertEqual(receipt.phases.map(\.mountGeneration), [generation, generation])
        XCTAssertTrue(receipt.phases.allSatisfy { $0.state.isSheetAttached && $0.state.isMounted })
    }

    func testDetachedCopyCanReachThreeButCannotActForMountedOwner() throws {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        let detachedStore = SnippetTestDriverScenario.Store()
        let detached = PromptSnippetPersistence(load: { detachedStore.rows }, save: { try detachedStore.save($0) })
        detached.add()
        pump(until: { detached.controller.phase == .saved && detached.controller.draft.count == 3 })
        XCTAssertEqual(detachedStore.acceptedWrites, 1)
        let refused = result { await scenario.add(expectedOwner: detached) }
        XCTAssertEqual(refused?.status, .refused)
        XCTAssertEqual(refused?.reason, .wrongOwner)
        XCTAssertEqual(scenario.state().draftCount, 2)
        XCTAssertEqual(scenario.state().storedCount, 2)
        XCTAssertEqual(scenario.store.writeAttempts, 0)
    }

    func testUnhostedConstructorCannotClaimMountedReadinessOrDispatch() {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        XCTAssertNil(scenario.mount)
        XCTAssertFalse(scenario.state().isMounted)
        XCTAssertNil(result { await scenario.ready() })
        XCTAssertNil(result { await scenario.add() })
        XCTAssertEqual(scenario.store.writeAttempts, 0)
    }

    func testWrongOwnerParentAndSheetRefuseWithoutAnyWrites() {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        let wrong = NSObject()
        XCTAssertEqual(result { await scenario.add(expectedOwner: wrong, requestID: "wrong-owner") }?.reason, .wrongOwner)
        XCTAssertEqual(result { await scenario.add(expectedWindow: wrong, requestID: "wrong-parent") }?.reason, .wrongWindow)
        XCTAssertEqual(result { await scenario.add(expectedSheet: wrong, requestID: "wrong-sheet") }?.reason, .wrongSheet)
        XCTAssertEqual(scenario.state().draftCount, 2)
        XCTAssertEqual(scenario.store.writeAttempts, 0)
    }

    func testDuplicateActionRequestInvokesMountedWriterOnlyOnce() {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        XCTAssertEqual(result { await scenario.add(requestID: "exactly-once") }?.status, .completed)
        let duplicate = result { await scenario.add(requestID: "exactly-once") }
        XCTAssertEqual(duplicate?.status, .refused)
        XCTAssertEqual(duplicate?.reason, .duplicateRequest)
        XCTAssertEqual(scenario.store.writeAttempts, 1)
        XCTAssertEqual(scenario.store.acceptedWrites, 1)
        XCTAssertEqual(scenario.state().draftCount, 3)
    }

    func testRetiredGenerationCannotDispatchAfterOwnedTeardown() throws {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        let mount = try XCTUnwrap(scenario.mount)
        let parent = try XCTUnwrap(scenario.parent), sheet = try XCTUnwrap(scenario.sheet)
        let owner = scenario.persistence
        XCTAssertTrue(cleanup(scenario)?.complete == true)
        XCTAssertFalse(scenario.state().isMounted)
        let retired = result {
            await scenario.registry.request(scope: mount, expectedOwner: owner,
                expectedWindow: parent, expectedSheet: sheet, requestID: "retired",
                action: .snippetsAdd,
                expectation: .saved(draftCount: 3, storedCount: 3, minimumRevision: 1, minimumWriteAttempts: 1), timeout: 1)
        }
        XCTAssertEqual(retired?.status, .refused)
        XCTAssertEqual(retired?.reason, .staleMount)
        XCTAssertEqual(scenario.store.writeAttempts, 0)
        XCTAssertTrue(cleanup(scenario)?.complete == true, "Owned cleanup is idempotent")
    }

    func testNativeContentDetachRetiresActualStateObjectRegistration() throws {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        let child = try XCTUnwrap(scenario.sheet)
        child.contentView = nil
        pump(until: { scenario.mount == nil && !scenario.mounted })
        XCTAssertNil(result { await scenario.add() })
        XCTAssertEqual(scenario.store.writeAttempts, 0)
    }

    func testEndedSheetCannotQualifyMountedAction() throws {
        let scenario = SnippetTestDriverScenario()
        defer { cleanup(scenario) }
        host(scenario)
        let parent = try XCTUnwrap(scenario.parent), child = try XCTUnwrap(scenario.sheet)
        parent.endSheet(child)
        pump(until: { child.sheetParent == nil && parent.attachedSheet == nil })
        let refused = result { await scenario.add() }
        XCTAssertNotEqual(refused?.status, .completed)
        if let reason = refused?.reason {
            XCTAssertTrue([AppTestDriverRegistry.Reason.sheetDetached, .notVisible, .staleMount, .detached].contains(reason))
        } else { XCTAssertNil(refused) }
        XCTAssertEqual(scenario.store.writeAttempts, 0)
    }

    func testFailingPrivateWriterPreservesDraftAndPrimaryFailureThroughCapture() throws {
        for capturePasses in [true, false] {
            let store = SnippetTestDriverScenario.Store()
            store.fails = true
            let scenario = SnippetTestDriverScenario(store: store, capture: { [self] _, _ in
                capturePasses ? composed() : .omitted
            })
            defer { cleanup(scenario) }
            host(scenario)
            scenario.observePhase(.mounted)
            let action = try XCTUnwrap(result { await scenario.add() })
            XCTAssertEqual(action.status, .failed)
            XCTAssertEqual(action.reason, .storeFailure)
            XCTAssertEqual(action.state?.phase, .failed)
            XCTAssertEqual(action.state?.draftCount, 3)
            XCTAssertEqual(action.state?.storedCount, 2)
            XCTAssertEqual(store.writeAttempts, 1)
            XCTAssertEqual(store.acceptedWrites, 0)
            scenario.recordAction(action)
            let failure = SnippetTestDriverScenario.Failure(phase: .action, reason: .actionNotCompleted,
                                                           registryReason: action.reason)
            scenario.recordFailure(failure)
            scenario.observePhase(.failed)
            cleanup(scenario)
            // Later diagnostics cannot overwrite the action failure.
            scenario.recordFailure(.init(phase: .capture, reason: .captureUnqualified, registryReason: nil))
            XCTAssertEqual(scenario.receipt().primaryFailure, failure)
            XCTAssertEqual(scenario.receipt().status, .failed)
            XCTAssertFalse(scenario.receipt().captureQualified,
                           "Failure captures cannot certify the successful mounted/completed sequence")
            XCTAssertEqual(scenario.receipt().phases.allSatisfy { $0.capture.qualified }, capturePasses)
        }
    }

    func testCaptureQualificationDistinguishesCompositorFallbackSparseAndUnavailable() {
        typealias Fact = SnippetTestDriverScenario.CaptureFact
        XCTAssertTrue(Fact(source: .windowServer, opaqueFraction: 0.8, imageSHA256: digest, reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 0.799, imageSHA256: digest, reason: nil).qualified)
        XCTAssertFalse(Fact(source: .viewHierarchy, opaqueFraction: 1, imageSHA256: digest, reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: .nan, imageSHA256: digest, reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 1, imageSHA256: nil, reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 1, imageSHA256: digest, reason: .captureFailed).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 1,
                            imageSHA256: String(repeating: "g", count: 64), reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 1,
                            imageSHA256: String(repeating: "A", count: 64), reason: nil).qualified)
        XCTAssertFalse(Fact(source: .windowServer, opaqueFraction: 1,
                            imageSHA256: String(repeating: "a", count: 63), reason: nil).qualified)
        XCTAssertFalse(Fact.omitted.qualified)
    }


    func testCapturePhaseSequenceRejectsDuplicateAndWrongOrderDespiteQualifiedPixels() throws {
        let sequences: [[SnippetTestDriverScenario.Phase]] = [[.mounted, .mounted], [.completed, .mounted]]
        for sequence in sequences {
            let scenario = SnippetTestDriverScenario(capture: { [self] _, _ in composed() })
            defer { cleanup(scenario) }
            host(scenario)
            let action = try XCTUnwrap(result { await scenario.add() })
            XCTAssertEqual(action.status, .completed)
            scenario.recordAction(action)
            sequence.forEach { scenario.observePhase($0) }
            cleanup(scenario)
            let receipt = scenario.receipt()
            XCTAssertTrue(receipt.phases.allSatisfy { $0.capture.qualified })
            XCTAssertFalse(receipt.captureQualified)
            XCTAssertEqual(receipt.status, .failed)
            XCTAssertEqual(receipt.primaryFailure?.phase, .capture)
            XCTAssertEqual(receipt.primaryFailure?.reason, .captureUnqualified)
        }
    }

    func testOmittedActionWithQualifiedCapturesHasClosedActionFailure() {
        let scenario = SnippetTestDriverScenario(capture: { [self] _, _ in composed() })
        defer { cleanup(scenario) }
        host(scenario)
        scenario.observePhase(.mounted)
        scenario.observePhase(.completed)
        cleanup(scenario)
        let receipt = scenario.receipt()
        XCTAssertTrue(receipt.captureQualified, "Pixels alone do not establish action delivery")
        XCTAssertNil(receipt.actionResult)
        XCTAssertEqual(receipt.status, .failed)
        XCTAssertEqual(receipt.primaryFailure?.phase, .action)
        XCTAssertEqual(receipt.primaryFailure?.reason, .actionNotCompleted)
        XCTAssertNil(receipt.primaryFailure?.registryReason)
        XCTAssertEqual(scenario.store.writeAttempts, 0)
        // With neither captures nor teardown, missing action still precedes
        // those later diagnostic failures.
        let unhosted = SnippetTestDriverScenario()
        defer { cleanup(unhosted) }
        XCTAssertEqual(unhosted.receipt().primaryFailure?.phase, .action)
        XCTAssertEqual(unhosted.receipt().primaryFailure?.reason, .actionNotCompleted)
    }

    func testFailedActionWithoutExplicitFailureUsesClosedActionFallbackBeforeDiagnostics() throws {
        let store = SnippetTestDriverScenario.Store()
        store.fails = true
        let scenario = SnippetTestDriverScenario(store: store, capture: { _, _ in .omitted })
        defer { cleanup(scenario) }
        host(scenario)
        let action = try XCTUnwrap(result { await scenario.add() })
        XCTAssertEqual(action.status, .failed)
        XCTAssertEqual(action.reason, .storeFailure)
        scenario.recordAction(action)
        // No recordFailure call: the receipt must supply the closed action
        // fallback before absent captures and pending teardown.
        let receipt = scenario.receipt()
        XCTAssertEqual(receipt.status, .failed)
        XCTAssertEqual(receipt.primaryFailure?.phase, .action)
        XCTAssertEqual(receipt.primaryFailure?.reason, .actionNotCompleted)
        XCTAssertEqual(receipt.primaryFailure?.registryReason, .storeFailure)
        cleanup(scenario)
        XCTAssertEqual(scenario.receipt().primaryFailure, receipt.primaryFailure)
    }

    func testCompletedReceiptRequiresInitialAndFinalSuppliedMountGeneration() {
        let state = AppTestDriverRegistry.State(phase: .saved, revision: 1, draftCount: 3, storedCount: 3,
            writeAttempts: 1, isWriterInFlight: false, isMounted: true, isVisible: true, isSheetAttached: true)
        let action = AppTestDriverRegistry.Result(status: .completed, reason: nil, state: state)
        let teardown = SnippetTestDriverScenario.TeardownFact(registryRetired: true,
            observationReleased: true, sheetDetached: true, windowsClosed: true, writerJoined: true)
        let supplied: UInt64 = 7
        func receipt(_ first: UInt64?, _ last: UInt64?, expected: UInt64?) -> SnippetTestDriverScenario.Receipt {
            let phases = [SnippetTestDriverScenario.PhaseFact(phase: .mounted, state: state,
                acceptedWrites: 0, mountGeneration: first, capture: composed()),
                SnippetTestDriverScenario.PhaseFact(phase: .completed, state: state,
                acceptedWrites: 1, mountGeneration: last, capture: composed())]
            return SnippetTestDriverScenario.makeReceipt(primaryFailure: nil, actionResult: action,
                phases: phases, suppliedGeneration: expected, teardown: teardown)
        }
        XCTAssertEqual(receipt(supplied, supplied, expected: supplied).status, .completed)
        let opposites: [(UInt64?, UInt64?, UInt64?)] = [
            (nil, nil, supplied), (supplied, nil, supplied), (nil, supplied, supplied),
            (supplied, supplied + 1, supplied), (supplied + 1, supplied + 1, supplied),
            (supplied, supplied, nil)
        ]
        for (first, last, expected) in opposites {
            let refused = receipt(first, last, expected: expected)
            XCTAssertTrue(refused.captureQualified, "Qualified pixels cannot replace generation identity")
            XCTAssertEqual(refused.status, .failed)
            XCTAssertEqual(refused.primaryFailure?.phase, .action)
            XCTAssertEqual(refused.primaryFailure?.reason, .terminalStateMismatch)
            XCTAssertEqual(refused.actionResult?.status, .completed)
        }
    }

    func testSuccessfulActionWithUnavailableCaptureRemainsFailedAndReceiptIsContentFree() throws {
        let scenario = SnippetTestDriverScenario(capture: { _, _ in .omitted })
        defer { cleanup(scenario) }
        host(scenario)
        scenario.observePhase(.mounted)
        let action = try XCTUnwrap(result { await scenario.add() })
        XCTAssertEqual(action.status, .completed)
        scenario.recordAction(action)
        scenario.observePhase(.completed)
        cleanup(scenario)
        let receipt = scenario.receipt()
        XCTAssertEqual(receipt.status, .failed)
        XCTAssertEqual(receipt.primaryFailure?.phase, .capture)
        XCTAssertEqual(receipt.primaryFailure?.reason, .captureUnqualified)
        XCTAssertEqual(receipt.actionResult?.status, .completed)
        let data = try JSONEncoder().encode(receipt)
        XCTAssertLessThanOrEqual(data.count, 64 * 1024)
        let json = try XCTUnwrap(String(data: data, encoding: .utf8))
        XCTAssertTrue(json.contains(AppTestDriver.registryMarker))
        XCTAssertFalse(json.contains("Synthetic first fragment"))
        XCTAssertFalse(json.contains("fixture-one"))
        XCTAssertFalse(json.contains("New snippet"))
        XCTAssertFalse(json.contains("/Users/"))
    }
}
#endif
