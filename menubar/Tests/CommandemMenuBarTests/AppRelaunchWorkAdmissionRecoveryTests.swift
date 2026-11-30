import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Real manual entry and registry; only observation/presenter/helper effects
/// are intercepted. Confirmation may deliberately never answer. No app opens.
@MainActor
final class AppRelaunchWorkAdmissionRecoveryTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: frameRect.size)
        }
    }
    @MainActor private final class Fixture {
        var prompts = 0
        var presented: [[RelaunchGuardChat]] = []
        var answers: [@MainActor (Bool) -> Void] = []
        var refusals: [String] = []
        var logs: [String] = []
        var launches = 0
        var samples = 0
        var mutateOnSample: CommandemChat?
        var unknownCounts = false
        var launchResult = false
        var receiptAtLaunch: RelaunchReceipt?
        var preflightFailure: RelaunchFailure?
        var failures: [(RelaunchFailure, Bool)] = []
        var retries: [@MainActor () -> Void] = []
        var restarts = 0
        var realParent: NSWindow?
        var presentationVisible: Bool? = false
        var forwarded = 0
        var nativeForwardResults: [Bool] = []
        var children: [(Process, Pipe)] = []
        let project = "manual-relaunch-fixture-" + UUID().uuidString
        func chat(busy: Bool, live: Bool = false) throws -> CommandemChat {
            let chat = ChatRegistry.shared.chat(project: project, key: project, agent: "codex")
            chat.busy = busy
            if live {
                let process = Process(), input = Pipe()
                process.executableURL = URL(fileURLWithPath: "/bin/cat")
                process.standardInput = input
                process.standardOutput = FileHandle.nullDevice
                process.standardError = FileHandle.nullDevice
                try process.run()
                children.append((process, input))
                chat.testSeedTransportCapableProcess(process, transportDir: "", stdin: input.fileHandleForWriting)
                guard process.isRunning else { throw NSError(domain: "ManualRelaunchFixture", code: 1) }
            }
            return chat
        }
        func effects(timeout: TimeInterval) -> RelaunchGuardEffects {
            .init(descendants: { pids in
                self.samples += 1
                if let chat = self.mutateOnSample { chat.busy.toggle() }
                return self.unknownCounts ? [:] : Dictionary(uniqueKeysWithValues: pids.map { ($0, 0) })
            }, confirm: { rows, done in
                self.prompts += 1; self.presented.append(rows); self.answers.append(done)
                if let parent = self.realParent {
                    AppUpdateWatch.presentRelaunchConfirmation(chats: rows, parent: parent, completion: done)
                }
            }, launch: {
                self.launches += 1
                self.receiptAtLaunch = (try? Data(contentsOf: RelaunchReceipt.fileURL(supportDir: ThemeStore.supportDir)))
                    .flatMap { try? JSONDecoder().decode(RelaunchReceipt.self, from: $0) }
                return self.launchResult
            }, log: { self.logs.append($0) },
            refuse: { self.refusals.append($0) }, pendingTimeout: timeout,
            isPresented: { self.presentationVisible ?? AppUpdateWatch.isRelaunchConfirmationPresented }, bringForward: {
                self.forwarded += 1
                if self.realParent != nil {
                    self.nativeForwardResults.append(AppUpdateWatch.bringRelaunchConfirmationForward())
                }
            }, preflight: { self.preflightFailure },
            failed: { failure, stopped, retry in self.failures.append((failure, stopped)); self.retries.append(retry) },
            restartChats: { self.restarts += 1 })
        }
        func answer(_ accepted: Bool) {
            let callbacks = answers; answers.removeAll()
            for callback in callbacks { callback(accepted) }
        }
    }
    private func wait(_ predicate: () -> Bool) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        while !predicate(), ProcessInfo.processInfo.systemUptime < deadline {
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return predicate()
    }
    private func withFixture(timeout: TimeInterval = 2, _ body: (Fixture) async throws -> Void) async throws {
        guard !RelaunchProgress.shared.inProgress else { throw NSError(domain: "ManualRelaunchFixture", code: 2) }
        let suite = "commandem-test-relaunch-recovery-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(suite, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let variables = ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
        let previousEnvironment = variables.map { ($0, getenv($0).map { String(cString: $0) }) }
        for name in variables { setenv(name, root.path, 1) }
        let previousJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.pathOverride = root.appendingPathComponent("journal.jsonl")
        let previousDefaults = TestPrefsOverride.active, previousEffects = AppUpdateWatch.guardEffectsForTesting
        let previousRecovery = LiveChatRelaunchRecovery.active
        TestPrefsOverride.active = defaults; LiveChatRelaunchRecovery.active = nil
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        defaults.set("never", forKey: ChatLifecyclePrefs.pauseOnQuitKey)
        ChatRegistry.shared.forceFinishQuit(); ChatRegistry.shared.stopAll()
        AppUpdateWatch.resetGuardForTesting()
        let fixture = Fixture()
        AppUpdateWatch.guardEffectsForTesting = fixture.effects(timeout: timeout)
        var failure: Error?
        do { try await body(fixture) } catch { failure = error }
        // Reset cancels the watchdog and invalidates every old confirmation
        // before any original (possibly production) effects can be restored.
        AppUpdateWatch.resetGuardForTesting()
        fixture.answer(false)
        ChatRegistry.shared.forceFinishQuit(); ChatRegistry.shared.stopAll()
        for (child, pipe) in fixture.children {
            try? pipe.fileHandleForWriting.close()
            if child.isRunning { child.terminate() }
        }
        var drained = await wait { !RelaunchProgress.shared.inProgress && fixture.children.allSatisfy { !$0.0.isRunning } }
        if !drained {
            for (child, _) in fixture.children where child.isRunning { kill(child.processIdentifier, SIGKILL) }
            drained = await wait { !RelaunchProgress.shared.inProgress && fixture.children.allSatisfy { !$0.0.isRunning } }
        }
        guard drained else {
            XCTFail("INSTRUMENT_INVALID: owned relaunch callbacks/child did not drain; safe effects retained")
            throw NSError(domain: "ManualRelaunchFixture", code: 3)
        }
        await Task.yield()
        AppUpdateWatch.resetGuardForTesting()
        AppUpdateWatch.guardEffectsForTesting = previousEffects
        LiveChatRelaunchRecovery.active = previousRecovery; TestPrefsOverride.active = previousDefaults
        defaults.removePersistentDomain(forName: suite)
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = previousJournal
        for (key, value) in previousEnvironment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        try? FileManager.default.removeItem(at: root)
        if let failure { throw failure }
    }

    func testNeverAnsweredConfirmationTimesOutVisiblyAndLaterRequestWorks() async throws {
        try await withFixture(timeout: 0.2) { fixture in
            _ = try fixture.chat(busy: true)
            AppUpdateWatch.relaunch()
            let prompted = await wait { fixture.prompts == 1 }
            XCTAssertTrue(prompted)
            let stale = try XCTUnwrap(fixture.answers.first)
            fixture.answers.removeAll()
            let refused = await wait { fixture.refusals.count == 1 }
            XCTAssertTrue(refused, "a lost confirmation completion must visibly retire pending admission")
            XCTAssertEqual(fixture.refusals.first, "Relaunch timed out. Try again.")
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertFalse(RelaunchProgress.shared.inProgress)
            AppUpdateWatch.guardEffectsForTesting = fixture.effects(timeout: 2)
            AppUpdateWatch.relaunch()
            let again = await wait { fixture.prompts == 2 }
            XCTAssertTrue(again, "a timed-out request must not wedge the next request")
            stale(true)
            await Task.yield()
            XCTAssertEqual(fixture.launches, 0, "old approval cannot approve a later generation")
            fixture.answer(true)
            let launched = await wait { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.refusals.count, 1)
        }
    }

    func testThreeResampleRetriesRefuseVisiblyAndResetPending() async throws {
        try await withFixture(timeout: 5) { fixture in
            let chat = try fixture.chat(busy: true)
            fixture.mutateOnSample = chat
            AppUpdateWatch.relaunch()
            let refused = await wait { !fixture.refusals.isEmpty }
            XCTAssertTrue(refused)
            XCTAssertEqual(fixture.samples, 4, "initial sample plus exactly three resample retries")
            XCTAssertEqual(fixture.refusals, ["Chat state kept changing. Try relaunching again."])
            XCTAssertEqual(fixture.prompts, 0); XCTAssertEqual(fixture.launches, 0)
            fixture.mutateOnSample = nil; chat.busy = true
            AppUpdateWatch.relaunch()
            let again = await wait { fixture.prompts == 1 }
            XCTAssertTrue(again)
            fixture.answer(false)
        }
    }

    func testResetCancelsWatchdogAndInvalidatesRetainedCompletion() async throws {
        try await withFixture(timeout: 0.12) { fixture in
            _ = try fixture.chat(busy: true)
            AppUpdateWatch.relaunch()
            let prompted = await wait { fixture.prompts == 1 }
            XCTAssertTrue(prompted)
            let stale = try XCTUnwrap(fixture.answers.first)
            AppUpdateWatch.resetGuardForTesting()
            AppUpdateWatch.guardEffectsForTesting = fixture.effects(timeout: 2)
            stale(true)
            // This intentionally crosses the old watchdog deadline, proving
            // cancellation rather than merely asserting before it could fire.
            try await Task.sleep(nanoseconds: 250_000_000)
            XCTAssertEqual(fixture.refusals, [])
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertFalse(RelaunchProgress.shared.inProgress)
        }
    }

    /// A live idle chat that never started a turn has nothing to lose: a missing child census alone no
    /// longer asks. (Evidence-missing chats that CAN hide work, such as an attached separate host, are
    /// covered by RelaunchGroupingTests.)
    func testUnknownCensusOnIdleChatWithNoTurnHistoryDoesNotPrompt() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(busy: false, live: true)
            fixture.unknownCounts = true
            AppUpdateWatch.relaunch()
            let launched = await wait { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts, 0)
            XCTAssertEqual(fixture.refusals, [])
            _ = chat // admitted: the relaunch itself then stops the idle proxy, as for any admitted relaunch
        }
    }

    /// A refused relaunch must leave every chat running: the helper's preconditions are checked before anything
    /// is stopped, one plain notice names the reason, and Retry runs the relaunch again.
    func testPreflightRefusalLeavesEveryChatRunningAndShowsOneNotice() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(busy: false, live: true)
            fixture.preflightFailure = RelaunchFailure(code: "installed_bundle_unreadable", reason: "fixture reason")
            AppUpdateWatch.relaunch(requester: .button)
            let noticed = await wait { fixture.failures.count == 1 }
            XCTAssertTrue(noticed, "one plain notice with the reason")
            XCTAssertEqual(fixture.failures.first?.0.reason, "fixture reason")
            XCTAssertEqual(fixture.failures.first?.1, false, "no chat was stopped")
            XCTAssertEqual(fixture.launches, 0, "the helper is never launched")
            XCTAssertTrue(chat.isRunning, "SEMANTIC_RED: a refused relaunch must not stop any chat")
            XCTAssertFalse(RelaunchProgress.shared.inProgress)
            // Retry runs the relaunch again, now that nothing blocks it.
            fixture.preflightFailure = nil
            fixture.retries.first?()
            let launched = await wait { fixture.launches == 1 }
            XCTAssertTrue(launched)
        }
    }

    // Trigger (fable audit 2026-11-29): the URL route wrote the receipt's request half before
    // admission, so a refused or declined request left it pending and the next unrelated launch
    // completed it, falsely proving a relaunch.
    private func receiptURL() -> URL { RelaunchReceipt.fileURL(supportDir: ThemeStore.supportDir) }
    private func laterLaunchCompletes() -> RelaunchReceipt? {
        RelaunchReceipt.completeIfPending(supportDir: ThemeStore.supportDir, pid: ProcessInfo.processInfo.processIdentifier &+ 1,
                                          startedAt: Date())
    }

    func testRefusedURLRelaunchLeavesNoReceiptForALaterLaunchToComplete() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.preflightFailure = RelaunchFailure(code: "installed_bundle_unreadable", reason: "fixture reason")
            AppUpdateWatch.relaunchFromURL()
            let noticed = await wait { fixture.failures.count == 1 }
            XCTAssertTrue(noticed)
            XCTAssertFalse(FileManager.default.fileExists(atPath: receiptURL().path), "a refused request writes no receipt")
            XCTAssertNil(laterLaunchCompletes(), "an unrelated later launch must not prove a relaunch")
        }
    }

    func testNotNowOnAURLRelaunchLeavesNoReceipt() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: true)
            AppUpdateWatch.relaunchFromURL()
            let prompted = await wait { fixture.prompts == 1 }
            XCTAssertTrue(prompted)
            XCTAssertFalse(FileManager.default.fileExists(atPath: receiptURL().path), "no receipt while the owner is deciding")
            fixture.answer(false)
            await Task.yield()
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertFalse(FileManager.default.fileExists(atPath: receiptURL().path), "Not now leaves no receipt")
            XCTAssertNil(laterLaunchCompletes())
        }
    }

    func testAdmittedURLRelaunchHasItsRequestOnDiskAtLaunchAndAFailedHelperClearsIt() async throws {
        // A launch that succeeds ends the process, so the fixture's helper fails after
        // recording whether the request half was already on disk when it was called.
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.launchResult = false
            AppUpdateWatch.relaunchFromURL()
            let noticed = await wait { fixture.failures.count == 1 }
            XCTAssertTrue(noticed)
            let atLaunch = try XCTUnwrap(fixture.receiptAtLaunch, "an admitted request is on disk when the helper starts")
            XCTAssertEqual(atLaunch.requester, "url")
            XCTAssertNil(atLaunch.newPid)
            XCTAssertFalse(FileManager.default.fileExists(atPath: receiptURL().path), "a helper that never started leaves no receipt")
            XCTAssertNil(laterLaunchCompletes())
        }
    }

    func testRequesterAndRefusalReasonAreLogged() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.preflightFailure = RelaunchFailure(code: "not_an_app_bundle", reason: "fixture reason")
            AppUpdateWatch.relaunch(requester: .autoUpdate)
            _ = await wait { fixture.failures.count == 1 }
            XCTAssertTrue(fixture.logs.contains { $0.contains("requested by auto-update") }, "\(fixture.logs)")
            XCTAssertTrue(fixture.logs.contains { $0.contains("not_an_app_bundle") }, "\(fixture.logs)")
        }
    }

    func testHelperFailureAfterChatsStoppedIsLoggedWithReasonAndShownWithRetry() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.launchResult = false
            AppUpdateWatch.relaunch(requester: .button)
            let noticed = await wait { fixture.failures.count == 1 }
            XCTAssertTrue(noticed)
            XCTAssertEqual(fixture.failures.first?.1, true, "chats were stopped, and the notice says so")
            XCTAssertEqual(fixture.restarts, 1, "the chats this attempt stopped are reopened once")
            XCTAssertTrue(fixture.logs.contains { $0.contains("refused or failed") && $0.contains("helper_launch_failed") }, "\(fixture.logs)")
        }
    }

    func testPreflightWordsAndCodes() {
        let date = Date()
        XCTAssertNil(RelaunchPreflight.evaluate(bundlePath: "/Applications/Commandem.app", installedBuildDate: date, helperPreparable: true))
        XCTAssertEqual(RelaunchPreflight.evaluate(bundlePath: "/x/.build/debug", installedBuildDate: date, helperPreparable: true)?.code, "not_an_app_bundle")
        XCTAssertEqual(RelaunchPreflight.evaluate(bundlePath: "/Applications/Commandem.app", installedBuildDate: nil, helperPreparable: true)?.code, "installed_bundle_unreadable")
        XCTAssertEqual(RelaunchPreflight.evaluate(bundlePath: "/Applications/Commandem.app", installedBuildDate: date, helperPreparable: false)?.code, "helper_unavailable")
        for failure in ["/x/.build/debug"].compactMap({ RelaunchPreflight.evaluate(bundlePath: $0, installedBuildDate: date, helperPreparable: true) }) {
            XCTAssertFalse(failure.reason.contains("\u{2014}"))
            XCTAssertFalse(failure.reason.contains("_"), "plain words, no code names")
        }
    }

    // MARK: Test isolation of the relaunch log

    func testUnderTestsWithoutAnOverrideTheLogIsAPrivateTempFileNotTheRealSupportDir() {
        let real = URL(fileURLWithPath: "/Users/owner/Library/Application Support/commandem", isDirectory: true)
        let url = AppUpdateWatch.noteLogURL(environment: [:], underTests: true, realSupport: real)
        XCTAssertFalse(url.path.hasPrefix(real.path), "tests must never resolve the real support dir: \(url.path)")
        XCTAssertEqual(url.lastPathComponent, "update_watch.log")
        XCTAssertTrue(url.path.hasPrefix(FileManager.default.temporaryDirectory.resolvingSymlinksInPath().path)
                      || url.path.hasPrefix(FileManager.default.temporaryDirectory.path), url.path)
    }

    func testAnExplicitSupportOverrideAndANormalLaunchAreHonored() {
        let chosen = URL(fileURLWithPath: "/tmp/chosen-support", isDirectory: true)
        XCTAssertEqual(AppUpdateWatch.noteLogURL(environment: ["COMMANDEM_SUPPORT_DIR": "/tmp/chosen-support"],
                                                 underTests: true, realSupport: chosen).path, "/tmp/chosen-support/update_watch.log")
        let real = URL(fileURLWithPath: "/Users/owner/Library/Application Support/commandem", isDirectory: true)
        XCTAssertEqual(AppUpdateWatch.noteLogURL(environment: [:], underTests: false, realSupport: real).path,
                       real.appendingPathComponent("update_watch.log").path)
    }

    private func withOwnedParent(_ body: (NSWindow) async throws -> Void) async throws {
        _ = NSApplication.shared
        let pid = ProcessInfo.processInfo.processIdentifier
        let initiallyForeground = NSWorkspace.shared.frontmostApplication?.processIdentifier == pid
        let parent = OffscreenWindow(contentRect: NSRect(x: -20000, y: -20000, width: 640, height: 480),
            styleMask: [.titled, .closable], backing: .buffered, defer: false)
        parent.isReleasedWhenClosed = false
        parent.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 640, height: 480))
        parent.initialFirstResponder = nil
        parent.setFrame(NSRect(x: -20000, y: -20000, width: 640, height: 480), display: false)
        defer {
            parent.orderOut(nil); parent.contentView = nil; parent.close()
            XCTAssertTrue(initiallyForeground || NSWorkspace.shared.frontmostApplication?.processIdentifier != pid,
                "INSTRUMENT_INVALID: owned presenter cannot activate the test application")
        }
        guard !parent.isVisible, !parent.isKeyWindow, !parent.isMainWindow,
              !parent.canBecomeKey, !parent.canBecomeMain,
              NSScreen.screens.allSatisfy({ !$0.frame.intersects(parent.frame) }) else {
            throw NSError(domain: "INSTRUMENT_INVALID.OwnedReadingParent", code: 1)
        }
        try await body(parent)
    }
    private func requireOwnedConfirmation(_ parent: NSWindow) async throws -> NSAlert {
        let attached = await wait {
            guard let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting else { return false }
            return alert.window.sheetParent === parent && parent.attachedSheet === alert.window
        }
        let alert = try XCTUnwrap(AppUpdateWatch.activeRelaunchConfirmationForTesting)
        guard attached, !parent.isKeyWindow, !parent.isMainWindow,
              !alert.window.isKeyWindow, !alert.window.isMainWindow,
              NSScreen.screens.allSatisfy({ !$0.frame.intersects(parent.frame) && !$0.frame.intersects(alert.window.frame) }) else {
            throw NSError(domain: "INSTRUMENT_INVALID.OwnedReadingSheet", code: 1)
        }
        print("RELAUNCH_READING_WINDOW frame=\(NSStringFromRect(alert.window.frame)) visible=\(alert.window.isVisible) key=\(alert.window.isKeyWindow) main=\(alert.window.isMainWindow) actualonscreen=\(AppUpdateWatch.isRelaunchConfirmationPresented)")
        return alert
    }

    func testReadingPredicateKeepsActualSheetPastTimeoutUntilNotNow() async throws {
        try await withOwnedParent { parent in
            try await withFixture(timeout: 1) { fixture in
                fixture.realParent = parent
                // Only the reading/onscreen predicate is injected. The actual
                // native sheet, timeout task and button callback are real.
                fixture.presentationVisible = true
                _ = try fixture.chat(busy: true)
                AppUpdateWatch.relaunch()
                let alert = try await requireOwnedConfirmation(parent)
                XCTAssertFalse(AppUpdateWatch.isRelaunchConfirmationPresented,
                    "Fixture is offscreen; this is NOT a real onscreen-reading measurement")
                try await Task.sleep(nanoseconds: 1_250_000_000)
                XCTAssertTrue(AppUpdateWatch.activeRelaunchConfirmationForTesting === alert,
                    "SEMANTIC_RED: reading an onscreen choice must not expire consent at the watchdog deadline")
                XCTAssertTrue(parent.attachedSheet === alert.window)
                XCTAssertEqual(fixture.refusals, []); XCTAssertEqual(fixture.launches, 0)
                if AppUpdateWatch.activeRelaunchConfirmationForTesting === alert,
                   parent.attachedSheet === alert.window { alert.buttons[0].performClick(nil) }
                let cancelled = await wait { AppUpdateWatch.activeRelaunchConfirmationForTesting == nil && parent.attachedSheet == nil }
                XCTAssertTrue(cancelled)
                XCTAssertEqual(fixture.launches, 0)
            }
        }
    }

    func testRepeatedPendingPressRevealsSameActualSheetUsingCapturedEffects() async throws {
        try await withOwnedParent { parent in
            try await withFixture { fixture in
                fixture.realParent = parent
                _ = try fixture.chat(busy: true)
                AppUpdateWatch.relaunch()
                let alert = try await requireOwnedConfirmation(parent)
                let samples = fixture.samples
                // Repeated presses must use the ORIGINAL request's captured
                // ports, not a later fixture/production effects lookup.
                let replacement = Fixture()
                AppUpdateWatch.guardEffectsForTesting = replacement.effects(timeout: 2)
                for _ in 0..<3 { AppUpdateWatch.relaunch() }
                XCTAssertEqual(fixture.forwarded, 3, "SEMANTIC_RED: repeated pending presses reveal the existing decision")
                XCTAssertEqual(fixture.nativeForwardResults, [true, true, true])
                XCTAssertEqual(replacement.forwarded, 0)
                XCTAssertEqual(fixture.samples, samples)
                XCTAssertEqual(fixture.prompts, 1); XCTAssertEqual(fixture.launches, 0)
                XCTAssertTrue(AppUpdateWatch.activeRelaunchConfirmationForTesting === alert)
                let retained = try await requireOwnedConfirmation(parent)
                XCTAssertTrue(retained === alert)
                if AppUpdateWatch.activeRelaunchConfirmationForTesting === alert,
                   parent.attachedSheet === alert.window { alert.buttons[0].performClick(nil) }
                let cancelled = await wait { AppUpdateWatch.activeRelaunchConfirmationForTesting == nil && parent.attachedSheet == nil }
                XCTAssertTrue(cancelled)
                XCTAssertEqual(fixture.launches, 0)
            }
        }
    }

    func testActualOffscreenLostCompletionStillTimesOutAndInvalidatesConsent() async throws {
        try await withOwnedParent { parent in
            try await withFixture(timeout: 1) { fixture in
                fixture.realParent = parent
                fixture.presentationVisible = nil
                _ = try fixture.chat(busy: true)
                AppUpdateWatch.relaunch()
                _ = try await requireOwnedConfirmation(parent)
                XCTAssertFalse(AppUpdateWatch.isRelaunchConfirmationPresented)
                let stale = try XCTUnwrap(fixture.answers.first)
                let refused = await wait { fixture.refusals.count == 1 }
                XCTAssertTrue(refused, "An actual offscreen lost completion retains its bounded recovery")
                let closed = await wait { AppUpdateWatch.activeRelaunchConfirmationForTesting == nil && parent.attachedSheet == nil }
                XCTAssertTrue(closed)
                stale(true)
                await Task.yield()
                XCTAssertEqual(fixture.launches, 0)
                XCTAssertEqual(fixture.refusals, ["Relaunch timed out. Try again."])
            }
        }
    }


    // MARK: relaunch journal (Mission m-d881024a, stage 1)

    private func journal() -> [RelaunchJournal.Event] { RelaunchJournal.read(supportDir: ThemeStore.supportDir) }

    func testURLRelaunchWithABusyChatAndNoGrantWritesARefusedJournalLine() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(busy: true)
            AppUpdateWatch.relaunchFromURL()
            let prompted = await wait { fixture.prompts == 1 }
            XCTAssertTrue(prompted)
            let events = journal()
            XCTAssertEqual(events.map(\.outcome), [.requested, .refused], "\(events)")
            let refused = try XCTUnwrap(events.last)
            XCTAssertEqual(refused.requester, "url")
            XCTAssertEqual(refused.origin, .agent)
            XCTAssertEqual(refused.reason, "needs-owner")
            XCTAssertEqual(refused.v, RelaunchJournal.schema)
            XCTAssertEqual(refused.oldPid, ProcessInfo.processInfo.processIdentifier)
            XCTAssertEqual(Set(events.map(\.requestId)).count, 1, "one request id across the transitions")
            let row = try XCTUnwrap(refused.chats.first { $0.tabKey == chat.registryPreferenceKey })
            XCTAssertTrue(row.busy)
            XCTAssertEqual(fixture.launches, 0, "stage 1 adds no force path: the owner prompt still decides")
            XCTAssertFalse(FileManager.default.fileExists(atPath: receiptURL().path))
            fixture.answer(false)
        }
    }

    func testClickingNotNowWritesADeclinedJournalLineAndLogsIt() async throws {
        try await withOwnedParent { parent in
            try await withFixture { fixture in
                fixture.realParent = parent
                fixture.presentationVisible = true
                _ = try fixture.chat(busy: true)
                AppUpdateWatch.relaunch(requester: .button)
                let alert = try await requireOwnedConfirmation(parent)
                XCTAssertEqual(journal().map(\.outcome), [.requested, .deferred], "an owner request waits on the prompt")
                alert.buttons[0].performClick(nil)
                let closed = await wait { AppUpdateWatch.activeRelaunchConfirmationForTesting == nil }
                XCTAssertTrue(closed)
                let events = journal()
                XCTAssertEqual(events.map(\.outcome), [.requested, .deferred, .declined], "\(events)")
                XCTAssertEqual(events.last?.origin, .owner)
                XCTAssertTrue(fixture.logs.contains { $0.hasPrefix("relaunch-work declined") }, "\(fixture.logs)")
                XCTAssertEqual(fixture.launches, 0)
            }
        }
    }

    func testAdmittedRelaunchWritesAdmittedAndNextLaunchWritesCompletedWithTheNewPid() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.launchResult = true
            AppUpdateWatch.relaunch(requester: .button)
            let launched = await wait { fixture.launches == 1 }
            XCTAssertTrue(launched)
            let events = journal()
            XCTAssertEqual(events.map(\.outcome), [.requested, .admitted], "\(events)")
            let admitted = try XCTUnwrap(events.last)
            XCTAssertEqual(admitted.requester, "button")
            XCTAssertEqual(admitted.origin, .owner)
            XCTAssertEqual(admitted.chats.count, 1)
            XCTAssertNil(admitted.newPid)
            let me = ProcessInfo.processInfo.processIdentifier
            XCTAssertNil(RelaunchJournal.completeIfAdmitted(supportDir: ThemeStore.supportDir, pid: me),
                         "the old process must not complete its own request")
            let done = try XCTUnwrap(RelaunchJournal.completeIfAdmitted(supportDir: ThemeStore.supportDir, pid: me &+ 1))
            XCTAssertEqual(done.outcome, .completed)
            XCTAssertEqual(done.newPid, me &+ 1)
            XCTAssertEqual(done.oldPid, me)
            XCTAssertEqual(done.requestId, admitted.requestId)
            XCTAssertNil(RelaunchJournal.completeIfAdmitted(supportDir: ThemeStore.supportDir, pid: me &+ 2),
                         "a completed request is not completed twice")
            XCTAssertEqual(journal().map(\.outcome), [.requested, .admitted, .completed])
            RelaunchProgress.shared.inProgress = false // the fixture's helper "succeeded"; nothing ends this process
        }
    }

    func testHelperFailureWritesFailedAndNeverCompletes() async throws {
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.launchResult = false
            AppUpdateWatch.relaunch(requester: .button)
            _ = await wait { fixture.failures.count == 1 }
            XCTAssertEqual(journal().map(\.outcome), [.requested, .admitted, .failed])
            XCTAssertNil(RelaunchJournal.completeIfAdmitted(supportDir: ThemeStore.supportDir,
                                                            pid: ProcessInfo.processInfo.processIdentifier &+ 1))
        }
    }

    func testTimeoutWritesExpiredAndPreflightRefusalWritesRefused() async throws {
        try await withFixture(timeout: 0.2) { fixture in
            _ = try fixture.chat(busy: true)
            AppUpdateWatch.relaunch()
            _ = await wait { fixture.refusals.count == 1 }
            XCTAssertEqual(journal().last?.outcome, .expired)
            XCTAssertEqual(journal().last?.reason, "timeout")
        }
        try await withFixture { fixture in
            _ = try fixture.chat(busy: false, live: true)
            fixture.preflightFailure = RelaunchFailure(code: "not_an_app_bundle", reason: "fixture")
            AppUpdateWatch.relaunch(requester: .button)
            _ = await wait { fixture.failures.count == 1 }
            XCTAssertEqual(journal().last?.outcome, .refused)
            XCTAssertEqual(journal().last?.reason, "not_an_app_bundle")
        }
    }

    // Pending: the VM tests of the unattended-relaunch design (tests 3 to 12) need the grant and
    // wait stages, which are not built yet. Listed so they are not lost.
    func testPendingVMTests3To12() throws {
        throw XCTSkip("""
            pending VM tests 3-12 of the unattended-relaunch design (later stages): \
            3 idle-window grant admits; 4 busy chat holds until idle; 5 N-minute expiry writes expired; \
            6 agent below auto mode refused needs-owner; 7 agent in auto mode admitted without owner grant; \
            8 grant is single-use; 9 chat busy again at the idle edge re-defers; 10 relaunch survives \
            detached chats and completes; 11 failed helper restarts chats and journals failed; \
            12 journal and receipt agree after a real relaunch.
            """)
    }
}
