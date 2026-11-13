import XCTest
import Foundation
@testable import CommandemMenuBar

/// Mission m-60289f3a, task 768.9: "AppUpdateWatch's graceful-quit relaunch
/// path still fully stops a transport-capable chat." docs/design-chat-
/// survive-app-recovery.md's "Swift follow-up" item 7 names the gap --
/// `recoverFromFreeze` already detaches a transport-capable chat instead of
/// reaping it (`ChatProcessLedger.reapOwnChatProxies`'s own exclusion,
/// pinned by `ChatTransportAdoptionTests.
/// testReapOwnChatProxiesNeverSignalsATransportCapableEntry`), but
/// `AppUpdateWatch.relaunch()` -> `ChatRegistry.stopAllForQuit` ->
/// `CommandemChat.pauseForQuit` -> `stop()` ends the SAME kind of session
/// outright via `process?.terminate()`, which `cmd/commandem/
/// chat_transport_attach.go`'s `ctx.Done()` branch turns into a full
/// `client.Stop()` -- never a detach a later launch's
/// `ChatTransportAdoption.reserveAdoptableEntries` could reattach.
///
/// These tests drive the fix with a REAL child process (no fakes for the
/// signal-vs-no-signal distinction: Process.terminate() is a real SIGTERM,
/// and only a real process can prove it was never delivered) standing in
/// for the `--transport-attach` bridge `start()` would normally spawn and
/// wire into `process`/`stdin`/`stdoutRead` via `bindLaneLedger`. The real
/// bridge/kernel round-trip itself is proven elsewhere (`cmd/commandem/
/// chat_transport_process_test.go`); this is the Swift-side consumer, the
/// same split `ChatTransportAdoptionTests`' own doc comment describes.
@MainActor
final class ChatTransportRelaunchDetachTests: XCTestCase {

    private let runID = UUID().uuidString.prefix(8)

    /// Isolates TestPrefsOverride.active for `body`'s duration, mirroring
    /// ChatTransportAdoptionTests' own required pattern -- a leaked override
    /// would silently redirect ChatTransportPrefs.enabled for later tests in
    /// the same worker process.
    private func withIsolatedPrefs(_ body: (UserDefaults) -> Void) {
        let suite = ScratchDefaults(suiteName: "chat-transport-relaunch-detach-test-\(UUID())")!
        TestPrefsOverride.active = suite
        defer { TestPrefsOverride.active = nil }
        body(suite)
    }

    private func makeChat(pane suffix: String) -> CommandemChat {
        let project = "transport-relaunch-\(runID)-\(suffix)"
        let c = CommandemChat()
        c.registryProject = project
        c.registryPreferenceKey = project
        c.registryAgent = "claude"
        return c
    }

    // A real, long-lived child standing in for the attach bridge. It does
    // NOT trap SIGTERM -- the default disposition terminates it -- so "is it
    // still running after the call" is direct, real-process evidence of
    // whether a signal was ever sent, not an assumption about what
    // Process.terminate() does.
    private func spawnLongLivedChild() throws -> Process {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sleep")
        p.arguments = ["30"]
        p.standardInput = Pipe()
        p.standardOutput = Pipe()
        p.standardError = Pipe()
        try p.run()
        addTeardownBlock {
            if p.isRunning { p.terminate() }
        }
        return p
    }

