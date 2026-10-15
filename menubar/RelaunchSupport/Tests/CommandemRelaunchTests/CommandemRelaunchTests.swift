import Foundation
import XCTest
@testable import CommandemRelaunch

final class CommandemRelaunchTests: XCTestCase {
    func testStalePolicyAndOnceOnlyDelivery() {
        let launch = Date(timeIntervalSince1970: 1_000_000)
        var state = WatchState(launched: launch)
        XCTAssertNil(state.observe(installed: nil))
        XCTAssertNil(state.observe(installed: launch.addingTimeInterval(-1)))
        XCTAssertNil(state.observe(installed: launch.addingTimeInterval(5)))
        XCTAssertFalse(state.delivered)
        let newer = launch.addingTimeInterval(6)
        XCTAssertEqual(state.observe(installed: newer)?.installedAt, newer)
        XCTAssertTrue(state.delivered)
        XCTAssertNil(state.observe(installed: launch.addingTimeInterval(100)))
    }

    func testSnapshotSuppressionAndInvalidIntervals() {
        let config = CommandemRelaunch.Config(suppressWhenEnvSet: ["COMMANDEM_SNAPSHOT"])
        XCTAssertTrue(CommandemRelaunch.shouldWatch(config, environment: [:]))
        XCTAssertFalse(CommandemRelaunch.shouldWatch(config, environment: ["COMMANDEM_SNAPSHOT": ""]))
        for interval in [Double.nan, Double.infinity, 0, -1] {
            XCTAssertFalse(CommandemRelaunch.shouldWatch(.init(interval: interval), environment: [:]))
        }
    }

    @MainActor
    func testSpawnFailureNeverTerminatesAndSuccessLaunchesFirst() throws {
        let root = try fixture()
        let bundle = root.appendingPathComponent("Fixture.app")
        try makeBundle(bundle, executable: "Fixture", date: Date())
        var terminated = false
        XCTAssertFalse(CommandemRelaunch.launchThenTerminate(bundleURL: bundle,
            launch: { _ in false }, terminate: { terminated = true }))
        XCTAssertFalse(terminated)
        var steps: [String] = []
        XCTAssertTrue(CommandemRelaunch.launchThenTerminate(bundleURL: bundle,
            launch: { _ in steps.append("spawn"); return true }, terminate: { steps.append("terminate") }))
        XCTAssertEqual(steps, ["spawn", "terminate"])
    }

    /// `notify` is the caller's hook for a durable, self-describing log line
    /// at each step (AppUpdateWatch writes these to update_watch.log so a
    /// future stuck relaunch is visible there, not only in a hang sample).
    /// It must fire exactly around the two real events -- never on a spawn
    /// failure, and always "helper spawned" strictly before "terminate
    /// requested" strictly before terminate() itself runs.
    @MainActor
    func testNotifyFiresAroundSpawnAndTerminateOnlyOnSuccess() throws {
        let root = try fixture()
        let bundle = root.appendingPathComponent("Fixture.app")
        try makeBundle(bundle, executable: "Fixture", date: Date())

        var failureNotes: [String] = []
        XCTAssertFalse(CommandemRelaunch.launchThenTerminate(bundleURL: bundle,
            launch: { _ in false }, terminate: {}, notify: { failureNotes.append($0) }))
        XCTAssertEqual(failureNotes, [], "a failed spawn must not claim the helper spawned or terminate was requested")

        var steps: [String] = []
        XCTAssertTrue(CommandemRelaunch.launchThenTerminate(bundleURL: bundle,
            launch: { _ in steps.append("spawn"); return true },
            terminate: { steps.append("terminate") },
            notify: { steps.append("notify: \($0)") }))
        XCTAssertEqual(steps, ["spawn", "notify: helper spawned", "notify: terminate requested", "terminate"])
    }

