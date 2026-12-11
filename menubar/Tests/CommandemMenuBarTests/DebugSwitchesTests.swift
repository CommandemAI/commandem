import Foundation
import XCTest
@testable import CommandemMenuBar

/// Stored debug switches (Mission m-1bc9e5a5). Private support dir only; the
/// real support directory is never read or written.
final class DebugSwitchesTests: XCTestCase {
    private var dir: URL!

    override func setUp() {
        dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("debug-switches-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }
    override func tearDown() { try? FileManager.default.removeItem(at: dir) }

    func testStoredSwitchAnswersWhenEnvironmentIsUnset() throws {
        try DebugSwitches.save(["TRACE_CHANGES": "1"], supportDir: dir)
        let stored = DebugSwitches.load(supportDir: dir)
        XCTAssertEqual(DebugSwitches.value("TRACE_CHANGES", environment: [:], stored: stored), "1")
    }

    func testEnvironmentWinsOverStored() {
        let stored = ["TRACE_CHANGES": "1"]
        XCTAssertEqual(DebugSwitches.value("TRACE_CHANGES",
            environment: ["COMMANDEM_TRACE_CHANGES": "0"], stored: stored), "0")
        XCTAssertEqual(DebugSwitches.value("TRACE_CHANGES",
            environment: ["POLARIS_TRACE_CHANGES": "0"], stored: stored), "0")
    }

    func testDefaultOnSwitchTurnsOffOnlyWithZero() throws {
        let renders = try XCTUnwrap(DebugSwitches.known.first { $0.name == "TRACE_RENDERS" })
        XCTAssertTrue(DebugSwitches.isOn(renders, environment: [:], stored: [:]))
        XCTAssertFalse(DebugSwitches.isOn(renders, environment: [:], stored: ["TRACE_RENDERS": "0"]))
    }

    func testRedirectDoesNothingWhenNoTraceIsOn() {
        XCTAssertNil(DebugSwitches.redirectOutputIfNeeded(environment: [:], stored: [:], supportDir: dir))
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir.appendingPathComponent("diagnostics").path))
    }

    func testNewerSchemaIsNeverRewrittenAndCorruptIsQuarantined() throws {
        let url = DebugSwitches.fileURL(supportDir: dir)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(#"{"schema":9,"switches":{"X":"1"}}"#.utf8).write(to: url)
        XCTAssertThrowsError(try DebugSwitches.save([:], supportDir: dir))
        try Data("not json".utf8).write(to: url)
        try DebugSwitches.save(["TRACE_LINKS": "1"], supportDir: dir)
        XCTAssertTrue(FileManager.default.fileExists(atPath: url.appendingPathExtension("corrupt").path))
        XCTAssertEqual(DebugSwitches.load(supportDir: dir)["TRACE_LINKS"], "1")
    }

    func testXCTestNeverReadsRealSupportDir() {
        XCTAssertFalse(DebugSwitches.storedLookupAllowed(environment: ["XCTestConfigurationFilePath": "x"]))
        XCTAssertTrue(DebugSwitches.storedLookupAllowed(
            environment: ["XCTestConfigurationFilePath": "x", "COMMANDEM_SUPPORT_DIR": "/tmp/p"]))
    }

    func testSourceCheckoutHiddenWithoutBuildScript() {
        XCTAssertNil(DevInstallRunner.sourceCheckout(environment: ["COMMANDEM_REPO_DIR": dir.path], home: dir.path))
    }
}