    private func isAlive(_ p: Process, after delay: TimeInterval = 0.2) -> Bool {
        let settle = expectation(description: "let any delivered signal take effect")
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) { settle.fulfill() }
        wait(for: [settle], timeout: delay + 2)
        return p.isRunning
    }

    // MARK: - detachForRelaunchIfTransportCapable's guard (via pauseForQuit)

    func testFeatureDisabledStillFullyStopsEvenWithATransportDirRecorded() throws {
        withIsolatedPrefs { defaults in
            defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            let chat = makeChat(pane: "disabled")
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir")
            var completed = false
            chat.pauseForQuit(forRelaunch: true) { completed = true }
            XCTAssertTrue(completed)
            XCTAssertFalse(chat.testProcessIsSet, "stop() always clears the process reference")
            XCTAssertFalse(self.isAlive(child),
                           "with the feature flag off, forRelaunch must change nothing -- the " +
                           "ordinary stop() path still signals and ends the process, byte-for-byte " +
                           "what every relaunch did before this task")
        }
    }

    func testNoTransportDirectoryRecordedStillFullyStopsEvenWhenEnabled() throws {
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let chat = makeChat(pane: "no-dir")
            let child = try! spawnLongLivedChild()
            // No testSeedTransportCapableProcess call for transportDir -- an
            // ordinary (non-transport) chat's process is simply `process`
            // with no recorded directory, exactly today's shipped shape.
            chat.testSeedTransportCapableProcess(child, transportDir: "")
            var completed = false
            chat.pauseForQuit(forRelaunch: true) { completed = true }
            XCTAssertTrue(completed)
            XCTAssertFalse(self.isAlive(child),
                           "an empty/missing transport directory is never eligible for detach")
        }
    }

    func testOrdinaryQuitNeverDetachesEvenWhenTransportCapable() throws {
        // Scoping proof: forRelaunch defaults to false (what Snapshot.swift's
        // plain Cmd-Q applicationShouldTerminate still calls) -- an ordinary
        // quit must keep fully ending a transport-capable chat, per the
        // design doc's own "three real app-death paths" list, which does not
        // include a plain user-chosen quit.
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let chat = makeChat(pane: "ordinary-quit")
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir")
            var completed = false
            chat.pauseForQuit { completed = true }  // forRelaunch defaults to false
            XCTAssertTrue(completed)
            XCTAssertFalse(self.isAlive(child), "a plain quit (forRelaunch: false) must still stop it")
        }
    }

    func testEligibleTransportCapableChatDetachesInsteadOfStoppingOnRelaunch() throws {
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let chat = makeChat(pane: "detach")
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir-\(UUID())")
            var completed = false
            chat.pauseForQuit(forRelaunch: true) { completed = true }
            XCTAssertTrue(completed, "completion still fires exactly once for the detach path")
            XCTAssertFalse(chat.testProcessIsSet,
                           "the in-memory process reference is cleared either way -- this " +
                           "CommandemChat instance is going away with the app")
            XCTAssertTrue(self.isAlive(child),
                          "eligible + forRelaunch: true must DETACH, never signal the bridge -- " +
                          "a signal reaches chat_transport_attach.go's ctx.Done() branch and ends " +
                          "the session outright, the exact loss this task exists to prevent")
            child.terminate()  // clean up now that the assertion is proven
        }
    }

    func testNotCurrentlyRunningFallsThroughToOrdinaryStop() throws {
        // A transport-capable entry whose process already exited (e.g. the
        // bridge crashed on its own) must not crash this path -- it simply
        // falls through to stop(), which tolerates a nil/dead process.
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let chat = makeChat(pane: "not-running")
            let child = try! spawnLongLivedChild()
            child.terminate()
            child.waitUntilExit()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir")
            var completed = false
            chat.pauseForQuit(forRelaunch: true) { completed = true }
            XCTAssertTrue(completed, "a dead process must not hang or crash the teardown")
        }
    }

    // MARK: - Threaded end-to-end through ChatRegistry.stopAllForQuit

    func testStopAllForQuitForRelaunchDetachesABusyTransportCapableChat() throws {
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let r = ChatRegistry.shared
            let project = "transport-relaunch-registry-\(self.runID)-busy"
            let chat = r.chat(for: project)
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir-\(UUID())")
            chat.busy = true

            var completed = false
            r.stopAllForQuit(boundSeconds: 0.05, forRelaunch: true) { completed = true }
            XCTAssertFalse(completed, "still waiting on the bounded window for the busy chat")

            let settle = self.expectation(description: "let the bounded timer fire")
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { settle.fulfill() }
            self.wait(for: [settle], timeout: 2)

            XCTAssertTrue(completed, "the bound elapsed, so teardown ran")
            XCTAssertTrue(self.isAlive(child),
                          "the end-to-end relaunch path (ChatRegistry.stopAllForQuit -> " +
                          "pauseForQuit -> finishPauseForQuit) must still detach, not stop, " +
                          "a transport-capable busy chat once its bounded wait elapses")
            child.terminate()
        }
    }

    func testStopAllForQuitWithoutForRelaunchStillFullyStopsABusyTransportCapableChat() throws {
        // Control: proves the detach above is specific to forRelaunch: true,
        // not an accidental "nothing gets stopped anymore" regression in the
        // ordinary (default) stopAllForQuit call Snapshot.swift still makes.
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let r = ChatRegistry.shared
            let project = "transport-relaunch-registry-\(self.runID)-control"
            let chat = r.chat(for: project)
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir-\(UUID())")
            chat.busy = true

            var completed = false
            r.stopAllForQuit(boundSeconds: 0.05) { completed = true }  // forRelaunch defaults false

            let settle = self.expectation(description: "let the bounded timer fire")
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { settle.fulfill() }
            self.wait(for: [settle], timeout: 2)

            XCTAssertTrue(completed)
            XCTAssertFalse(self.isAlive(child), "an ordinary (non-relaunch) stopAllForQuit must still stop it")
        }
    }

    func testForceFinishQuitOnASecondRelaunchPressStillDetachesATransportCapableChat() throws {
        // The second-press escape hatch (AppUpdateWatch.relaunch's
        // "pressed again" branch -> ChatRegistry.forceFinishQuit ->
        // CommandemChat.forceFinishPauseForQuit) must carry the SAME
        // forRelaunch the original press armed -- it is the captured
        // busyClearedForQuit closure, not a fresh call, so there is a real
        // risk a future refactor could silently drop the flag.
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let r = ChatRegistry.shared
            let project = "transport-relaunch-registry-\(self.runID)-force"
            let chat = r.chat(for: project)
            let child = try! spawnLongLivedChild()
            chat.testSeedTransportCapableProcess(child, transportDir: "/tmp/fake-dir-\(UUID())")
            chat.busy = true

            var completed = false
            // A long drain bound: nothing should fire until forceFinishQuit.
            r.stopAllForQuit(boundSeconds: 60, forRelaunch: true) { completed = true }
            XCTAssertFalse(completed)
            r.forceFinishQuit()
            XCTAssertTrue(completed, "the forced press finishes the pause synchronously")
            XCTAssertTrue(self.isAlive(child),
                          "a forced second relaunch press must still detach, never stop, " +
                          "a transport-capable chat -- the flag travels with the captured closure")
            child.terminate()
        }
    }
}
