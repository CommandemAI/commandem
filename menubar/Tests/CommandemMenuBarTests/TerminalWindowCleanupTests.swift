import Foundation
import XCTest
@testable import CommandemMenuBar

final class TerminalWindowCleanupTests: XCTestCase {
    func testSeededDemoNeverSubmitsOwnerTerminalCleanup() {
        var submitted = false
        closeCommandemTerminalWindows(environment: ["COMMANDEM_SEEDED_DEMO": "1"]) { _ in
            submitted = true
        }
        XCTAssertFalse(submitted)
    }
    private func launches(environment: [String: String]) -> [Process] {
        var submitted: [Process] = []
        closeCommandemTerminalWindows(environment: environment, canAutomateTerminal: { true }) {
            submitted.append($0)
        }
        return submitted
    }

    func testCanonicalSnapshotDoesNotSubmitTerminalCleanup() {
        XCTAssertEqual(launches(environment: ["COMMANDEM_SNAPSHOT": "/synthetic/capture"]).count, 0)
    }

    func testLegacySnapshotDoesNotSubmitTerminalCleanup() {
        XCTAssertEqual(launches(environment: ["POLARIS_SNAPSHOT": "/synthetic/capture"]).count, 0)
    }

    func testPresentEmptyCanonicalSnapshotStillDoesNotSubmitCleanup() {
        XCTAssertEqual(launches(environment: ["COMMANDEM_SNAPSHOT": ""]).count, 0)
    }

    func testPresentEmptyLegacySnapshotStillDoesNotSubmitCleanup() {
        XCTAssertEqual(launches(environment: ["POLARIS_SNAPSHOT": ""]).count, 0)
    }

    // The actual live route accepts canonical/legacy LIVE_SNAPSHOT and uses
    // canonical/legacy SOAK as its central provider-suppression guard. A
    // private support root alone does not isolate the user's Terminal windows.
    func testLiveSnapshotAndSoakDoNotSubmitOwnerTerminalCleanup() throws {
        try assertOrdinaryCleanup(environment: [:]) // Opposed healthy production arm.
        for key in ["COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                    "COMMANDEM_SOAK", "POLARIS_SOAK"] {
            for value in ["/synthetic/live-capture", ""] {
                XCTAssertEqual(launches(environment: [key: value]).count, 0,
                               "A present \(key) must not submit AppleEvents, including an empty value")
            }
        }
    }

    func testLifecycleCleanupWithoutExistingConsentDoesNotLaunchAppleScript() {
        var submitted = false
        var checked = false
        closeCommandemTerminalWindows(environment: [:], canAutomateTerminal: {
            checked = true
            return false
        }) { _ in submitted = true }
        XCTAssertTrue(checked)
        XCTAssertFalse(submitted)
    }

    func testOrdinaryQuitPreservesCleanupSubmission() throws {
        try assertOrdinaryCleanup(environment: [:])
    }

    func testPrivateSupportRootsDoNotDisableOrdinaryCleanup() throws {
        try assertOrdinaryCleanup(environment: [
            "HOME": "/synthetic/home",
            "COMMANDEM_HOME": "/synthetic/state",
            "COMMANDEM_SUPPORT_DIR": "/synthetic/state/commandem"
        ])
    }

    func testUnrelatedEnvironmentDoesNotDisableOrdinaryCleanup() throws {
        try assertOrdinaryCleanup(environment: ["COMMANDEM_DIAGNOSTIC_TEST": "1"])
    }

    private func assertOrdinaryCleanup(environment: [String: String],
                                       file: StaticString = #filePath, line: UInt = #line) throws {
        let submitted = launches(environment: environment)
        XCTAssertEqual(submitted.count, 1, file: file, line: line)
        let process = try XCTUnwrap(submitted.first, file: file, line: line)
        XCTAssertEqual(process.executableURL?.path, "/usr/bin/osascript", file: file, line: line)
        XCTAssertEqual(process.arguments?.first, "-e", file: file, line: line)
        let script = try XCTUnwrap(process.arguments?.last, file: file, line: line)
        XCTAssertFalse(script.contains("tell application \"System Events\""), file: file, line: line)
        XCTAssertTrue(script.contains("tell application \"Terminal\""), file: file, line: line)
        XCTAssertTrue(script.contains("tt starts with \"commandem: \""), file: file, line: line)
        XCTAssertTrue(script.contains("tt contains \"CommandemMenuBar\""), file: file, line: line)
        XCTAssertTrue(script.contains("tt is \"; exit\""), file: file, line: line)
        XCTAssertTrue(script.contains("close w"), file: file, line: line)
        XCTAssertTrue(process.standardOutput is FileHandle, file: file, line: line)
        XCTAssertTrue(process.standardError is FileHandle, file: file, line: line)
        XCTAssertNotNil(process.terminationHandler, file: file, line: line)
        XCTAssertFalse(process.isRunning, "The fake launcher must never execute AppleEvents", file: file, line: line)
    }
}
