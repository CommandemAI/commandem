import Foundation
import Darwin
import UserNotifications
import XCTest
@testable import CommandemMenuBar

final class NotificationAuthorizationTests: XCTestCase {
    private final class Probe {
        var statusReplies: [(Int) -> Void] = []
        var requestReply: ((Bool, Error?) -> Void)?
        var requestCount = 0
        var deliveredRequestCount = 0
        var deliveredSettings: [Int] = []

        func deliverStatus(_ status: Int, index: Int = 0) {
            deliveredSettings.append(status)
            statusReplies[index](status)
        }

        func deliverRequest(granted: Bool, error: Error? = nil) {
            deliveredRequestCount += 1
            requestReply?(granted, error)
        }

        var access: NotificationManager.AuthorizationAccess {
            .init(readStatus: { [weak self] in self?.statusReplies.append($0) }, request: { [weak self] in
                guard let self else { return }
                self.requestCount += 1
                self.requestReply = $0
            })
        }
    }

    // One owned, sequential XCTest worker only. Both access closures are fake;
    // this must never call bootstrap(), UNUserNotificationCenter or a provider.
    func testLiveSnapshotAndSoakDoNotAttemptInjectedAuthorization() {
        let keys = ["COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                    "COMMANDEM_SOAK", "POLARIS_SOAK"]
        func arm(key activeKey: String?, value: String = "1", check: (NotificationManager, Probe) -> Void) {
            let previous = keys.map { key in (key, getenv(key).map { String(cString: $0) }) }
            defer {
                for (key, value) in previous {
                    let result = value.map { setenv(key, $0, 1) } ?? unsetenv(key)
                    XCTAssertEqual(result, 0, "Owned test environment restoration must succeed")
                }
            }
            for key in keys {
                guard unsetenv(key) == 0 else { return XCTFail("Invalid fixture: cannot clear owned worker environment") }
            }
            if let activeKey {
                guard setenv(activeKey, value, 1) == 0,
                      ProcessInfo.processInfo.environment[activeKey] == value else {
                    return XCTFail("Invalid fixture: live/soak treatment was not visible to ProcessInfo")
                }
            } else {
                guard keys.allSatisfy({ ProcessInfo.processInfo.environment[$0] == nil }) else {
                    return XCTFail("Invalid ordinary control: an automation flag is still visible")
                }
            }
            let manager = NotificationManager()
            let probe = Probe()
            manager.bootstrapAuthorization(using: probe.access) // Exact existing production helper seam.
            check(manager, probe)
        }

        // Calibrate the real helper/access path before expecting automation refusal.
        arm(key: nil) { manager, probe in
            XCTAssertEqual(probe.statusReplies.count, 1)
            XCTAssertEqual(probe.requestCount, 1, "Ordinary launch still requests authorization once")
            XCTAssertNotNil(probe.requestReply)
            XCTAssertFalse(manager.nativeSubmissionAuthorized)
        }
        for (key, value) in [("COMMANDEM_LIVE_SNAPSHOT", "/synthetic/captures"), ("COMMANDEM_SOAK", "1")] {
            arm(key: key, value: value) { manager, probe in
                XCTAssertEqual(probe.requestCount, 0, "\(key) must not attempt notification authorization")
                XCTAssertEqual(probe.statusReplies.count, 0, "\(key) should not query live authorization settings")
                XCTAssertFalse(manager.nativeSubmissionAuthorized)
            }
        }
    }

    private func checkDeliveredStatus(_ status: Int, expected: Bool,
                                      file: StaticString = #filePath, line: UInt = #line) {
        let manager = NotificationManager()
        let probe = Probe()
        manager.bootstrapAuthorization(using: probe.access)
        guard probe.statusReplies.count == 1 else {
            XCTFail("settings callback registration was not delivered; invalid observation fixture", file: file, line: line)
            return
        }
        XCTAssertEqual(probe.requestCount, 1, "existing authorization request policy is preserved", file: file, line: line)
        XCTAssertNotNil(probe.requestReply, file: file, line: line)
        probe.deliverStatus(status)
        XCTAssertEqual(probe.deliveredSettings, [status], file: file, line: line)
        XCTAssertEqual(probe.deliveredRequestCount, 0, "request callback remains deliberately held", file: file, line: line)
        XCTAssertEqual(manager.nativeSubmissionAuthorized, expected,
                       "delivered status must control native eligibility before request completion", file: file, line: line)
    }

    func testAlreadyAuthorizedSettingsBeforeHeldRequestChooseNative() {
        checkDeliveredStatus(UNAuthorizationStatus.authorized.rawValue, expected: true)
    }

    func testProvisionalSettingsBeforeHeldRequestChooseNative() {
        checkDeliveredStatus(UNAuthorizationStatus.provisional.rawValue, expected: true)
    }

    func testDeniedSettingsChooseFallback() {
        checkDeliveredStatus(UNAuthorizationStatus.denied.rawValue, expected: false)
    }

    func testUndeterminedSettingsChooseFallback() {
        checkDeliveredStatus(UNAuthorizationStatus.notDetermined.rawValue, expected: false)
    }

    func testUnknownSettingsChooseFallback() {
        checkDeliveredStatus(999, expected: false)
    }

    func testGrantedRequestFencesLateInitialSettingsAndRefreshesOnce() {
        let manager = NotificationManager()
        let probe = Probe()
        manager.bootstrapAuthorization(using: probe.access)
        probe.deliverRequest(granted: true)
        guard probe.statusReplies.count == 2 else {
            return XCTFail("request outcome must register one fresh passive read")
        }
        XCTAssertTrue(manager.nativeSubmissionAuthorized)
        probe.deliverStatus(UNAuthorizationStatus.denied.rawValue, index: 0)
        XCTAssertTrue(manager.nativeSubmissionAuthorized, "late initial denial must not replace the newer grant")
        probe.deliverStatus(UNAuthorizationStatus.denied.rawValue, index: 1)
        XCTAssertFalse(manager.nativeSubmissionAuthorized, "fresh settings are authoritative")
        XCTAssertEqual(probe.requestCount, 1, "refresh must never request permission again")
        XCTAssertEqual(probe.deliveredRequestCount, 1)
    }

    func testDeniedRequestWithErrorFencesLateInitialGrantAndAcceptsFreshProvisional() {
        let manager = NotificationManager()
        let probe = Probe()
        manager.bootstrapAuthorization(using: probe.access)
        probe.deliverRequest(granted: false, error: NSError(domain: "synthetic", code: 1))
        guard probe.statusReplies.count == 2 else { return XCTFail("missing fresh settings read") }
        XCTAssertFalse(manager.nativeSubmissionAuthorized)
        probe.deliverStatus(UNAuthorizationStatus.authorized.rawValue, index: 0)
        XCTAssertFalse(manager.nativeSubmissionAuthorized, "late initial grant must not replace the newer denial")
        probe.deliverStatus(UNAuthorizationStatus.provisional.rawValue, index: 1)
        XCTAssertTrue(manager.nativeSubmissionAuthorized)
        XCTAssertEqual(probe.requestCount, 1)
    }

    func testInitialSettingsThenDeniedRequestThenUnknownRefresh() {
        let manager = NotificationManager()
        let probe = Probe()
        manager.bootstrapAuthorization(using: probe.access)
        probe.deliverStatus(UNAuthorizationStatus.authorized.rawValue)
        XCTAssertTrue(manager.nativeSubmissionAuthorized)
        probe.deliverRequest(granted: false)
        guard probe.statusReplies.count == 2 else { return XCTFail("missing fresh settings read") }
        XCTAssertFalse(manager.nativeSubmissionAuthorized)
        probe.deliverStatus(999, index: 1)
        XCTAssertFalse(manager.nativeSubmissionAuthorized)
        XCTAssertEqual(probe.requestCount, 1)
    }

    func testInitialDenialThenGrantedRequestKeepsExistingBoolSemanticsEvenWithError() {
        let manager = NotificationManager()
        let probe = Probe()
        manager.bootstrapAuthorization(using: probe.access)
        probe.deliverStatus(UNAuthorizationStatus.denied.rawValue)
        probe.deliverRequest(granted: true, error: NSError(domain: "synthetic", code: 2))
        guard probe.statusReplies.count == 2 else { return XCTFail("missing fresh settings read") }
        XCTAssertTrue(manager.nativeSubmissionAuthorized, "preserve the existing granted Bool semantics")
        probe.deliverStatus(UNAuthorizationStatus.authorized.rawValue, index: 1)
        XCTAssertTrue(manager.nativeSubmissionAuthorized)
        XCTAssertEqual(probe.requestCount, 1)
    }

    private final class ManagerBox: @unchecked Sendable {
        let manager = NotificationManager()
    }

    func testInjectedCallsCanReenterSnapshotFromBackgroundWithoutMainHop() {
        let box = ManagerBox()
        let completed = expectation(description: "background injected lifecycle completes")
        DispatchQueue.global().async {
            XCTAssertFalse(Thread.isMainThread)
            var reads = 0
            box.manager.bootstrapAuthorization(using: .init(readStatus: { completion in
                reads += 1
                _ = box.manager.nativeSubmissionAuthorized // reentrant while access executes
                completion(reads == 1 ? UNAuthorizationStatus.authorized.rawValue : UNAuthorizationStatus.denied.rawValue)
            }, request: { completion in
                XCTAssertTrue(box.manager.nativeSubmissionAuthorized)
                completion(true, nil) // fresh passive read synchronously reenters access
                XCTAssertFalse(box.manager.nativeSubmissionAuthorized)
            }))
            XCTAssertEqual(reads, 2)
            completed.fulfill()
        }
        wait(for: [completed], timeout: 5)
    }

    func testConcurrentSnapshotsAndCompletionsHaveDeterministicFinalFence() {
        let state = NotificationAuthorizationState()
        let oldGeneration = state.settingsGeneration
        DispatchQueue.concurrentPerform(iterations: 64) { index in
            state.completeRequest(granted: index.isMultiple(of: 2))
            _ = state.nativeEligible
            state.observe(status: UNAuthorizationStatus.authorized.rawValue, generation: oldGeneration)
        }
        state.completeRequest(granted: false)
        state.observe(status: UNAuthorizationStatus.authorized.rawValue, generation: oldGeneration)
        XCTAssertFalse(state.nativeEligible)
        state.observe(status: UNAuthorizationStatus.provisional.rawValue, generation: state.settingsGeneration)
        XCTAssertTrue(state.nativeEligible)
    }

    func testActualResourceHasAutomationPurposeDescription() throws {
        let menubar = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let resource = menubar.appendingPathComponent("Resources/Info.plist")
        let data = try Data(contentsOf: resource)
        let plist = try PropertyListSerialization.propertyList(from: data, options: [], format: nil)
        let dictionary = try XCTUnwrap(plist as? [String: Any])
        let description = try XCTUnwrap(dictionary["NSAppleEventsUsageDescription"] as? String,
                                       "existing Automation actions need an honest bundle purpose description")
        XCTAssertFalse(description.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
    }
}
