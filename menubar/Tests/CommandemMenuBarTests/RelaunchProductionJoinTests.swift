import AppKit
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Real relaunch entry, production census closure and production presenter.
/// Only the external launch and logging ports are replaced. An owned hidden
/// parent is injected through the DEBUG native-parent port, not a fake confirm.
@MainActor
final class RelaunchProductionJoinTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private struct Birth: Equatable {
        let pid: Int32
        let ppid: Int32
        let seconds: Int64
        let microseconds: Int64
        func sameProcess(as other: Self) -> Bool {
            pid == other.pid && seconds == other.seconds && microseconds == other.microseconds
        }
    }
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: rect.size)
        }
    }
    @MainActor private final class Fixture {
        let root: URL
        let process = Process()
        let input = Pipe()
        let output = Pipe()
        var records: [String: Int32] = [:]
        var bytes = Data()
        var births: [Int32: Birth] = [:]
        var launches = 0
        var logs: [String] = []
        let project = "guard-native-fixture-" + UUID().uuidString
        let namespace = "guard-native-tab-" + UUID().uuidString
        let parent: OffscreenWindow
        let frontmost: pid_t?
        var chat: CommandemChat?

        init() throws {
            frontmost = NSWorkspace.shared.frontmostApplication?.processIdentifier
            parent = OffscreenWindow(contentRect: NSRect(x: -20000, y: -20000, width: 640, height: 480),
                styleMask: [.titled, .closable], backing: .buffered, defer: false)
            parent.isReleasedWhenClosed = false
            parent.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 640, height: 480))
            parent.setFrame(NSRect(x: -20000, y: -20000, width: 640, height: 480), display: false)
            root = FileManager.default.temporaryDirectory.appendingPathComponent("guard-native-tree-" + UUID().uuidString)
            var prepared = false
            defer {
                if !prepared { try? FileManager.default.removeItem(at: root); parent.close() }
            }
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            let wrapper = root.appendingPathComponent("proxy-wrapper")
            let native = root.appendingPathComponent("native-tree.pl")
            // The script is launch intent; the actual child image is native
            // Perl. No provider, model, credentials or content are consulted.
            try """
            #!/bin/sh
            primary=
            finish() {
              if [ -n "$primary" ]; then
                kill -TERM "$primary" 2>/dev/null
                wait "$primary" 2>/dev/null
              fi
            }
            trap 'finish; exit 0' TERM INT HUP
            /usr/bin/perl "$1" <&0 &
            primary=$!
            wait "$primary"
            """.write(to: wrapper, atomically: false, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: wrapper.path)
            try #"""
            use strict;
            use warnings;
            $| = 1;
            my $helper = 0;
            my ($reader, $writer);
            $SIG{TERM} = sub { die "owned stop\n"; };
            $SIG{ALRM} = sub { die "owned deadline\n"; };
            eval {
              alarm 20;
              pipe($reader, $writer) or die "pipe\n";
              $helper = fork();
              defined($helper) or die "fork\n";
              if ($helper == 0) {
                close($writer);
                my $worker = 0;
                my $finish = sub {
                  if ($worker) { kill 'TERM', $worker; waitpid($worker, 0); }
                  exit 0;
                };
                $SIG{TERM} = $finish;
                $SIG{ALRM} = $finish;
                alarm 20;
                print "H $$\n";
                while (my $command = <$reader>) {
                  if ($command eq "ADD\n" && !$worker) {
                    $worker = fork();
                    defined($worker) or die "fork worker\n";
                    if ($worker == 0) {
                      $SIG{TERM} = 'DEFAULT';
                      $SIG{ALRM} = 'DEFAULT';
                      alarm 20;
                      sleep 20;
                      exit 0;
                    }
                    print "W $worker\n";
                  }
                }
                $finish->();
              }
              close($reader);
              select((select($writer), $| = 1)[0]);
              print "P $$\n";
              while (my $command = <STDIN>) {
                last if $command eq "EXIT\n";
                print $writer $command;
              }
            };
            close($writer) if $writer;
            if ($helper > 0) { kill 'TERM', $helper; waitpid($helper, 0); }
            exit 0;
            """#.write(to: native, atomically: false, encoding: .utf8)
            process.executableURL = wrapper
            process.arguments = [native.path]
            process.standardInput = input
            process.standardOutput = output
            process.standardError = FileHandle.nullDevice
            prepared = true
        }
        func launch() throws {
            try process.run()
            try? input.fileHandleForReading.close()
            try? output.fileHandleForWriting.close()
            let fd = output.fileHandleForReading.fileDescriptor
            let flags = fcntl(fd, F_GETFL)
            guard flags >= 0, fcntl(fd, F_SETFL, flags | O_NONBLOCK) == 0 else {
                throw Invalid.fixture("INSTRUMENT_INVALID: native witness pipe is not nonblocking")
            }
        }

        func readWitness() throws {
            var chunk = [UInt8](repeating: 0, count: 128)
            let size = chunk.withUnsafeMutableBytes {
                Darwin.read(output.fileHandleForReading.fileDescriptor, $0.baseAddress, $0.count)
            }
            if size < 0 {
                guard errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: native witness read failed")
                }
                return
            }
            guard bytes.count + max(0, size) <= 256 else {
                throw Invalid.fixture("INSTRUMENT_INVALID: native witness exceeded PID-only bound")
            }
            if size > 0 { bytes.append(contentsOf: chunk.prefix(size)) }
            while let newline = bytes.firstIndex(of: 0x0A) {
                let line = String(decoding: bytes[..<newline], as: UTF8.self)
                bytes.removeSubrange(...newline)
                let parts = line.split(separator: " ")
                guard parts.count == 2, ["P", "H", "W"].contains(String(parts[0])),
                      let pid = Int32(parts[1]), pid > 1, records[String(parts[0])] == nil else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: native witness is not a unique PID record")
                }
                records[String(parts[0])] = pid
            }
        }
    }

    /// Independent kernel witness. Not the product census or policy helper.
    private static func birth(_ pid: Int32) -> Birth? {
        var info = kinfo_proc(), size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let result = mib.withUnsafeMutableBufferPointer { sysctl($0.baseAddress, UInt32($0.count), &info, &size, nil, 0) }
        guard result == 0, size == MemoryLayout<kinfo_proc>.stride,
              info.kp_proc.p_pid == pid, Int32(info.kp_proc.p_stat) != Int32(SZOMB) else { return nil }
        let start = info.kp_proc.p_un.__p_starttime
        return Birth(pid: pid, ppid: info.kp_eproc.e_ppid,
            seconds: Int64(start.tv_sec), microseconds: Int64(start.tv_usec))
    }
    private static func stillOwnedAlive(_ row: Birth) -> Bool {
        birth(row.pid).map { $0.sameProcess(as: row) } ?? false
    }
    private func wait(seconds: TimeInterval = 3, _ condition: () throws -> Bool) async throws -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        while try !condition(), ProcessInfo.processInfo.systemUptime < deadline {
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        return try condition()
    }
    private func witness(_ fixture: Fixture, worker: Bool = false) async throws {
        let delivered = try await wait {
            try fixture.readWitness()
            return fixture.records["P"] != nil && fixture.records["H"] != nil && (!worker || fixture.records["W"] != nil)
        }
        guard delivered, fixture.process.isRunning,
              let primary = fixture.records["P"], let helper = fixture.records["H"],
              let root = Self.birth(fixture.process.processIdentifier),
              let p = Self.birth(primary), let h = Self.birth(helper),
              p.ppid == root.pid, h.ppid == p.pid else {
            throw Invalid.fixture("INSTRUMENT_INVALID: actual proxy/native-primary/resident-helper tree absent")
        }
        var path = [CChar](repeating: 0, count: 4 * Int(MAXPATHLEN))
        let length = path.withUnsafeMutableBytes { proc_pidpath(primary, $0.baseAddress, UInt32($0.count)) }
        guard length > 0, Int(length) < path.count,
              String(cString: path).split(separator: "/").last?.hasPrefix("perl") == true else {
            throw Invalid.fixture("INSTRUMENT_INVALID: script did not launch the actual native Perl primary")
        }
        for row in [root, p, h] {
            if let previous = fixture.births[row.pid], previous != row {
                throw Invalid.fixture("INSTRUMENT_INVALID: native baseline PID birth changed")
            }
            fixture.births[row.pid] = row
        }
        if worker {
            guard let pid = fixture.records["W"], let row = Self.birth(pid), row.ppid == h.pid,
                  fixture.births[row.pid] == nil else {
                throw Invalid.fixture("INSTRUMENT_INVALID: new grandchild was not independently delivered")
            }
            fixture.births[row.pid] = row
        }
        print("RELAUNCH_JOIN_DELIVERED native_primary=1 resident_helper=1 added_grandchild=\(worker ? 1 : 0) proxy_alive=1")
    }
    private func noActivation(_ fixture: Fixture) -> Bool {
        let ownPID = ProcessInfo.processInfo.processIdentifier
        return (fixture.frontmost == ownPID || NSWorkspace.shared.frontmostApplication?.processIdentifier != ownPID)
            && !fixture.parent.isKeyWindow && !fixture.parent.isMainWindow
    }
    private func ownedAlert(_ fixture: Fixture) async throws -> NSAlert {
        let attached = try await wait {
            guard let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting else { return false }
            return fixture.parent.attachedSheet === alert.window && alert.window.sheetParent === fixture.parent
        }
        guard attached, let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting,
              noActivation(fixture), !alert.window.isKeyWindow, !alert.window.isMainWindow,
              NSScreen.screens.allSatisfy({ !$0.frame.intersects(fixture.parent.frame) && !$0.frame.intersects(alert.window.frame) }) else {
            throw Invalid.fixture("INSTRUMENT_INVALID: actual presenter did not attach to the owned offscreen nonkey parent without focus change")
        }
        return alert
    }
    private func cancel(_ alert: NSAlert, fixture: Fixture) async throws {
        alert.buttons[0].performClick(nil)
        let cancelled = try await wait { fixture.parent.attachedSheet == nil && AppUpdateWatch.activeRelaunchConfirmationForTesting == nil }
        XCTAssertTrue(cancelled, "Actual native Not now must complete cancellation")
        XCTAssertEqual(fixture.launches, 0)
        XCTAssertTrue(fixture.process.isRunning)
        XCTAssertTrue(ChatRegistry.shared.allChats().contains { $0.chat === fixture.chat })
        XCTAssertTrue(noActivation(fixture))
    }

    private func withFixture(_ body: (Fixture, CommandemChat) async throws -> Void) async throws {
        try await ChatRegistry.withIsolatedRegistryForTesting { _ in
            try await withOwnedFixture(body)
        }
    }

    private func withOwnedFixture(_ body: (Fixture, CommandemChat) async throws -> Void) async throws {
        _ = NSApplication.shared
        let registry = ChatRegistry.shared.allChats()
        let progressIdle = !RelaunchProgress.shared.inProgress
        let effectsUnmodified = AppUpdateWatch.guardEffectsForTesting == nil
        let confirmationClear = AppUpdateWatch.activeRelaunchConfirmationForTesting == nil
        let refusalClear = AppUpdateWatch.activeRelaunchRefusalForTesting == nil
        let registryEmpty = registry.isEmpty
        guard progressIdle, effectsUnmodified, confirmationClear, refusalClear, registryEmpty else {
            // No raw caption/namespace is logged. Known synthetic writer families
            // are admitted as fixed labels; everything else remains only a count.
            let families = ["pane-find-links-fixture-", "pane-find-fixture-", "markdown-route-visible-",
                            "two-pane-", "provider-slots-", "provider-release-", "provider-preserve-",
                            "matrix-host-", "mounted-note-", "named-pipeline-", "news-mounted-",
                            "links-cleanup-unrelated-", "markdown-cleanup-unrelated-", "independent-cleanup-unrelated-"]
            var counts = Dictionary(uniqueKeysWithValues: families.map { ($0, 0) })
            counts["other"] = 0
            for row in registry {
                let family = families.first(where: { row.project.hasPrefix($0) }) ?? "other"
                counts[family, default: 0] += 1
            }
            let receipt: [String: Any] = ["schema": 1, "progress_idle": progressIdle,
                "effects_unmodified": effectsUnmodified, "confirmation_clear": confirmationClear,
                "refusal_clear": refusalClear, "registry_empty": registryEmpty,
                "registry_count": registry.count, "fixture_family_counts": counts]
            let data = try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
            print("RELAUNCH_JOIN_ADMISSION_V1 " + String(decoding: data, as: UTF8.self))
            throw Invalid.fixture("INSTRUMENT_INVALID: production-join worker is not isolated")
        }
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: "guard-production-join-" + UUID().uuidString))
        let previousDefaults = TestPrefsOverride.active
        let previousRecovery = LiveChatRelaunchRecovery.active
        let previousParent = AppUpdateWatch.relaunchPresentationParentForTesting
        let fixture = try Fixture()
        TestPrefsOverride.active = defaults
        LiveChatRelaunchRecovery.active = nil
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        AppUpdateWatch.relaunchPresentationParentForTesting = fixture.parent
        let production = AppUpdateWatch.relaunchGuardEffects
        AppUpdateWatch.guardEffectsForTesting = .init(
            descendants: production.descendants, confirm: production.confirm,
            launch: { fixture.launches += 1; return false }, log: { fixture.logs.append($0) },
            refuse: production.refuse)
        var failure: Error?
        do {
            guard !fixture.parent.isVisible, !fixture.parent.canBecomeKey, !fixture.parent.canBecomeMain,
                  noActivation(fixture), NSScreen.screens.allSatisfy({ !$0.frame.intersects(fixture.parent.frame) }) else {
                throw Invalid.fixture("INSTRUMENT_INVALID: native parent is not hidden and offscreen")
            }
            try fixture.launch()
            if let root = Self.birth(fixture.process.processIdentifier) { fixture.births[root.pid] = root }
            try await witness(fixture)
            let chat = ChatRegistry.shared.chat(project: fixture.project, key: fixture.namespace, agent: "codex")
            chat.testSeedTransportCapableProcess(fixture.process, transportDir: "", stdin: fixture.input.fileHandleForWriting)
            chat.busy = false
            fixture.chat = chat
            try await body(fixture, chat)
        } catch { failure = error }
        // Keep harmless launch/log and owned parent hooks through all real
        // cancellation/teardown callbacks. Never restore a live external launch.
        AppUpdateWatch.resetGuardForTesting()
        ChatRegistry.shared.forceFinishQuit()
        ChatRegistry.shared.stopAll()
        try? fixture.input.fileHandleForWriting.close()
        if fixture.process.isRunning { fixture.process.terminate() }
        var drained = try await wait(seconds: 4) {
            !fixture.process.isRunning && fixture.births.values.allSatisfy { !Self.stillOwnedAlive($0) }
                && !RelaunchProgress.shared.inProgress
        }
        if !drained {
            // Only independently witnessed owned PID/birth pairs, leaf first.
            let order = [fixture.records["W"], fixture.records["H"], fixture.records["P"], fixture.process.processIdentifier]
            for pid in order.compactMap({ $0 }) {
                if let row = fixture.births[pid], Self.stillOwnedAlive(row) { _ = Darwin.kill(row.pid, SIGKILL) }
            }
            drained = try await wait(seconds: 2) {
                !fixture.process.isRunning && fixture.births.values.allSatisfy { !Self.stillOwnedAlive($0) }
                    && !RelaunchProgress.shared.inProgress
            }
        }
        guard drained else {
            throw Invalid.fixture("INSTRUMENT_INVALID: owned processes/callbacks did not drain; harmless hooks retained")
        }
        fixture.parent.orderOut(nil)
        fixture.parent.contentView = nil
        fixture.parent.close()
        try? fixture.output.fileHandleForReading.close()
        do { try FileManager.default.removeItem(at: fixture.root) }
        catch { failure = failure ?? error }
        XCTAssertTrue(noActivation(fixture), "INSTRUMENT_INVALID: fixture activated its own test process")
        AppUpdateWatch.guardEffectsForTesting = nil
        AppUpdateWatch.relaunchPresentationParentForTesting = previousParent
        LiveChatRelaunchRecovery.active = previousRecovery
        TestPrefsOverride.active = previousDefaults
        if let failure { throw failure }
    }

    func testRetainedStoppedAndNeverStartedChatsDoNotPromptAtTheRealEntry() async throws {
        try await withFixture { fixture, chat in
            let recorded = await chat.testRecordRelaunchIdleBaseline()
            XCTAssertTrue(recorded, "the existing idle provider cohort must be genuinely observed")
            let receiver = fixture.root.appendingPathComponent("stopped-fixture-receiver")
            try "#!/bin/sh\nexec /bin/cat\n".write(to: receiver, atomically: false, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: receiver.path)
            for index in 0..<2 {
                let stopped = ChatRegistry.shared.chat(project: fixture.project,
                    key: fixture.namespace + "-stopped-\(index)", agent: "codex")
                defer { stopped.stop() }
                stopped.start(commandemPath: receiver.path, project: fixture.project,
                              mode: "default", resume: nil, agent: "codex")
                let started = try await wait { stopped.isRunning }
                XCTAssertTrue(started, "the stopped arm must first own a real local fake receiver")
                let pid = try XCTUnwrap(stopped.processIdentifierForTesting)
                let birth = try XCTUnwrap(Self.birth(pid))
                fixture.births[pid] = birth
                XCTAssertTrue(stopped.everStarted)
                stopped.testSetMessages([.init(role: "assistant", text: "Retained synthetic history.")])
                stopped.stop()
                let exited = try await wait { !Self.stillOwnedAlive(birth) }
                XCTAssertTrue(exited, "the stopped arm's exact local receiver must have exited")
                XCTAssertFalse(stopped.isRunning)
                XCTAssertFalse(stopped.busy)
                XCTAssertTrue(stopped.hasMessages)
                let neverStarted = ChatRegistry.shared.chat(project: fixture.project,
                    key: fixture.namespace + "-never-\(index)", agent: "claude")
                XCTAssertFalse(neverStarted.everStarted)
                XCTAssertFalse(neverStarted.isRunning)
                XCTAssertFalse(neverStarted.busy)
            }
            let rows = ChatRegistry.shared.relaunchGuardChats()
            XCTAssertEqual(rows.count, 5)
            XCTAssertTrue(rows.allSatisfy { !$0.busy })
            XCTAssertEqual(rows.filter { !$0.live && $0.pid == nil }.count, 4)
            let counts = await AppUpdateWatch.sampleRelaunchWork(pids: [fixture.process.processIdentifier])
            XCTAssertEqual(counts[fixture.process.processIdentifier], 0,
                           "the only live provider has no work beyond its actual recorded idle cohort")

            AppUpdateWatch.relaunch()

            let admitted = try await wait { fixture.launches == 1 }
            XCTAssertTrue(admitted, "retained stopped or unstarted history is not running work")
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting,
                         "the real presenter must not be requested for inert retained controllers")
        }
    }

    /// No recorded idle baseline and no observed turn: nothing proves work and nothing can be lost, so the
    /// real entry census proceeds without a prompt. Positive evidence (a new child after a baseline) still
    /// prompts; see testNewGrandchildAfterRecordedIdleBaselinePromptsThroughRealPresenter.
    /// A live chat that never had a turn gets its baseline at first live, so a quiet one is not listed
    /// and one with an extra background child is listed as background work.
    func testFirstLiveBaselineRecordsBeforeAnyTurnAndQuietChatIsNotListed() async throws {
        try await withFixture { fixture, chat in
            let id = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first?.id)
            XCTAssertNil(RelaunchChatInventory.idleBaseline(chatID: id))
            chat.testScheduleInitialRelaunchBaseline()
            let recorded = try await wait { RelaunchChatInventory.idleBaseline(chatID: id) != nil }
            XCTAssertTrue(recorded, "SEMANTIC_RED: first-live baseline is not recorded before any turn")
            AppUpdateWatch.relaunch()
            let admitted = try await wait { fixture.launches == 1 }
            XCTAssertTrue(admitted)
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting)
        }
    }

    func testExtraBackgroundChildAfterFirstLiveBaselineIsListedAsBackground() async throws {
        try await withFixture { fixture, chat in
            let id = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first?.id)
            chat.testScheduleInitialRelaunchBaseline()
            let recorded = try await wait { RelaunchChatInventory.idleBaseline(chatID: id) != nil }
            XCTAssertTrue(recorded, "SEMANTIC_RED: first-live baseline is not recorded before any turn")
            try fixture.input.fileHandleForWriting.write(contentsOf: Data("ADD\n".utf8))
            try await witness(fixture, worker: true)
            XCTAssertFalse(chat.busy)
            AppUpdateWatch.relaunch()
            let alert = try await ownedAlert(fixture)
            XCTAssertTrue(alert.accessoryView.flatMap { ($0 as? NSScrollView)?.documentView as? NSTextView }?
                .string.contains("background process running") == true)
            XCTAssertEqual(fixture.launches, 0)
            try await cancel(alert, fixture: fixture)
        }
    }

    func testUnknownNativeTreeWithNoTurnHistoryProceedsWithoutPrompt() async throws {
        try await withFixture { fixture, chat in
            XCTAssertFalse(chat.busy)
            AppUpdateWatch.relaunch()
            let admitted = try await wait { fixture.launches == 1 }
            XCTAssertTrue(admitted)
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting)
        }
    }
    func testRecordedIdleWrapperNativePrimaryAndResidentHelperDoNotPrompt() async throws {
        try await withFixture { fixture, chat in
            let recorded = await chat.testRecordRelaunchIdleBaseline()
            XCTAssertTrue(recorded, "SEMANTIC_RED: real launch/idle baseline collector is not joined")
            let measured = await AppUpdateWatch.sampleRelaunchWork(pids: [fixture.process.processIdentifier])
            XCTAssertEqual(measured[fixture.process.processIdentifier], 0,
                "SEMANTIC_RED: launch wrapper/native image difference and resident idle helper are not work")
            AppUpdateWatch.relaunch()
            let resolved = try await wait { fixture.launches == 1 || AppUpdateWatch.activeRelaunchConfirmationForTesting != nil }
            XCTAssertTrue(resolved)
            if AppUpdateWatch.activeRelaunchConfirmationForTesting != nil { _ = try await ownedAlert(fixture) }
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting, "SEMANTIC_RED: verified idle tree must not prompt")
            XCTAssertEqual(fixture.launches, 1)
        }
    }
    func testActualTurnEndPublishesIdleBaselineWithoutDebugCollector() async throws {
        try await withFixture { fixture, chat in
            let row = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first)
            XCTAssertNil(RelaunchChatInventory.idleBaseline(chatID: row.id))
            chat.busy = true
            chat.busy = false
            let published = try await wait {
                RelaunchChatInventory.idleBaseline(chatID: row.id) != nil
            }
            XCTAssertTrue(published, "SEMANTIC_RED: actual turn-end must publish the native idle cohort without a debug collector")
            let measured = await AppUpdateWatch.sampleRelaunchWork(pids: [fixture.process.processIdentifier])
            XCTAssertEqual(measured[fixture.process.processIdentifier], 0)
        }
    }

    func testNewGrandchildAfterRecordedIdleBaselinePromptsThroughRealPresenter() async throws {
        try await withFixture { fixture, chat in
            let recorded = await chat.testRecordRelaunchIdleBaseline()
            XCTAssertTrue(recorded, "SEMANTIC_RED: real idle baseline collector is not joined")
            try fixture.input.fileHandleForWriting.write(contentsOf: Data("ADD\n".utf8))
            try await witness(fixture, worker: true)
            XCTAssertFalse(chat.busy, "The worker predicate must not depend on busy")
            let measured = await AppUpdateWatch.sampleRelaunchWork(pids: [fixture.process.processIdentifier])
            XCTAssertEqual(measured[fixture.process.processIdentifier], 1,
                "SEMANTIC_RED: only the independently delivered new grandchild is work")
            AppUpdateWatch.relaunch()
            let alert = try await ownedAlert(fixture)
            XCTAssertFalse(alert.informativeText.contains("could not tell whether these are busy."))
            XCTAssertTrue(fixture.process.isRunning)
            XCTAssertEqual(fixture.launches, 0)
            try await cancel(alert, fixture: fixture)
        }
    }

    func testQueuedTurnEndCannotRecordReplacementProxyBeforeItsFirstTurn() async throws {
        try await withFixture { fixture, chat in
            let replacement = Process(), input = Pipe(), output = Pipe()
            replacement.executableURL = URL(fileURLWithPath: "/bin/sh")
            replacement.arguments = ["-c", """
                /bin/sleep 20 &
                primary=$!
                finish() { kill -TERM "$primary" 2>/dev/null; wait "$primary" 2>/dev/null; }
                trap 'finish; exit 0' TERM INT HUP
                printf 'P %s\n' "$primary"
                read command
                finish
                """]
            replacement.standardInput = input
            replacement.standardOutput = output
            replacement.standardError = FileHandle.nullDevice
            var owned: [Birth] = [], bytes = Data(), primaryPID: Int32?
            var failure: Error?
            do {
                try replacement.run()
                try? input.fileHandleForReading.close()
                try? output.fileHandleForWriting.close()
                guard let root = Self.birth(replacement.processIdentifier) else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: replacement root birth absent")
                }
                owned.append(root)
                let descriptor = output.fileHandleForReading.fileDescriptor
                let flags = fcntl(descriptor, F_GETFL)
                guard flags >= 0, fcntl(descriptor, F_SETFL, flags | O_NONBLOCK) == 0 else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: replacement ready reader not nonblocking")
                }
                let ready = try await wait {
                    var part = [UInt8](repeating: 0, count: 64)
                    let count = part.withUnsafeMutableBytes { Darwin.read(descriptor, $0.baseAddress, $0.count) }
                    if count < 0 {
                        guard errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR else {
                            throw Invalid.fixture("INSTRUMENT_INVALID: replacement ready read failed")
                        }
                    } else if count > 0 {
                        guard bytes.count + count <= 64 else {
                            throw Invalid.fixture("INSTRUMENT_INVALID: replacement ready receipt exceeds bound")
                        }
                        bytes.append(contentsOf: part.prefix(count))
                    }
                    guard let newline = bytes.firstIndex(of: 10) else { return false }
                    let words = String(decoding: bytes[..<newline], as: UTF8.self).split(separator: " ")
                    guard words.count == 2, words[0] == "P", let pid = Int32(words[1]), pid > 1,
                          let primary = Self.birth(pid), primary.ppid == root.pid,
                          Self.stillOwnedAlive(root) else {
                        throw Invalid.fixture("INSTRUMENT_INVALID: replacement native child birth/parent absent")
                    }
                    primaryPID = pid
                    return true
                }
                guard ready, let primaryPID, let primary = Self.birth(primaryPID),
                      primary.ppid == root.pid, Self.stillOwnedAlive(root) else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: replacement native child was not ready before turn end")
                }
                owned.append(primary)
                // Qualify the exact native cohort BEFORE enqueueing the race.
                // This does not publish any baseline for either chat owner.
                let observed = await RelaunchProcessCensus.observations(of: [root.pid])
                guard let observation = observed[root.pid],
                      RelaunchIdleBaseline.capture(observation) != nil else {
                    throw Invalid.fixture("INSTRUMENT_INVALID: replacement cannot supply a stable sole-primary cohort")
                }
                print("RELAUNCH_PRE_ENTRY_RACE replacement_ready=1 native_primary=1 prior_proxy_alive=\(fixture.process.isRunning)")
                // No await/yield is allowed between the edge and replacement.
                chat.busy = true
                chat.busy = false
                chat.testSeedTransportCapableProcess(replacement, transportDir: "", stdin: input.fileHandleForWriting)
                let row = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first)
                XCTAssertEqual(row.pid, root.pid)
                XCTAssertNil(RelaunchChatInventory.idleBaseline(chatID: row.id))
                let erroneouslyPublished = try await wait(seconds: 2) {
                    RelaunchChatInventory.idleBaseline(chatID: row.id) != nil
                }
                XCTAssertFalse(erroneouslyPublished,
                    "SEMANTIC_RED: an old proxy's queued turn end cannot bless a replacement with no completed turn")
                XCTAssertNil(RelaunchChatInventory.idleBaseline(chatID: row.id))
                XCTAssertTrue(Self.stillOwnedAlive(root)); XCTAssertTrue(Self.stillOwnedAlive(primary))
            } catch { failure = error }
            try? input.fileHandleForWriting.close()
            if replacement.isRunning { replacement.terminate() }
            var drained = try await wait(seconds: 3) {
                !replacement.isRunning && owned.allSatisfy { !Self.stillOwnedAlive($0) }
            }
            if !drained {
                for row in owned.reversed() where Self.stillOwnedAlive(row) { _ = Darwin.kill(row.pid, SIGKILL) }
                drained = try await wait(seconds: 2) {
                    !replacement.isRunning && owned.allSatisfy { !Self.stillOwnedAlive($0) }
                }
            }
            try? output.fileHandleForReading.close()
            guard drained else {
                throw Invalid.fixture("INSTRUMENT_INVALID: independently witnessed replacement did not drain")
            }
            if let failure { throw failure }
        }
    }

}
