#if DEBUG
import AppKit
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AppTestDriverAdmissionTests: XCTestCase {
    private struct Fixture {
        let root: URL
        var environment: [String: String] {
            ["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": "s1-snippets-add-v1",
             "COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": root.path,
             "HOME": root.appendingPathComponent("home").path,
             "CFFIXED_USER_HOME": root.appendingPathComponent("home").path,
             "TMPDIR": root.appendingPathComponent("tmp").path + "/",
             "COMMANDEM_HOME": root.appendingPathComponent("state").path,
             "COMMANDEM_SUPPORT_DIR": root.appendingPathComponent("support").path,
             "COMMANDEM_NO_DOTENV": "1"]
        }
    }

    private func fixture() throws -> Fixture {
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("driver-admission-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        for name in ["home", "tmp", "state", "support", "output"] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(name),
                withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
        let marker = root.appendingPathComponent(".commandem-app-test-driver.json")
        let fd = open(marker.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw CocoaError(.fileWriteUnknown) }
        let data = AppTestDriverConfiguration.markerBytes
        let count = data.withUnsafeBytes { write(fd, $0.baseAddress, data.count) }
        close(fd)
        XCTAssertEqual(count, data.count)
        return Fixture(root: root)
    }

    private func assertRefused(_ environment: [String: String],
                               file: StaticString = #filePath, line: UInt = #line) {
        var driver = 0
        // Inject the construction callback so a broken refusal reports a
        // semantic failure, rather than launching/exiting the XCTest process.
        // The unchanged existing-entry baseline separately covers dispatch.
        XCTAssertThrowsError(try AppTestDriverLaunch.dispatchIfRequested(environment: environment,
            run: { _ in driver += 1 }), file: file, line: line)
        XCTAssertEqual(driver, 0,
                       "Admission refusal precedes fixture construction", file: file, line: line)
    }

    func testAbsentRequestIsInactiveAndPreservesNormalCallback() throws {
        var driver = 0, normal = 0, privateApp = 0
        XCTAssertFalse(try AppTestDriverLaunch.dispatchIfRequested(environment: [:], run: { _ in driver += 1 }))
        try PrivateDemoLaunch.dispatch(environment: [:], normal: { normal += 1 }, privateDemo: { _ in privateApp += 1 })
        XCTAssertEqual(driver, 0)
        XCTAssertEqual(normal, 1)
        XCTAssertEqual(privateApp, 0)
    }

    func testValidPrivateRequestInvokesOnlySuppliedFixtureConstructor() throws {
        let f = try fixture()
        var calls = 0
        XCTAssertTrue(try AppTestDriverLaunch.dispatchIfRequested(environment: f.environment, run: { config in
            calls += 1
            XCTAssertEqual(config.root.path, f.root.path)
            XCTAssertEqual(config.output.path, f.root.appendingPathComponent("output").path)
            XCTAssertEqual(config.scenario, "s1-snippets-add-v1")
        }))
        XCTAssertEqual(calls, 1)
        XCTAssertTrue(try FileManager.default.contentsOfDirectory(atPath: f.root.appendingPathComponent("output").path).isEmpty)
    }

    func testIncompleteUnsupportedUnknownAndConflictingRequestsRefuseBeforeConstruction() throws {
        for env in [["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": ""],
                    ["COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": "/"],
                    ["COMMANDEM_DEBUG_APP_TEST_DRIVER_UNKNOWN": "1"]] { assertRefused(env) }
        let f = try fixture()
        for (key, value) in [("COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO", "unsupported"),
                             ("COMMANDEM_DEBUG_APP_TEST_DRIVER_EXTRA", "1"),
                             ("COMMANDEM_PRIVATE_DEMO", "1"), ("COMMANDEM_LIVE_SNAPSHOT", "1")] {
            var env = f.environment
            env[key] = value
            assertRefused(env)
        }
    }

    func testPrivateDirectoryEnvironmentAndOwnershipMustMatch() throws {
        let f = try fixture()
        for key in ["HOME", "CFFIXED_USER_HOME", "TMPDIR", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] {
            var env = f.environment
            env[key] = "/"
            assertRefused(env)
        }
        var env = f.environment
        env["COMMANDEM_NO_DOTENV"] = "0"
        assertRefused(env)
        XCTAssertThrowsError(try AppTestDriverConfiguration.validate(environment: f.environment, uid: getuid() &+ 1))
    }

    func testPhysicalRootAliasAndLinkedPrivateDirectoryRefuse() throws {
        let f = try fixture()
        var env = f.environment
        env["COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT"] = f.root.path.replacingOccurrences(of: "/private/tmp/", with: "/tmp/")
        assertRefused(env)
        let ownOutput = f.root.appendingPathComponent("output")
        try FileManager.default.removeItem(at: ownOutput)
        try FileManager.default.createSymbolicLink(at: ownOutput,
            withDestinationURL: f.root.appendingPathComponent("home"))
        assertRefused(f.environment)
    }

    func testMarkerMustBeExactOwnedRegularSingleLinkData() throws {
        let f = try fixture()
        let marker = f.root.appendingPathComponent(".commandem-app-test-driver.json")
        for bytes in [Data(), Data("{\"schema_version\":1,\"schema_version\":1}".utf8),
                      Data(repeating: 65, count: 4096)] {
            try bytes.write(to: marker)
            assertRefused(f.environment)
        }
        try AppTestDriverConfiguration.markerBytes.write(to: marker)
        let extra = f.root.appendingPathComponent("marker-hardlink")
        XCTAssertEqual(link(marker.path, extra.path), 0)
        assertRefused(f.environment)
        try FileManager.default.removeItem(at: extra)
        try FileManager.default.removeItem(at: marker)
        try FileManager.default.createSymbolicLink(at: marker,
            withDestinationURL: f.root.appendingPathComponent("home"))
        assertRefused(f.environment)
    }

    func testAdmittedMarkerDoesNotAuthorizeProviderOrDefaultStoreWork() throws {
        let f = try fixture()
        let before = try FileManager.default.contentsOfDirectory(atPath: f.root.appendingPathComponent("state").path)
        _ = try AppTestDriverConfiguration.validate(environment: f.environment)
        let after = try FileManager.default.contentsOfDirectory(atPath: f.root.appendingPathComponent("state").path)
        XCTAssertEqual(before, after)
        XCTAssertTrue(after.isEmpty)
    }
}
#endif
