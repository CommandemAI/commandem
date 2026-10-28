#if DEBUG
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Existing API only. Root runs this on unchanged production before importing
// driver drafts. No NSApplication, window, model, or preference construction.
@MainActor
final class RawSettingsAppTestDriverExistingAPIBaselineTests: XCTestCase {
    private func fixture(scenario: String) throws -> (root: URL, environment: [String: String]) {
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("raw-driver-admission-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        for child in ["home", "tmp", "state", "support", "output"] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(child),
                withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
        let marker = root.appendingPathComponent(".commandem-app-test-driver.json")
        let bytes = Data("{\"schema_version\":1,\"scenario\":\"\(scenario)\"}\n".utf8)
        let fd = open(marker.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw CocoaError(.fileWriteUnknown) }
        defer { close(fd) }
        XCTAssertEqual(bytes.withUnsafeBytes { write(fd, $0.baseAddress, bytes.count) }, bytes.count)
        return (root, ["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": scenario,
             "COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": root.path,
             "HOME": root.appendingPathComponent("home").path,
             "CFFIXED_USER_HOME": root.appendingPathComponent("home").path,
             "TMPDIR": root.appendingPathComponent("tmp").path + "/",
             "COMMANDEM_HOME": root.appendingPathComponent("state").path,
             "COMMANDEM_SUPPORT_DIR": root.appendingPathComponent("support").path,
             "COMMANDEM_NO_DOTENV": "1"])
    }

    func testValidS1PrivateAdmissionRemainsHealthyWithoutAppConstruction() throws {
        let f = try fixture(scenario: "s1-snippets-add-v1")
        var calls = 0
        XCTAssertTrue(try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment, run: { config in
            calls += 1
            XCTAssertEqual(config.scenario, "s1-snippets-add-v1")
            XCTAssertEqual(config.root, f.root)
        }))
        XCTAssertEqual(calls, 1)
        for child in ["state", "output"] {
            XCTAssertTrue(try FileManager.default.contentsOfDirectory(atPath: f.root.appendingPathComponent(child).path).isEmpty)
        }
    }

    func testValidRawPrivateAdmissionIsIntendedUnsupportedREDOnExistingAPI() throws {
        let f = try fixture(scenario: "raw-settings-done-v1")
        var calls = 0
        do {
            let admitted = try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment, run: { config in
                calls += 1
                XCTAssertEqual(config.scenario, "raw-settings-done-v1")
            })
            XCTAssertTrue(admitted)
        } catch {
            XCTAssertEqual(calls, 0, "REFUSED_REQUEST_CONSTRUCTED_FIXTURE")
            XCTFail("RAW_SCENARIO_NOT_ADMITTED: \(error)")
            return
        }
        XCTAssertEqual(calls, 1, "RAW_SCENARIO_CONSTRUCTOR_NOT_REACHED")
    }

    func testMalformedAndDualHarnessRequestsRefuseWithoutAppConstruction() throws {
        var environments = [["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": "raw-settings-done-v1"],
                            ["COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": "/"]]
        for scenario in ["s1-snippets-add-v1", "raw-settings-done-v1"] {
            var environment = try fixture(scenario: scenario).environment
            environment["COMMANDEM_PRIVATE_DEMO"] = "1"
            environments.append(environment)
        }
        for environment in environments {
            var calls = 0
            XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: environment,
                run: { _ in calls += 1 }))
            XCTAssertEqual(calls, 0, "REFUSED_REQUEST_CONSTRUCTED_FIXTURE")
        }
    }
}
#endif
