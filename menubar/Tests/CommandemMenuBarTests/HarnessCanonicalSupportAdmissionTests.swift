#if DEBUG
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Existing explicit-input admission only. No App/model/defaults construction,
/// process-environment mutation, provider, executable, or owner state access.
@MainActor
final class HarnessCanonicalSupportAdmissionTests: XCTestCase {
    private struct Fixture {
        let root: URL
        let state: URL
        let registry: Data
        var environment: [String: String]
    }

    private func fixture(scenario: String) throws -> Fixture {
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("driver-support-root-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        func child(_ name: String) -> URL { root.appendingPathComponent(name) }
        for name in ["home", "tmp", "state", "state/projects", "support", "output", "workspace"] {
            try FileManager.default.createDirectory(at: child(name), withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
        }
        func file(_ name: String, _ bytes: Data) throws {
            try bytes.write(to: child(name), options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: child(name).path)
        }
        let marker = Data("{\"schema_version\":1,\"scenario\":\"\(scenario)\"}\n".utf8)
        try file(".commandem-app-test-driver.json", marker)
        let registry = Data("name = \"CedarFixture\"\nworking_dir = \"\(child("workspace").path)\"\nforge = \"none\"\n".utf8)
        try file("state/projects/CedarFixture.toml", registry)
        try file("state/agents.runner.stop", Data("stop\n".utf8))
        return Fixture(root: root, state: child("state"), registry: registry, environment: [
            "COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": scenario,
            "COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": root.path,
            "HOME": child("home").path, "CFFIXED_USER_HOME": child("home").path,
            "TMPDIR": child("tmp").path + "/", "COMMANDEM_NO_DOTENV": "1",
            "COMMANDEM_HOME": child("state").path, "COMMANDEM_SUPPORT_DIR": child("state").path
        ])
    }

    func testSettingsDriverAdmitsOnePrivateSeedAndBrakeRoot() throws {
        for scenario in [AppTestDriverConfiguration.scenarioID, AppTestDriverConfiguration.rawScenarioID] {
            let fixture = try fixture(scenario: scenario)
            let environment = fixture.environment
            XCTAssertEqual(environment["COMMANDEM_HOME"], environment["COMMANDEM_SUPPORT_DIR"])
            let support = CommandemSupportDir.resolve(environment: environment,
                applicationSupport: fixture.root.appendingPathComponent("unused-fallback"))
            XCTAssertEqual(support.path, fixture.state.path)
            var calls = 0
            XCTAssertTrue(try AppTestDriverLaunch.dispatchIfRequested(environment: environment, run: { config in
                calls += 1
                XCTAssertEqual(config.root.path, fixture.root.path)
                XCTAssertEqual(config.scenario, scenario)
            }), "UNIFIED_STATE_ROOT_MUST_ADMIT")
            XCTAssertEqual(calls, 1)
            XCTAssertEqual(try Data(contentsOf: support.appendingPathComponent("projects/CedarFixture.toml")), fixture.registry)
            XCTAssertEqual(try Data(contentsOf: support.appendingPathComponent("agents.runner.stop")), Data("stop\n".utf8))
            XCTAssertTrue(try FileManager.default.contentsOfDirectory(atPath: fixture.root.appendingPathComponent("support").path).isEmpty)
        }
    }

    func testSettingsDriverRefusesOldSplitBeforeConstruction() throws {
        for scenario in [AppTestDriverConfiguration.scenarioID, AppTestDriverConfiguration.rawScenarioID] {
            var fixture = try fixture(scenario: scenario)
            fixture.environment["COMMANDEM_SUPPORT_DIR"] = fixture.root.appendingPathComponent("support").path
            var calls = 0
            XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: fixture.environment,
                run: { _ in calls += 1 }), "SPLIT_STATE_ROOT_MUST_REFUSE") {
                XCTAssertEqual($0 as? AppTestDriverConfiguration.Refusal, .environmentMismatch)
            }
            XCTAssertEqual(calls, 0, "SPLIT_STATE_ROOT_MUST_NOT_CONSTRUCT_FIXTURE")
            XCTAssertEqual(try Data(contentsOf: fixture.state.appendingPathComponent("projects/CedarFixture.toml")), fixture.registry)
            XCTAssertEqual(try Data(contentsOf: fixture.state.appendingPathComponent("agents.runner.stop")), Data("stop\n".utf8))
        }
    }
}
#endif
