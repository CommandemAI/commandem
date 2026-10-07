import Foundation
import XCTest
@testable import CommandemMenuBar

/// These controls certify the production delivery gate, not native viewport
/// movement or the transcript's enrollment and opening classification.
/// Every queued callback fulfills an attempt expectation outside the guarded
/// action. Missing callbacks/timeouts invalidate a run; they are not policy RED.
@MainActor
final class DeferredChatFollowTests: XCTestCase {
    private func isolatedDefaults() throws -> (name: String, defaults: UserDefaults) {
        let name = "commandem.tests.deferredChatFollow.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defaults.removePersistentDomain(forName: name)
        return (name, defaults)
    }

    func testCountTaskAndMainQueueCallbacksReadNeverAtDelivery() async throws {
        let suite = try isolatedDefaults()
        defer { suite.defaults.removePersistentDomain(forName: suite.name) }
        suite.defaults.set(ChatAutoScrollMode.atBottomOnly.rawValue, forKey: ChatAutoScrollPrefs.key)

        let attemptsFinished = expectation(description: "Both count callbacks attempted delivery")
        attemptsFinished.expectedFulfillmentCount = 2
        attemptsFinished.assertForOverFulfill = true
        var attempts: [String] = []
        var observedModes: [ChatAutoScrollMode] = []
        var deliveries: [String] = []

        // Mirrors the count path's two schedulers after enrollment accepted an
        // ordinary activity/own-send. No opening exception is supplied.
        Task { @MainActor in
            attempts.append("task")
            observedModes.append(ChatAutoScrollPrefs.mode(in: suite.defaults))
            DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("task") }
            attemptsFinished.fulfill()
        }
        DispatchQueue.main.async {
            attempts.append("main-queue")
            observedModes.append(ChatAutoScrollPrefs.mode(in: suite.defaults))
            DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("main-queue") }
            attemptsFinished.fulfill()
        }
        // This MainActor segment has not suspended, so both callbacks remain
        // queued until after the persisted preference changes.
        suite.defaults.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)
        await fulfillment(of: [attemptsFinished], timeout: 3.0)

        guard attempts.sorted() == ["main-queue", "task"] else {
            XCTFail("INVALID: missing count callback attempt; not a delivery-policy RED.")
            return
        }
        XCTAssertEqual(observedModes, [.never, .never], "The preference switch must precede both attempts.")
        XCTAssertEqual(deliveries, [], "Never must revoke both already-enrolled automatic count callbacks.")
    }

    func testBusyMainQueueCallbackReadNeverAtDelivery() async throws {
        let suite = try isolatedDefaults()
        defer { suite.defaults.removePersistentDomain(forName: suite.name) }
        suite.defaults.set(ChatAutoScrollMode.always.rawValue, forKey: ChatAutoScrollPrefs.key)

        let attemptFinished = expectation(description: "Busy main-queue callback attempted delivery")
        attemptFinished.assertForOverFulfill = true
        var attempts = 0
        var observedMode: ChatAutoScrollMode?
        var deliveries = 0
        DispatchQueue.main.async {
            attempts += 1
            observedMode = ChatAutoScrollPrefs.mode(in: suite.defaults)
            DeferredChatFollow.deliver(in: suite.defaults) { deliveries += 1 }
            attemptFinished.fulfill()
        }
        suite.defaults.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)
        await fulfillment(of: [attemptFinished], timeout: 3.0)

        guard attempts == 1 else {
            XCTFail("INVALID: missing busy callback attempt; not a delivery-policy RED.")
            return
        }
        XCTAssertEqual(observedMode, .never, "The preference switch must precede the busy attempt.")
        XCTAssertEqual(deliveries, 0, "Never must revoke an already-enrolled automatic busy callback.")
    }

    func testAcceptedCallbacksDeliverInUnchangedDefaultAndAlwaysModes() async throws {
        for mode in [ChatAutoScrollMode.atBottomOnly, .always] {
            let suite = try isolatedDefaults()
            defer { suite.defaults.removePersistentDomain(forName: suite.name) }
            suite.defaults.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)

            let attemptsFinished = expectation(description: "Accepted count and busy callbacks attempted in \(mode.rawValue)")
            attemptsFinished.expectedFulfillmentCount = 3
            attemptsFinished.assertForOverFulfill = true
            var attempts: [String] = []
            var deliveries: [String] = []
            Task { @MainActor in
                attempts.append("count-task")
                DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("count-task") }
                attemptsFinished.fulfill()
            }
            DispatchQueue.main.async {
                attempts.append("count-main-queue")
                DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("count-main-queue") }
                attemptsFinished.fulfill()
            }
            DispatchQueue.main.async {
                attempts.append("busy-main-queue")
                DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("busy-main-queue") }
                attemptsFinished.fulfill()
            }
            await fulfillment(of: [attemptsFinished], timeout: 3.0)

            let expected = ["busy-main-queue", "count-main-queue", "count-task"]
            guard attempts.sorted() == expected else {
                XCTFail("INVALID: missing accepted callback in \(mode.rawValue); not a delivery-policy RED.")
                return
            }
            XCTAssertEqual(deliveries.sorted(), expected, "Accepted activity must retain delivery in \(mode.rawValue).")
        }
    }

    func testInitialOpeningCountCallbacksDeliverUnderNever() async throws {
        let suite = try isolatedDefaults()
        defer { suite.defaults.removePersistentDomain(forName: suite.name) }
        suite.defaults.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)

        let attemptsFinished = expectation(description: "Both opening callbacks attempted delivery")
        attemptsFinished.expectedFulfillmentCount = 2
        attemptsFinished.assertForOverFulfill = true
        var attempts: [String] = []
        var deliveries: [String] = []
        Task { @MainActor in
            attempts.append("task")
            DeferredChatFollow.deliver(openingConversation: true, in: suite.defaults) {
                deliveries.append("task")
            }
            attemptsFinished.fulfill()
        }
        DispatchQueue.main.async {
            attempts.append("main-queue")
            DeferredChatFollow.deliver(openingConversation: true, in: suite.defaults) {
                deliveries.append("main-queue")
            }
            attemptsFinished.fulfill()
        }
        await fulfillment(of: [attemptsFinished], timeout: 3.0)

        let expected = ["main-queue", "task"]
        guard attempts.sorted() == expected else {
            XCTFail("INVALID: missing opening callback attempt; not a delivery-policy RED.")
            return
        }
        XCTAssertEqual(deliveries.sorted(), expected, "Opening/replay navigation must deliver under Never.")
    }

    func testEachDeliveryReadsTheCurrentPreference() async throws {
        let suite = try isolatedDefaults()
        defer { suite.defaults.removePersistentDomain(forName: suite.name) }
        var deliveries: [ChatAutoScrollMode] = []
        var currentMode = ChatAutoScrollMode.always
        // Reuse one callback so it cannot depend on a captured enrollment mode.
        let callback: @MainActor () -> Void = {
            DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append(currentMode) }
        }
        for mode in [ChatAutoScrollMode.always, .never, .atBottomOnly, .never] {
            currentMode = mode
            suite.defaults.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)
            callback()
        }
        XCTAssertEqual(deliveries, [.always, .atBottomOnly], "Each invocation must reread the current stored mode.")
    }

    func testAbsentAndUnknownPreferencePermitAcceptedDefaultDelivery() async throws {
        let suite = try isolatedDefaults()
        defer { suite.defaults.removePersistentDomain(forName: suite.name) }
        var deliveries: [String] = []

        XCTAssertEqual(ChatAutoScrollPrefs.mode(in: suite.defaults), .atBottomOnly)
        DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("absent") }
        suite.defaults.set("future-mode", forKey: ChatAutoScrollPrefs.key)
        XCTAssertEqual(ChatAutoScrollPrefs.mode(in: suite.defaults), .atBottomOnly)
        DeferredChatFollow.deliver(in: suite.defaults) { deliveries.append("unknown") }

        XCTAssertEqual(deliveries, ["absent", "unknown"], "Absent/unknown modes retain already-accepted default delivery.")
    }
}
