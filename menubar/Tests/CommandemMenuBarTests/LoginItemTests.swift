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
