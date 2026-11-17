import AppKit
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrivateDemoStartupTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private struct Fixture {
        let root: URL
        let cliDigest: String
        var environment: [String: String] {
            ["COMMANDEM_PRIVATE_DEMO": "1", "COMMANDEM_PRIVATE_DEMO_ROOT": root.path,
             "COMMANDEM_PRIVATE_DEMO_CLI": root.appendingPathComponent("bin/commandem").path,
             "COMMANDEM_HOME": root.appendingPathComponent("commandem").path,
             "COMMANDEM_SUPPORT_DIR": root.appendingPathComponent("commandem").path,
             "CODEX_HOME": root.appendingPathComponent("codex").path,
             "CLAUDE_CONFIG_DIR": root.appendingPathComponent("claude").path, "COMMANDEM_NO_DOTENV": "1",
             "COMMANDEM_PRIVATE_DEMO_CLI_SHA256": cliDigest]
        }
    }
    private func fixture(base: URL? = nil) throws -> Fixture {
        let root = (base ?? URL(fileURLWithPath: "/private/tmp", isDirectory: true))
            .appendingPathComponent("private-demo-contract-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        for child in ["commandem", "swift-support", "claude", "codex", "workspaces", "bin"] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(child), withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
        }
        for (name, bytes, mode) in [(".commandem-private-demo.json", "{\"schema_version\":1,\"purpose\":\"p2-private-demo\"}", 0o600),
                                   ("commandem/agents.runner.stop", "stop\n", 0o600), ("bin/commandem", "#!/bin/sh\nexit 97\n", 0o700)] {
            let url = root.appendingPathComponent(name)
            try Data(bytes.utf8).write(to: url)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: url.path)
        }
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        return Fixture(root: root, cliDigest: try PrivateDemoConfiguration.digest(root.appendingPathComponent("bin/commandem")))
    }

    private func assertRefused(_ environment: [String: String], file: StaticString = #filePath, line: UInt = #line) {
        var calls = 0
        XCTAssertThrowsError(try PrivateDemoLaunch.dispatch(environment: environment, normal: { calls += 1 },
                                                           privateDemo: { _ in calls += 1 }), file: file, line: line)
        XCTAssertEqual(calls, 0, "Refusal must precede either startup", file: file, line: line)
    }

    func testActualEntryDispatchPreservesNormalAndAdmitsOnlyExplicitPrivateRoot() throws {
        var normal = 0, privateCalls = 0
        try PrivateDemoLaunch.dispatch(environment: [:], normal: { normal += 1 }, privateDemo: { _ in privateCalls += 1 })
        XCTAssertEqual(normal, 1); XCTAssertEqual(privateCalls, 0)
        let f = try fixture()
        try PrivateDemoLaunch.dispatch(environment: f.environment, normal: { normal += 1 }, privateDemo: { config in
            XCTAssertEqual(config.root.path, f.root.path); privateCalls += 1
        })
        XCTAssertEqual(normal, 1); XCTAssertEqual(privateCalls, 1)
    }
    func testPhysicalPrivateTmpPathAdmitsAndItsPublicAliasRefuses() throws {
        let f = try fixture(base: URL(fileURLWithPath: "/private/tmp", isDirectory: true))
        XCTAssertEqual(PrivateDemoConfiguration.canonicalPath(f.root.path), f.root.path)
        var calls = 0
        try PrivateDemoLaunch.dispatch(environment: f.environment, normal: { XCTFail("Wrong branch") },
                                       privateDemo: { _ in calls += 1 })
        XCTAssertEqual(calls, 1)
        let alias = f.root.path.replacingOccurrences(of: "/private/tmp/", with: "/tmp/")
        assertRefused(f.environment.mapValues { $0.replacingOccurrences(of: f.root.path, with: alias) })
    }
    func testPrivateDemoBrakeUsesUnifiedSupportRootContract() throws {
        let f = try fixture()
        let admitted = try PrivateDemoConfiguration.validate(environment: f.environment)
        let brakeRoot = f.root.appendingPathComponent("commandem", isDirectory: true)
        let effective = CommandemSupportDir.resolve(environment: f.environment,
            applicationSupport: f.root.appendingPathComponent("unused-default", isDirectory: true))
        XCTAssertEqual(admitted.support.path, brakeRoot.path,
                       "Private UI state and the checked runner brake must share one root")
        XCTAssertEqual(effective.path, brakeRoot.path,
                       "The actual shared support resolver must select the checked brake root")
        XCTAssertEqual(try? Data(contentsOf: effective.appendingPathComponent("agents.runner.stop")),
                       Data("stop\n".utf8), "The actual runner support root must contain the admitted brake")

        var unified = f.environment
        unified["COMMANDEM_SUPPORT_DIR"] = brakeRoot.path
        XCTAssertNoThrow(try PrivateDemoConfiguration.validate(environment: unified))
        var split = unified
        split["COMMANDEM_SUPPORT_DIR"] = f.root.appendingPathComponent("swift-support").path
        assertRefused(split)
    }
    func testPartialBlankLegacyOrConflictingRequestsCannotFallThroughToNormalApp() throws {
        for env in [["COMMANDEM_PRIVATE_DEMO": ""], ["COMMANDEM_PRIVATE_DEMO_ROOT": "/"],
                    ["COMMANDEM_PRIVATE_DEMO_CLI": "/bin/true"], ["POLARIS_PRIVATE_DEMO": "1"]] { assertRefused(env) }
        let f = try fixture()
        for (key, bad) in [("COMMANDEM_PRIVATE_DEMO", "0"), ("COMMANDEM_PRIVATE_DEMO_ROOT", "relative"),
                           ("COMMANDEM_HOME", "/"), ("COMMANDEM_NO_DOTENV", "0"), ("COMMANDEM_PRIVATE_DEMO_CLI", "/bin/true"),
                           ("COMMANDEM_SNAPSHOT", ""), ("POLARIS_HOME", f.root.path)] {
            var env = f.environment; env[key] = bad; assertRefused(env)
        }
    }
    func testRootPermissionsMarkerProviderAndRunnerNegativesDiscriminate() throws {
        let f = try fixture()
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: f.root.path)
        assertRefused(f.environment)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: f.root.path)
        let marker = f.root.appendingPathComponent(".commandem-private-demo.json")
        let original = try Data(contentsOf: marker)
        for body in ["{\"schema_version\":true,\"purpose\":\"p2-private-demo\"}",
                     "{\"schema_version\":1,\"purpose\":\"wrong\"}",
                     "{\"schema_version\":1,\"schema_version\":1,\"purpose\":\"p2-private-demo\"}",
                     "{\"schema_version\":1,\"purpose\":\"p2-private-demo\",\"extra\":1}"] {
            try Data(body.utf8).write(to: marker); assertRefused(f.environment)
        }
        try original.write(to: marker)
        let privateHistory = f.root.appendingPathComponent("claude/history.jsonl")
        try Data("unreviewed".utf8).write(to: privateHistory); assertRefused(f.environment)
        try FileManager.default.removeItem(at: privateHistory)
        try FileManager.default.removeItem(at: f.root.appendingPathComponent("commandem/agents.runner.stop"))
        assertRefused(f.environment)
    }
    func testSymlinkCLIAndWorkspaceEntryRefuseBeforeCallbacks() throws {
        let f = try fixture()
        let cli = f.root.appendingPathComponent("bin/commandem")
        try FileManager.default.removeItem(at: cli)
        try FileManager.default.createSymbolicLink(at: cli, withDestinationURL: URL(fileURLWithPath: "/bin/true"))
        assertRefused(f.environment)
        let clean = try fixture()
        try FileManager.default.createSymbolicLink(at: clean.root.appendingPathComponent("workspaces/escape"),
                                                  withDestinationURL: URL(fileURLWithPath: "/"))
        assertRefused(clean.environment)
    }
    func testRootAliasMissingCLIAndIncompleteEnumerationRefuse() throws {
        let f = try fixture()
        let alias = f.root.deletingLastPathComponent().appendingPathComponent("private-demo-alias-" + UUID().uuidString)
        try FileManager.default.createSymbolicLink(at: alias, withDestinationURL: f.root)
        defer { try? FileManager.default.removeItem(at: alias) }
        assertRefused(f.environment.mapValues { $0.replacingOccurrences(of: f.root.path, with: alias.path) })
        let env = f.environment
        try FileManager.default.removeItem(at: f.root.appendingPathComponent("bin/commandem"))
        assertRefused(env)
        let clean = try fixture()
        let unreadable = clean.root.appendingPathComponent("workspaces/unreadable")
        try FileManager.default.createDirectory(at: unreadable, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o000])
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: unreadable.path) }
        guard geteuid() != 0 else { throw XCTSkip("Unreadable directory control needs a non-root test user") }
        assertRefused(clean.environment)
    }
    func testNotificationStoreHasOnlyInjectedMemoryPreferences() {
        let prefs = PrivateDemoMemoryPreferences()
        _ = NotificationCenterStore(defaults: prefs)
        XCTAssertNil(prefs.string(forKey: "commandem.notificationSeenObservations"))
        NotificationPreferences.setDelivery(.off, for: .approval, defaults: prefs)
        XCTAssertFalse(NotificationPreferences.includes(.approval, defaults: prefs))
        prefs.set(false, forKey: NotificationPreferences.feedKey)
        XCTAssertFalse(NotificationPreferences.feedEnabled(prefs))
        XCTAssertTrue(NotificationPreferences.feedEnabled(PrivateDemoMemoryPreferences()))
    }
    func testManifestMirroringIsDeliveredNormallyAndExcludedInPrivateModel() throws {
        let project = try PrivateDemoViewStore.Status.admitted(Data(status().utf8)).projects
        var normalCalls = 0, privateCalls = 0
        let normal = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                    manifestMirrorSync: { rows in normalCalls += 1; XCTAssertEqual(rows.first?.name, "Demo Atlas") })
        let isolated = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                     synchronizeManifestPreferences: false, manifestMirrorSync: { _ in privateCalls += 1 })
        normal.projects = project; isolated.projects = project
        XCTAssertEqual(normalCalls, 1); XCTAssertEqual(privateCalls, 0)
    }
    func testStaleBinaryPinAndHardLinksRefuse() throws {
        let f = try fixture()
        var env = f.environment
        env["COMMANDEM_PRIVATE_DEMO_CLI_SHA256"] = String(repeating: "0", count: 64)
        assertRefused(env)
        let original = f.environment
        try Data("changed binary".utf8).write(to: f.root.appendingPathComponent("bin/commandem"))
        assertRefused(original)
        let clean = try fixture()
        try FileManager.default.linkItem(at: clean.root.appendingPathComponent("bin/commandem"),
                                        to: clean.root.appendingPathComponent("bin/hardlink"))
        assertRefused(clean.environment)
    }
    func testPrivateDiagnosticsAndSemanticPreferencesNeverInvokeOwnerReadCallbacks() {
        var markerReads = 0, preferenceReads = 0, binaryReads: [String] = []
        XCTAssertFalse(CommandemExec.traceEnabled(environment: ["COMMANDEM_PRIVATE_DEMO": "", "POLARIS_PERF": "1"]) {
            markerReads += 1; return true
        })
        XCTAssertTrue(CommandemExec.traceEnabled(environment: [:]) { markerReads += 1; return true })
        XCTAssertEqual(markerReads, 1)
        XCTAssertEqual(StatusPalette.resolveStyle(privateRequested: true, readString: {
            preferenceReads += 1; return "stoplight"
        }, readBool: { preferenceReads += 1; return true }), .colorBlind)
        XCTAssertEqual(ControlDensityPrefs.resolveCurrent(privateRequested: true, readStored: {
            preferenceReads += 1; return "compact"
        }), ControlDensityPrefs.defaultName)
        XCTAssertEqual(preferenceReads, 0)
        XCTAssertEqual(StatusPalette.resolveStyle(privateRequested: false, readString: {
            preferenceReads += 1; return "stoplight"
        }, readBool: { preferenceReads += 1; return true }), .stoplight)
        XCTAssertEqual(preferenceReads, 1)
        let env = ["COMMANDEM_PRIVATE_DEMO": "1", "COMMANDEM_PRIVATE_DEMO_CLI": "/private/demo/bin/commandem"]
        XCTAssertEqual(CommandemExec.commandemBinaryPath(environment: env, isExecutable: {
            binaryReads.append($0); return true
        }), "/private/demo/bin/commandem")
        XCTAssertEqual(binaryReads, ["/private/demo/bin/commandem"])
    }

    private func status(projectNames: [String] = ["Demo Atlas"], runs: [[String: Any]] = [],
                        privateMode: Bool = true, stopped: Bool = true) throws -> String {
        let value: [String: Any] = ["schema_version": 1, "private_demo": privateMode,
                                  "scope": "private_registry_and_queued_plans", "runner_stopped": stopped,
                                  "projects": projectNames.map { ["name": $0, "working_dir": "/private/demo/" + $0, "group": "Showcase"] },
                                  "runs": runs]
        return String(decoding: try JSONSerialization.data(withJSONObject: value), as: UTF8.self)
    }
    func testResponseBoundaryRefusesOrdinaryActiveWrongModeAndUnknownProject() throws {
        let run: [String: Any] = ["run_id": "demo-1", "project": "Demo Atlas", "task": "Draft release checklist", "phase": "queued", "mode": "plan"]
        XCTAssertEqual(try PrivateDemoViewStore.Status.admitted(Data(status(runs: [run]).utf8)).runs.count, 1)
        XCTAssertThrowsError(try PrivateDemoViewStore.Status.admitted(Data(status(privateMode: false).utf8)))
        XCTAssertThrowsError(try PrivateDemoViewStore.Status.admitted(Data(status(stopped: false).utf8)))
        for (key, bad) in [("phase", "executing" as Any), ("mode", "auto"), ("pid", 42),
                           ("account", "unreviewed"), ("project", "Other"), ("started_at", "now")] {
            var invalid = run; invalid[key] = bad
            XCTAssertThrowsError(try PrivateDemoViewStore.Status.admitted(Data(status(runs: [invalid]).utf8)))
        }
        XCTAssertThrowsError(try PrivateDemoViewStore.Status.admitted(Data(status(runs: [run, run]).utf8)))
    }
    func testQueuedGoZeroTimestampWireAdmitsOnlyUnstartedRuns() throws {
        // Exact minimal run retained from the accepted private CLI's real
        // new/enqueue/status pipeline (source bbf2fd63, no provider call).
        // Its non-pointer time.Time fields survive omitempty as zero dates.
        let zero = "0001-01-01T00:00:00Z"
        let actualGoWire = """
        {"run_id":"1791744019-db940e08c1da","project":"wire-sample","task":"Review the local checklist","mode":"plan","phase":"queued","unattended":true,"enqueued_at":"2026-10-11T18:40:19.978939Z","started_at":"0001-01-01T00:00:00Z","ended_at":"0001-01-01T00:00:00Z"}
        """
        let run = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(actualGoWire.utf8)) as? [String: Any])
        let admitted = try PrivateDemoViewStore.Status.admitted(Data(status(projectNames: ["wire-sample"], runs: [run]).utf8))
        XCTAssertEqual(admitted.runs.count, 1)
        XCTAssertEqual(admitted.runs.first?.startedAt, zero)
        XCTAssertEqual(admitted.runs.first?.endedAt, zero)
        for key in ["started_at", "ended_at"] {
            for invalid in ["2026-10-11T12:00:01Z", "0001-01-01T00:00:00+00:00", "not-a-date", " "] {
                var changed = run; changed[key] = invalid
                XCTAssertThrowsError(try PrivateDemoViewStore.Status.admitted(Data(status(projectNames: ["wire-sample"], runs: [changed]).utf8)))
            }
        }
    }
    func testFailedEnqueueDoesNotClaimSuccessAndWrongTargetNeverDispatches() async throws {
        let f = try fixture()
        let config = try PrivateDemoConfiguration.validate(environment: f.environment)
        let initial = try status()
        var calls: [[String]] = []
        let store = PrivateDemoViewStore(config: config) { args in
            calls.append(args)
            return CommandemExec.Result(ok: args.first == "status", output: args.first == "status" ? initial : "",
                                        stderr: "", exitCode: args.first == "status" ? 0 : 78)
        }
        await store.refresh()
        await store.enqueue(target: "project:Wrong", task: "Draft checklist")
        XCTAssertEqual(calls, [["status", "--json"]])
        await store.enqueue(target: "project:Demo Atlas", task: "Draft checklist")
        XCTAssertEqual(calls.last, ["enqueue", "--mode", "plan", "Demo Atlas", "Draft checklist"])
        XCTAssertTrue(store.notice.isEmpty); XCTAssertFalse(store.error.isEmpty); XCTAssertTrue(store.runs.isEmpty)
    }
    func testQueueSuccessRequiresNewActualPlanReadbackAndRefusesUnchangedStatus() async throws {
        let f = try fixture()
        let config = try PrivateDemoConfiguration.validate(environment: f.environment)
        let initial = try status()
        let added = try status(runs: [["run_id": "demo-1", "project": "Demo Atlas", "task": "Draft checklist", "phase": "queued", "mode": "plan"]])
        var writeDelivered = false
        let store = PrivateDemoViewStore(config: config) { args in
            if args.first == "enqueue" {
                XCTAssertEqual(args, ["enqueue", "--mode", "plan", "Demo Atlas", "Draft checklist"])
                writeDelivered = true
                return CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
            }
            return CommandemExec.Result(ok: true, output: writeDelivered ? added : initial, stderr: "", exitCode: 0)
        }
        await store.refresh()
        await store.enqueue(target: "project:Demo Atlas", task: "Draft checklist")
        XCTAssertTrue(writeDelivered); XCTAssertEqual(store.runs.count, 1); XCTAssertFalse(store.notice.isEmpty)
        let unchanged = PrivateDemoViewStore(config: config) { _ in
            CommandemExec.Result(ok: true, output: initial, stderr: "", exitCode: 0)
        }
        await unchanged.refresh()
        await unchanged.enqueue(target: "project:Demo Atlas", task: "Draft checklist")
        XCTAssertTrue(unchanged.notice.isEmpty); XCTAssertFalse(unchanged.error.isEmpty)
    }
    func testAllPrivateProjectsRequiresEveryNewPlanAndRefusesPartialReadback() async throws {
        let f = try fixture()
        let config = try PrivateDemoConfiguration.validate(environment: f.environment)
        let names = ["Demo Atlas", "Demo Borealis", "Demo Cascade"]
        let initial = try status(projectNames: names)
        let queued: [[String: Any]] = names.enumerated().map { index, name in
            ["run_id": "demo-\(index)", "project": name, "task": "Draft checklist", "phase": "queued", "mode": "plan"]
        }
        for count in [names.count, names.count - 1] {
            var writeDelivered = false
            let readback = try status(projectNames: names, runs: Array(queued.prefix(count)))
            let store = PrivateDemoViewStore(config: config) { args in
                if args.first == "enqueue" {
                    XCTAssertEqual(args, ["enqueue", "--mode", "plan", "--all", "Draft checklist"])
                    writeDelivered = true
                    return CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
                }
                return CommandemExec.Result(ok: true, output: writeDelivered ? readback : initial, stderr: "", exitCode: 0)
            }
            await store.refresh()
            await store.enqueue(target: "all:private", task: "Draft checklist")
            XCTAssertTrue(writeDelivered)
            XCTAssertEqual(store.notice.isEmpty, count != names.count)
            XCTAssertEqual(store.error.isEmpty, count == names.count)
        }
        var calls: [[String]] = []
        let empty = try status(projectNames: [])
        let store = PrivateDemoViewStore(config: config) { args in
            calls.append(args)
            return CommandemExec.Result(ok: true, output: empty, stderr: "", exitCode: 0)
        }
        await store.refresh()
        await store.enqueue(target: "all:private", task: "Draft checklist")
        XCTAssertEqual(calls, [["status", "--json"]], "An empty registry must not dispatch a batch")
        XCTAssertFalse(store.error.isEmpty)
    }
    func testRefusedRequestClearsEarlierSuccessWithoutDispatching() async throws {
        let f = try fixture()
        let config = try PrivateDemoConfiguration.validate(environment: f.environment)
        let initial = try status()
        let added = try status(runs: [["run_id": "demo-1", "project": "Demo Atlas", "task": "Draft checklist", "phase": "queued", "mode": "plan"]])
        for (target, task) in [("project:Missing", "Draft checklist"), ("project:Demo Atlas", " \n ")] {
            var calls: [[String]] = []
            var writeDelivered = false
            let store = PrivateDemoViewStore(config: config) { args in
                calls.append(args)
                if args.first == "enqueue" {
                    writeDelivered = true
                    return CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
                }
                return CommandemExec.Result(ok: true, output: writeDelivered ? added : initial, stderr: "", exitCode: 0)
            }
            await store.refresh()
            await store.enqueue(target: "project:Demo Atlas", task: "Draft checklist")
            XCTAssertFalse(store.notice.isEmpty, "The first real readback must establish the positive control")
            let deliveredCount = calls.count
            await store.enqueue(target: target, task: task)
            XCTAssertEqual(calls.count, deliveredCount, "Invalid input must not reach the CLI")
            XCTAssertFalse(store.error.isEmpty)
            XCTAssertTrue(store.notice.isEmpty, "A prior success must not survive a newly refused request")
            XCTAssertEqual(store.runs.map(\.runID), ["demo-1"])
        }
    }
    func testHostedPrivateViewSnapshotUsesProductRowsWithoutStartingServices() async throws {
        let f = try fixture()
        let config = try PrivateDemoConfiguration.validate(environment: f.environment)
        let initial = try status(runs: [["run_id": "demo-1", "project": "Demo Atlas", "task": "Draft release checklist", "phase": "queued", "mode": "plan"]])
        let store = PrivateDemoViewStore(config: config) { args in
            XCTAssertEqual(args, ["status", "--json"])
            return CommandemExec.Result(ok: true, output: initial, stderr: "", exitCode: 0)
        }
        await store.refresh()
        _ = NSApplication.shared
        let host = NSHostingView(rootView: PrivateDemoView(store: store)
            .environment(\.colorScheme, .dark)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 1100, height: 760)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1100, height: 760),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: .darkAqua)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.contentView = nil; window.close() }
        XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        for _ in 0..<3 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        // This fixture promises 1x PNGs; AppKit's display-cache allocator
        // otherwise inherits the current screen's backing scale (including 2x).
        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil,
            pixelsWide: 1100, pixelsHigh: 760, bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
        bitmap.size = host.bounds.size
        host.cacheDisplay(in: host.bounds, to: bitmap)
        XCTAssertEqual(bitmap.pixelsWide, 1100); XCTAssertEqual(bitmap.pixelsHigh, 760)
        if let dir = ProcessInfo.processInfo.environment["COMMANDEM_PRIVATE_DEMO_TEST_IMAGES"] {
            try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                .write(to: URL(fileURLWithPath: dir).appendingPathComponent("private-creation-plan.png"))
        }
    }
}