    private func fixture() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { try FileManager.default.removeItem(at: root) }
        return root
    }

    private func makeBundle(_ url: URL, executable: String, date: Date) throws {
        let contents = url.appendingPathComponent("Contents")
        let binaries = contents.appendingPathComponent("MacOS")
        try FileManager.default.createDirectory(at: binaries, withIntermediateDirectories: true)
        let info = try PropertyListSerialization.data(fromPropertyList: ["CFBundleExecutable": executable],
                                                     format: .xml, options: 0)
        try info.write(to: contents.appendingPathComponent("Info.plist"))
        if CommandemRelaunch.validExecutableName(executable) {
            let file = binaries.appendingPathComponent(executable)
            try Data("fixture".utf8).write(to: file)
            try FileManager.default.setAttributes([.modificationDate: date], ofItemAtPath: file.path)
        }
    }

    func testBundleReadObservesAtomicReplacementAtSamePath() throws {
        let root = try fixture()
        let installed = root.appendingPathComponent("Fixture.app")
        let launch = Date(timeIntervalSince1970: 1_000_000)
        try makeBundle(installed, executable: "first", date: launch)
        XCTAssertEqual(CommandemRelaunch.installedBuildDate(bundleURL: installed), launch)
        let replacement = root.appendingPathComponent("Replacement.app")
        let newer = launch.addingTimeInterval(600)
        try makeBundle(replacement, executable: "second", date: newer)
        try FileManager.default.moveItem(at: installed, to: root.appendingPathComponent("Old.app"))
        try FileManager.default.moveItem(at: replacement, to: installed)
        XCTAssertEqual(CommandemRelaunch.installedBuildDate(bundleURL: installed), newer)
        XCTAssertTrue(CommandemRelaunch.isStale(
            installed: CommandemRelaunch.installedBuildDate(bundleURL: installed), launched: launch))
    }

    func testMissingMalformedAndTraversalMetadataNeverInferUpdate() throws {
        let root = try fixture()
        let installed = root.appendingPathComponent("Fixture.app")
        XCTAssertNil(CommandemRelaunch.installedBuildDate(bundleURL: installed))
        for name in ["", ".", "..", "../../private", "/absolute", "other\\name", "line\nbreak"] {
            try makeBundle(installed, executable: name, date: Date())
            XCTAssertNil(CommandemRelaunch.installedBuildDate(bundleURL: installed), name)
        }
        try Data("not a plist".utf8).write(to: installed.appendingPathComponent("Contents/Info.plist"))
        XCTAssertNil(CommandemRelaunch.installedBuildDate(bundleURL: installed))
    }

    func testHelperArgumentsArePositionalAndValidateInputs() throws {
        let root = try fixture()
        let odd = root.appendingPathComponent("Spaces ' $VALUE; $(printf injected).app")
        let args = try XCTUnwrap(CommandemRelaunch.helperArguments(parentPID: 1234, bundleURL: odd, timeout: 60))
        XCTAssertEqual(args[4], odd.path)
        XCTAssertFalse(args[1].contains(odd.path))
        XCTAssertEqual(args[5], "/usr/bin/open")
        for pid: Int32 in [-1, 0, 1] {
            XCTAssertNil(CommandemRelaunch.helperArguments(parentPID: pid, bundleURL: odd, timeout: 60))
        }
        XCTAssertNil(CommandemRelaunch.helperArguments(parentPID: 1234, bundleURL: odd, timeout: 0))
        XCTAssertNil(CommandemRelaunch.helperArguments(parentPID: 1234, bundleURL: odd, timeout: 121))
        XCTAssertNil(CommandemRelaunch.helperArguments(parentPID: 1234,
            bundleURL: URL(string: "https://example.invalid/Fixture.app")!, timeout: 60))
        XCTAssertNil(CommandemRelaunch.helperArguments(parentPID: 1234,
            bundleURL: root.appendingPathComponent("not-an-app"), timeout: 60))
    }

    private func sleepingParent(_ duration: String) throws -> Process {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/sleep")
        process.arguments = [duration]
        try process.run()
        addTeardownBlock {
            if process.isRunning { process.terminate() }
            process.waitUntilExit()
        }
        return process
    }

    private func runHelper(_ parent: Process, bundle: URL, timeout: Int) throws -> (Int32, String) {
        let process = Process()
        let output = Pipe()
        process.executableURL = URL(fileURLWithPath: "/bin/sh")
        process.arguments = try XCTUnwrap(CommandemRelaunch.helperArguments(
            parentPID: parent.processIdentifier, bundleURL: bundle, timeout: timeout, opener: "/bin/echo"))
        process.environment = ["PATH": "/usr/bin:/bin", "LC_ALL": "C"]
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        try process.run()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        return (process.terminationStatus, String(decoding: data, as: UTF8.self))
    }

    func testActualHelperNeverOpensWhileParentRemainsAlive() throws {
        let root = try fixture()
        let parent = try sleepingParent("10")
        let result = try runHelper(parent, bundle: root.appendingPathComponent("Fixture.app"), timeout: 1)
        XCTAssertEqual(result.0, 75)
        XCTAssertEqual(result.1, "")
        XCTAssertTrue(parent.isRunning, "helper must not signal or kill the parent")
    }

    func testActualHelperOpensExactlyOnceAfterParentExitsWithLiteralPath() throws {
        let root = try fixture()
        let parent = try sleepingParent("0.1")
        let bundle = root.appendingPathComponent("Spaces ' $VALUE; $(printf injected).app")
        let result = try runHelper(parent, bundle: bundle, timeout: 5)
        XCTAssertEqual(result.0, 0)
        XCTAssertEqual(result.1, bundle.path + "\n")
        XCTAssertFalse(parent.isRunning)
    }
}
