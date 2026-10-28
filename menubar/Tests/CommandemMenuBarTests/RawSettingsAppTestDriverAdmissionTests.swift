#if DEBUG
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Post-change closed two-scenario admission controls. No app construction.
@MainActor
final class RawSettingsAppTestDriverAdmissionTests: XCTestCase {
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

    func testBothClosedScenariosAdmitOnlyTheirExactMarkerBytes() throws {
        XCTAssertEqual(AppTestDriverConfiguration.markerBytes,
            Data("{\"schema_version\":1,\"scenario\":\"s1-snippets-add-v1\"}\n".utf8))
        for scenario in [AppTestDriverConfiguration.scenarioID, AppTestDriverConfiguration.rawScenarioID] {
            let f = try fixture(scenario: scenario)
            var calls = 0
            XCTAssertTrue(try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment, run: {
                calls += 1; XCTAssertEqual($0.scenario, scenario)
            }))
            XCTAssertEqual(calls, 1)
            let opposite = scenario == AppTestDriverConfiguration.scenarioID
                ? AppTestDriverConfiguration.rawMarkerBytes : AppTestDriverConfiguration.markerBytes
            try opposite.write(to: f.root.appendingPathComponent(".commandem-app-test-driver.json"))
            XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment,
                run: { _ in XCTFail("CROSS_SCENARIO_MARKER_CONSTRUCTED_FIXTURE") })) {
                XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .invalidMarker)
            }
        }
    }
    func testRawConflictingHarnessAndExtraKeysPreserveClosedRefusalReasons() throws {
        let f = try fixture(scenario: AppTestDriverConfiguration.rawScenarioID)
        for key in ["COMMANDEM_PRIVATE_DEMO", "POLARIS_PRIVATE_DEMO_ROOT", "COMMANDEM_LIVE_SNAPSHOT"] {
            var env = f.environment; env[key] = "1"
            XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: env,
                run: { _ in XCTFail("CONFLICT_CONSTRUCTED_FIXTURE") })) {
                XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .conflictingHarness)
            }
        }
        var env = f.environment; env["COMMANDEM_DEBUG_APP_TEST_DRIVER_EXTRA"] = "1"
        XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: env,
            run: { _ in XCTFail("EXTRA_KEY_CONSTRUCTED_FIXTURE") })) {
            XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .incompleteRequest)
        }
    }
    func testRawStillRequiresPhysicalPrivateDirectoriesAndExactEnvironment() throws {
        let f = try fixture(scenario: AppTestDriverConfiguration.rawScenarioID)
        var env = f.environment; env["COMMANDEM_HOME"] = "/"
        XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: env,
            run: { _ in XCTFail("WRONG_ENVIRONMENT_CONSTRUCTED_FIXTURE") })) {
            XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .environmentMismatch)
        }
        let output = f.root.appendingPathComponent("output")
        try FileManager.default.removeItem(at: output)
        try FileManager.default.createSymbolicLink(at: output, withDestinationURL: f.root.appendingPathComponent("home"))
        XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment,
            run: { _ in XCTFail("SYMLINK_CONSTRUCTED_FIXTURE") })) {
            XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .unsafeDirectory)
        }
    }
}
#endif
