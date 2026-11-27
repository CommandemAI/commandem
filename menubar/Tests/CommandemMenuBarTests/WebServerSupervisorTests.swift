import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// The "Connect your phone" flow's PURE logic, unit-tested without spawning a
// real server (the phase's verify bar): token generation (length/charset/
// idempotent-reuse + 0600), the bound-URL derivation (Tailscale-else-hostname),
// and the supervisor STATE MACHINE (stopped->starting->running->stopped) with
// the process injected via a fake launcher.

// MARK: - Fake launcher + handle

private final class FakeHandle: WebProcessHandle {
    var running = true
    var terminateCount = 0
    var failureDetail: String?
    var isRunning: Bool { running }
    func terminate() { terminateCount += 1; running = false }
}

@MainActor
private final class FakeLauncher: WebProcessLauncher {
    var launched = 0
    var lastTokenFile = ""
    var lastAllowLAN: Bool?
    let handle = FakeHandle()
    var onExit: ((Int32) -> Void)?
    func launch(commandemPath: String, tokenFile: String, allowLAN: Bool,
                onExit: @escaping (Int32) -> Void) throws -> WebProcessHandle {
        launched += 1
        lastTokenFile = tokenFile
        lastAllowLAN = allowLAN
        self.onExit = onExit
        return handle
    }
}

final class WebServerSupervisorTests: XCTestCase {

    // MARK: LAN opt-in

    func testLaunchArgumentsPassLANFlagOnlyWhenOptedIn() {
        let off = WebLaunchArguments.build(tokenFile: "/t", allowLAN: false)
        XCTAssertFalse(off.contains("--listen-lan"), "default must not open the LAN")
        XCTAssertEqual(off, ["web", "--token-file", "/t", "--allow-dispatch"])
        let on = WebLaunchArguments.build(tokenFile: "/t", allowLAN: true)
        XCTAssertTrue(on.contains("--listen-lan"))
    }

    func testAllowLANPrefDefaultsOffAndIsIsolated() {
        let suite = "WebServerSupervisorTests.\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }
        XCTAssertFalse(WebServerPrefs.allowLAN(defaults: d))
        d.set(true, forKey: WebServerPrefs.allowLANKey)
        XCTAssertTrue(WebServerPrefs.allowLAN(defaults: d))
    }

