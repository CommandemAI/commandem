import XCTest
@testable import CommandemMenuBar

final class LoginItemTests: XCTestCase {
    func testFreshInstallDoesNotRegisterAtLaunch() throws {
        let suite = "login-item-tests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        LoginItem.reconcileAtLaunch(defaults: defaults, bundlePath: "/Applications/Commandem.app",
                                  repair: { _ in XCTFail("Fresh installs have no registration to repair") })
    }

    func testExplicitChoiceControlsRepair() throws {
        let suite = "login-item-tests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let installed = "/Applications/Commandem.app"
        var repairs: [Bool] = []

        defaults.set(false, forKey: "loginItem.wanted")
        LoginItem.reconcileAtLaunch(defaults: defaults, bundlePath: installed) { repairs.append($0) }
        XCTAssertTrue(repairs.isEmpty)

        defaults.set(true, forKey: "loginItem.wanted")
        defaults.set(installed, forKey: "loginItem.registeredPath")
        LoginItem.reconcileAtLaunch(defaults: defaults, bundlePath: installed) { repairs.append($0) }
        LoginItem.reconcileAtLaunch(defaults: defaults, bundlePath: "/Applications/Moved.app") { repairs.append($0) }
        LoginItem.reconcileAtLaunch(defaults: defaults, bundlePath: "/tmp/Commandem.app") { repairs.append($0) }
        XCTAssertEqual(repairs, [false, true])
    }
}

/// Launch must not block on SMAppService (a synchronous launchd XPC call):
/// the status read and any re-register run off the main thread.
final class LoginItemOffMainTests: XCTestCase {
    func testReconcileRunsRepairOffMainAndCompletesOnMain() {
        let suite = "LoginItemOffMainTests." + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(true, forKey: "loginItem.wanted")
        let done = expectation(description: "reconcile completed")
        var repairOnMain: Bool?
        var completionOnMain: Bool?
        var repairs = 0
        XCTAssertTrue(Thread.isMainThread)
        LoginItem.reconcileAtLaunchOffMain(
            defaults: defaults, bundlePath: "/Applications/Commandem.app",
            repair: { _ in repairs += 1; repairOnMain = Thread.isMainThread },
            completion: { completionOnMain = Thread.isMainThread; done.fulfill() })
        wait(for: [done], timeout: 5)
        XCTAssertEqual(repairs, 1)
        XCTAssertEqual(repairOnMain, false, "LOGIN_ITEM_STATUS_MUST_NOT_RUN_ON_MAIN")
        XCTAssertEqual(completionOnMain, true, "LOGIN_ITEM_RESULT_PUBLISHED_ON_MAIN")
    }

    func testReconcileDoesNothingWithoutOptIn() {
        let suite = "LoginItemOffMainTests." + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let done = expectation(description: "reconcile completed")
        var repairs = 0
        LoginItem.reconcileAtLaunchOffMain(
            defaults: defaults, bundlePath: "/Applications/Commandem.app",
            repair: { _ in repairs += 1 }, completion: { done.fulfill() })
        wait(for: [done], timeout: 5)
        XCTAssertEqual(repairs, 0)
    }
}