    @MainActor
    func testSupervisorForwardsAllowLANToLauncher() {
        let launcher = FakeLauncher()
        let sup = WebServerSupervisor()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac:7375", launcher: launcher)
        XCTAssertEqual(launcher.lastAllowLAN, false, "start defaults to no LAN")
        sup.stop()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac:7375", allowLAN: true,
                  launcher: launcher)
        XCTAssertEqual(launcher.lastAllowLAN, true)
        sup.stop()
    }

    // MARK: token

    func testGenerateIsLongHex() {
        let t = WebToken.generate()
        XCTAssertEqual(t.count, 64, "32 bytes -> 64 hex chars")
        XCTAssertGreaterThanOrEqual(t.count, WebToken.minLength)
        XCTAssertTrue(t.allSatisfy { $0.isHexDigit }, "token must be pure hex")
        XCTAssertTrue(WebToken.isValid(t))
        // Two draws differ (CSPRNG, not constant).
        XCTAssertNotEqual(t, WebToken.generate())
    }

    func testIsValidFloor() {
        XCTAssertFalse(WebToken.isValid(""))
        XCTAssertFalse(WebToken.isValid(String(repeating: "a", count: 31)))
        XCTAssertTrue(WebToken.isValid(String(repeating: "a", count: 32)))
    }

    func testEnsureIsIdempotentAndOwnerOnly() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-webtoken-\(UUID().uuidString)")
        let file = dir.appendingPathComponent("web-dispatch-token")

        let first = try WebToken.ensure(at: file)
        XCTAssertTrue(WebToken.isValid(first))

        // Idempotent: a second call returns the SAME token (a paired phone keeps
        // working), not a fresh one.
        let second = try WebToken.ensure(at: file)
        XCTAssertEqual(first, second, "ensure must reuse an existing valid token")

        // 0600: owner read/write only.
        let attrs = try FileManager.default.attributesOfItem(atPath: file.path)
        let perms = (attrs[.posixPermissions] as? NSNumber)?.intValue
        XCTAssertEqual(perms, 0o600, "token file must be 0600")

        try? FileManager.default.removeItem(at: dir)
    }

    func testEnsureReplacesInvalidContent() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-webtoken-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("web-dispatch-token")
        try "short".write(to: file, atomically: true, encoding: .utf8)

        let t = try WebToken.ensure(at: file)
        XCTAssertTrue(WebToken.isValid(t), "a too-short existing token must be replaced by a valid one")
        try? FileManager.default.removeItem(at: dir)
    }

    // MARK: bound URL (twin of Go detectWebURL)

    // A blocking host-name lookup must never stall the caller (a 494 s launch
    // freeze came from ProcessInfo.hostName on the main thread).
    func testFallbackNeverBlocksOnSlowHostNameThenPicksItUp() {
        let release = DispatchSemaphore(value: 0)
        let cache = LocalHostNameCache(provider: {
            _ = release.wait(timeout: .now() + 5)
            return "studio"
        })
        let t0 = Date()
        let first = WebBoundURL.fallback(cache: cache)
        XCTAssertLessThan(Date().timeIntervalSince(t0), 0.1)
        XCTAssertEqual(first, "https://localhost:7375")
        release.signal()
        let deadline = Date().addingTimeInterval(3)
        var url = first
        while url == first, Date() < deadline {
            Thread.sleep(forTimeInterval: 0.02)
            url = WebBoundURL.fallback(cache: cache)
        }
        XCTAssertEqual(url, "https://studio.local:7375")
    }

    func testDerivePrefersTailscaleAndTrimsDot() {
        XCTAssertEqual(
            WebBoundURL.derive(tailscaleDNSName: "mac.tailnet.ts.net.", hostname: "mac"),
            "https://mac.tailnet.ts.net:7375")
    }

    func testDeriveFallsBackToHostnameWithLocalSuffix() {
        XCTAssertEqual(
            WebBoundURL.derive(tailscaleDNSName: nil, hostname: "studio"),
            "https://studio.local:7375")
        // Empty tailscale is treated as absent.
        XCTAssertEqual(
            WebBoundURL.derive(tailscaleDNSName: "  ", hostname: "studio"),
            "https://studio.local:7375")
    }

    func testDeriveLeavesDottedHostname() {
        XCTAssertEqual(
            WebBoundURL.derive(tailscaleDNSName: nil, hostname: "box.example.com"),
            "https://box.example.com:7375")
    }

    // MARK: state machine

    @MainActor
    func testStartRunningStopCycle() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        XCTAssertEqual(sup.state, .stopped)

        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        XCTAssertEqual(launcher.launched, 1)
        XCTAssertEqual(sup.state, .starting, "spawn moves to starting, not running")

        // The port answers -> running with the advertised URL.
        sup.noteReachable(true)
        XCTAssertEqual(sup.state, .running(url: "http://mac.local:7375"))

        // Start is idempotent while active (no double-spawn).
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://x", launcher: launcher)
        XCTAssertEqual(launcher.launched, 1, "start must be a no-op while active")

        // Explicit stop terminates the child and returns to stopped.
        sup.stop()
        XCTAssertEqual(launcher.handle.terminateCount, 1)
        XCTAssertEqual(sup.state, .stopped)
    }

    @MainActor
    func testNoteReachableIgnoredWhenProcessDead() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        launcher.handle.running = false  // child died
        sup.noteReachable(true)
        XCTAssertEqual(sup.state, .starting, "a dead child must not be reported running")
    }

    @MainActor
    func testUnexpectedExitIsFailed() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        // Simulate the process exiting non-zero WITHOUT a user stop.
        launcher.onExit?(1)
        if case .failed = sup.state {} else {
            XCTFail("an unexpected non-zero exit must surface as .failed, got \(sup.state)")
        }
    }

    @MainActor
    func testBindConflictSurfacesCausalRecovery() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        launcher.handle.failureDetail =
            "Port 7375 is already in use by another service. Stop it, then start phone access again."

        launcher.onExit?(1)

        XCTAssertEqual(sup.state, .failed(
            "Port 7375 is already in use by another service. Stop it, then start phone access again."))
    }

    @MainActor
    func testStopAllTearsDown() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        sup.stopAll()
        XCTAssertEqual(launcher.handle.terminateCount, 1)
        XCTAssertEqual(sup.state, .stopped)
    }

    @MainActor
    func testMissingBinaryFails() {
        let sup = WebServerSupervisor()
        sup.start(commandemPath: nil, boundURL: "http://x")
        if case .failed = sup.state {} else {
            XCTFail("a nil binary path must fail, got \(sup.state)")
        }
    }

    @MainActor
    func testRestoreRequiresOptInAndRunsOnlyOnce() {
        let suite = "WebServerSupervisorTests.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }

        let disabled = WebServerSupervisor()
        let disabledLauncher = FakeLauncher()
        XCTAssertFalse(disabled.restoreIfEnabled(
            commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
            defaults: defaults, launcher: disabledLauncher))
        XCTAssertEqual(disabledLauncher.launched, 0)

        WebServerPrefs.setKeepAvailable(true, defaults: defaults)
        let enabled = WebServerSupervisor()
        let enabledLauncher = FakeLauncher()
        XCTAssertTrue(enabled.restoreIfEnabled(
            commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
            defaults: defaults, launcher: enabledLauncher))
        XCTAssertEqual(enabledLauncher.launched, 1)
        XCTAssertEqual(enabled.state, .starting)
        XCTAssertFalse(enabled.restoreIfEnabled(
            commandemPath: "/usr/bin/true", boundURL: "http://other.local:7375",
            defaults: defaults, launcher: enabledLauncher))
        XCTAssertEqual(enabledLauncher.launched, 1, "reconnects must not double-spawn the server")
    }

    @MainActor
    func testAdvertisedURLRefreshesAfterResolution() {
        let sup = WebServerSupervisor()
        let launcher = FakeLauncher()
        sup.start(commandemPath: "/usr/bin/true", boundURL: "http://mac.local:7375",
                  launcher: launcher)
        sup.noteReachable(true)
        sup.updateBoundURL("http://mac.tailnet.ts.net:7375")
        XCTAssertEqual(sup.state, .running(url: "http://mac.tailnet.ts.net:7375"))
    }
    @MainActor
    func testLatePredecessorExitCannotClearItsRunningSuccessor() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("web-owner-generation-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let variables = ["COMMANDEM_HOME": root.path, "COMMANDEM_SUPPORT_DIR": root.path,
                         "POLARIS_HOME": "", "POLARIS_SUPPORT_DIR": ""]
        let previous = variables.keys.map { ($0, getenv($0).map { String(cString: $0) }) }
        for (key, value) in variables { setenv(key, value, 1) }
        defer {
            for (key, value) in previous {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        guard CommandemSupportDir.resolved.path == root.path else {
            XCTFail("INSTRUMENT_INVALID: private supervisor support root was not selected")
            return
        }
        let supervisor = WebServerSupervisor()
        guard supervisor.tokenFileURL.deletingLastPathComponent().path == root.path else {
            XCTFail("INSTRUMENT_INVALID: actual token destination was not private")
            return
        }
        let predecessor = FakeLauncher()
        let successor = FakeLauncher()
        // Synchronous MainActor scope: the reachability tasks cannot run before
        // they are canceled by stop, so no real loopback service is queried.
        defer { supervisor.stopAll() }
        supervisor.start(commandemPath: "/usr/bin/false", boundURL: "http://fixture.invalid:7375",
                         launcher: predecessor)
        let oldExit = try XCTUnwrap(predecessor.onExit)
        supervisor.stop()
        XCTAssertEqual(predecessor.handle.terminateCount, 1)
        supervisor.start(commandemPath: "/usr/bin/false", boundURL: "http://successor.invalid:7375",
                         launcher: successor)
        supervisor.noteReachable(true)
        XCTAssertEqual(successor.launched, 1)
        XCTAssertEqual(supervisor.state, .running(url: "http://successor.invalid:7375"))
        oldExit(17)
        XCTAssertEqual(supervisor.state, .running(url: "http://successor.invalid:7375"),
                       "PREDECESSOR_EXIT_CLEARED_SUCCESSOR_STATE")
        supervisor.stop()
        XCTAssertEqual(successor.handle.terminateCount, 1,
                       "PREDECESSOR_EXIT_LOST_SUCCESSOR_OWNERSHIP")
    }
}
