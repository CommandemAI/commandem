import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Source-only ownership correction. Preserve Foundation child process groups.
// Grade healthy, wrong-birth and byte controls before resistance cases.
@MainActor
final class SidebarStreamLifecycleReceivingTests: XCTestCase {
    private enum Case: String { case healthy, wrongBirth, byteObservation, ignoreTerm, heldStdout, busyHeldStdout }
    /// The last `wait` that gave up: its deadline, elapsed time and load.
    /// `invalid` appends it, so a failed wait names itself.
    nonisolated(unsafe) private static var lastWaitTimeout = ""
    private static func invalid(_ field: String) -> NSError {
        NSError(domain: "SidebarLifecycleInstrument", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID field=" + field
                    + (lastWaitTimeout.isEmpty ? "" : " last_wait=[" + lastWaitTimeout + "]")])
    }
    private func parent(_ selected: Case) throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_SIDEBAR_LIFECYCLE_CHILD"] == nil else { throw Self.invalid("recursive_parent") }
        let root = URL(fileURLWithPath: "/private/tmp/commandem-sidebar-lifecycle-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        var passed = false, closed = false
        defer {
            let peersClosed: Bool
            do { peersClosed = try Self.closeOwnedPeers(root) }
            catch { peersClosed = false; XCTFail("INSTRUMENT_INVALID owned_peer_cleanup=" + error.localizedDescription) }
            if passed && closed && peersClosed {
                print("SIDEBAR_LIFECYCLE_PASS case=\(selected.rawValue) renderer_group_match=true registered_peers_closed=true closed=true")
                if let raw = try? Self.readData(root.appendingPathComponent("requester-state.json"), maximum: 8192),
                   let text = String(data: raw, encoding: .utf8) { print("SIDEBAR_LIFECYCLE_STATE " + text) }
                if let raw = try? Self.readData(root.appendingPathComponent("qualification.json"), maximum: 8192),
                   let text = String(data: raw, encoding: .utf8) { print("SIDEBAR_LIFECYCLE_QUALIFICATION " + text) }
                if let raw = try? Self.readData(root.appendingPathComponent("byte-control.json"), maximum: 8192),
                   let text = String(data: raw, encoding: .utf8) { print("SIDEBAR_LIFECYCLE_BYTES " + text) }
                if let raw = try? Self.readData(root.appendingPathComponent("parent-cleanup.json"), maximum: 8192),
                   let text = String(data: raw, encoding: .utf8) { print("SIDEBAR_LIFECYCLE_CLEANUP " + text) }
                try? FileManager.default.removeItem(at: root)
            }
            else { print("SIDEBAR_LIFECYCLE_RETAINED case=\(selected.rawValue) root=\(root.path)") }
        }
        for relative in ["home", "home/go", "home/go/bin", "tmp", "support", "providers", "providers/codex", "providers/claude"] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(relative), withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
        let python = root.appendingPathComponent("fake-commandem.py")
        let cli = root.appendingPathComponent("home/go/bin/commandem")
        for file in [python, cli] {
            try Data((Self.pythonPeer + "\n").utf8).write(to: file, options: [.withoutOverwriting])
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: file.path)
        }
        let framework = Bundle(for: XCTestCase.self).bundleURL.path
        guard let developer = SnapshotChildLifetime.developerDirectory(loadedFramework: framework) else { throw Self.invalid("xctest_developer") }
        let role: String
        switch selected {
        case .ignoreTerm: role = "ignore_term"
        case .heldStdout: role = "held_stdout"
        case .busyHeldStdout: role = "busy_held_stdout"
        case .byteObservation: role = "byte_observation"
        case .healthy, .wrongBirth: role = "healthy_term"
        }
        let config: [String: String] = ["case": role, "xctest": developer + "/usr/bin/xctest",
            "bundle": Bundle(for: Self.self).bundleURL.path,
            "selection": String(reflecting: Self.self) + "/testOwnedLifecycleChildEntry"]
        let configURL = root.appendingPathComponent("config.json")
        try JSONSerialization.data(withJSONObject: config, options: [.sortedKeys]).write(to: configURL)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: configURL.path)
        func quote(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let launcher = root.appendingPathComponent("owned-lifecycle-xctest")
        let script = "#!/bin/sh\numask 077\nexec > " + quote(root.appendingPathComponent("child.stdout.log").path)
            + " 2> " + quote(root.appendingPathComponent("child.stderr.log").path)
            + " || exit 94\nulimit -f 4096 || exit 95\nexec /usr/bin/python3 -I " + quote(python.path) + " --launch-child\n"
        try Data(script.utf8).write(to: launcher)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: launcher.path)
        var repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while repository.path != "/", !FileManager.default.fileExists(atPath: repository.appendingPathComponent("scripts/native-qualification/snapshot-child.py").path) { repository.deleteLastPathComponent() }
        guard repository.path != "/" else { throw Self.invalid("owned_watchdog") }
        let env = ["PATH": "/usr/bin:/bin", "LANG": "C", "LC_ALL": "C", "DEVELOPER_DIR": developer,
            "HOME": root.appendingPathComponent("home").path, "CFFIXED_USER_HOME": root.appendingPathComponent("home").path,
            "TMPDIR": root.appendingPathComponent("tmp").path, "COMMANDEM_HOME": root.appendingPathComponent("support").path,
            "POLARIS_HOME": root.appendingPathComponent("support").path, "COMMANDEM_SUPPORT_DIR": root.appendingPathComponent("support").path,
            "POLARIS_SUPPORT_DIR": root.appendingPathComponent("support").path, "CODEX_HOME": root.appendingPathComponent("providers/codex").path,
            "CLAUDE_CONFIG_DIR": root.appendingPathComponent("providers/claude").path, "COMMANDEM_NO_DOTENV": "1",
            "COMMANDEM_SIDEBAR_LIFECYCLE_CHILD": "1", "COMMANDEM_SIDEBAR_LIFECYCLE_CASE": selected.rawValue,
            "COMMANDEM_SIDEBAR_LIFECYCLE_ROOT": root.path]
        let lifetimeURL = root.appendingPathComponent("lifetime.json")
        let result = try SnapshotChildLifetime.run(executable: launcher, environment: env, repository: repository,
            receiptURL: lifetimeURL, timeout: 42, receivingTimeout: 58, cleanupReceivingTimeout: 2)
        if result.receipt.renderer_returncode != 0 || result.watchdogStatus != 0 {
            // Exit 153 is 128+SIGXFSZ. `ulimit -f` is in 512- or 1024-byte
            // blocks, so 128 blocks is 64KiB or 128KiB on every regular file
            // of this process, including the redirected XCTest logs. A full
            // run at load ~35 killed the child in 0.4 s, before it wrote
            // "entry". The busy holder writes to a pipe, which this limit
            // does not cover. 4096 blocks stays a runaway bound (2MiB or 4MiB)
            // and leaves room for loader output.
            for name in ["child.stdout.log", "child.stderr.log"] {
                let url = root.appendingPathComponent(name)
                let data = (try? Data(contentsOf: url)) ?? Data()
                print("SIDEBAR_LIFECYCLE_CHILD_DIAG \(name) bytes=\(data.count) tail=\(String(decoding: data.suffix(600), as: UTF8.self))")
            }
        }
        closed = result.receipt.renderer_reaped && result.receipt.guardian_reaped && result.receipt.owned_group_absent && result.receipt.cleanup_status == "closed"
        XCTAssertTrue(closed); XCTAssertEqual(result.receipt.outcome, "child_exit")
        XCTAssertEqual(result.watchdogStatus, 0); XCTAssertEqual(result.receipt.renderer_returncode, 0)
        let entry = try String(contentsOf: root.appendingPathComponent("entry"), encoding: .utf8)
        let finished = try String(contentsOf: root.appendingPathComponent("finished"), encoding: .utf8)
        XCTAssertEqual(entry, selected.rawValue); XCTAssertEqual(finished, selected.rawValue)
        let launch = try Self.readObject(root.appendingPathComponent("launcher.json"))
        let lifetime = try Self.readObject(lifetimeURL)
        let guardian = try XCTUnwrap(launch["guardian"] as? [String: Any])
        let expectedGroup = try XCTUnwrap(guardian["pid"] as? NSNumber).int32Value
        let actualGroup = try XCTUnwrap(lifetime["renderer_process_group"] as? NSNumber).int32Value
        guard expectedGroup > 0, actualGroup > 0 else { throw Self.invalid("actual_owned_group_receipt") }
        XCTAssertEqual(expectedGroup, actualGroup,
                       "The outer cleanup owns the renderer group; peers retain their native groups")
        passed = closed && result.receipt.outcome == "child_exit" && result.watchdogStatus == 0
            && result.receipt.renderer_returncode == 0 && entry == selected.rawValue && finished == selected.rawValue
            && expectedGroup == actualGroup
    }

    func test01HealthyTermActuallyClosesReadersAndRequester() throws { try parent(.healthy) }
    func test02WrongGuardianBirthRefusesBeforeTermResistance() throws { try parent(.wrongBirth) }
    func test04WatchdogTermIgnoringPeerRequiresActualJoin() throws { try parent(.ignoreTerm) }
    func testWatchdogDefaultsStayProduction() {
        XCTAssertEqual(CommandemStream.defaultStaleThreshold, 20)
        XCTAssertEqual(CommandemStream.defaultWatchdogPollNanoseconds, 5_000_000_000)
    }
    func test05ExitedLeaderWithHeldStdoutRequiresActualJoin() throws { try parent(.heldStdout) }
    func test06ExitedLeaderWithContinuouslyWritingStdoutRequiresBoundedReaderRetirement() throws { try parent(.busyHeldStdout) }

    func test03OffMainByteReceiptPrecedesMainActorProcessing() throws { try parent(.byteObservation) }

    private static func readData(_ file: URL, maximum: Int = 65536) throws -> Data {
        let fd = Darwin.open(file.path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
        guard fd >= 0 else { throw invalid("private_receipt_open") }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        var info = stat()
        guard fstat(fd, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG), info.st_uid == geteuid(),
              info.st_mode & mode_t(0o7777) == 0o600, info.st_nlink == 1, info.st_size >= 0, info.st_size <= maximum else { throw invalid("private_receipt_identity") }
        let raw = try handle.read(upToCount: maximum + 1) ?? Data(); try handle.close()
        guard raw.count <= maximum else { throw invalid("private_receipt_bound") }; return raw
    }
    private static func readObject(_ file: URL) throws -> [String: Any] {
        guard let value = try JSONSerialization.jsonObject(with: readData(file)) as? [String: Any] else { throw invalid("object_receipt") }; return value
    }
    private static func admitChild() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["COMMANDEM_SIDEBAR_LIFECYCLE_ROOT"], path.hasPrefix("/private/tmp/commandem-sidebar-lifecycle-") else { throw invalid("private_root") }
        func physical(_ path: String) -> String? { guard let p = realpath(path, nil) else { return nil }; defer { free(p) }; return String(cString: p) }
        for relative in ["", "home", "tmp", "support", "home/go", "home/go/bin"] {
            let name = relative.isEmpty ? path : path + "/" + relative; var info = stat()
            guard physical(name) == name, lstat(name, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                  info.st_uid == geteuid(), info.st_mode & mode_t(0o7777) == 0o700 else { throw invalid("private_directory") }
        }
        let home = path + "/home", actual = NSHomeDirectory(), alias = String(home.dropFirst("/private".count))
        var expectedInfo = stat(), actualInfo = stat()
        guard (actual == home || actual == alias), physical(actual) == home,
              lstat(home, &expectedInfo) == 0, lstat(actual, &actualInfo) == 0,
              expectedInfo.st_dev == actualInfo.st_dev, expectedInfo.st_ino == actualInfo.st_ino,
              env["HOME"] == home, env["CFFIXED_USER_HOME"] == home,
              ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"].allSatisfy({ env[$0] == path + "/support" }),
              env["TMPDIR"] == path + "/tmp", env["PATH"] == "/usr/bin:/bin" else { throw invalid("foundation_environment_binding") }
        return URL(fileURLWithPath: path)
    }
    private static func expectedPeer(_ record: [String: Any]) throws -> RelaunchProcessCensus.SignalIdentity {
        let peer = try XCTUnwrap(record["peer_after"] as? [String: Any])
        let pid = try XCTUnwrap(peer["pid"] as? NSNumber).int32Value
        let uid = try XCTUnwrap(peer["uid"] as? NSNumber).uint32Value
        let sec = try XCTUnwrap(peer["birth_sec"] as? NSNumber).int64Value
        let usec = try XCTUnwrap(peer["birth_usec"] as? NSNumber).int64Value
        guard pid > 1, uid == geteuid(), sec > 0, (0..<1_000_000).contains(usec) else { throw invalid("registered_identity") }
        return .init(process: .init(pid: pid, ppid: 0, startSeconds: sec, startMicroseconds: usec, state: 1), uid: uid)
    }
    private static func admissions(_ root: URL) throws -> [String] {
        let files = try FileManager.default.contentsOfDirectory(atPath: root.path)
        guard files.count <= 40 else { throw invalid("fixture_file_bound") }
        return files.filter { $0.hasPrefix("group-admission.") && $0.hasSuffix(".json") }.sorted()
    }
    /// The actual Foundation owner independently checks kernel birth and UID
    /// before the fake installs any TERM handler. No group is changed.
    private static func permitOwnedPeers(_ root: URL) throws {
        for name in try admissions(root) {
            let record = try readObject(root.appendingPathComponent(name))
            let expected = try expectedPeer(record)
            let target = root.appendingPathComponent("arm-permit.\(expected.process.pid).json")
            if FileManager.default.fileExists(atPath: target.path) { continue }
            guard let actual = RelaunchProcessCensus.signalIdentity(expected.process.pid),
                  expected.matches(actual, expectedUID: geteuid()) else { throw invalid("prearm_native_identity_unknown_or_mismatch") }
            let parent = try XCTUnwrap(record["parent"] as? [String: Any])
            let recordedParent = try XCTUnwrap(parent["pid"] as? NSNumber).int32Value
            // Direct peer's recorded parent is this XCTest. A holder may be
            // a child of an already independently admitted peer, never a guess.
            let knownParent = recordedParent == ProcessInfo.processInfo.processIdentifier
                || FileManager.default.fileExists(atPath: root.appendingPathComponent("arm-permit.\(recordedParent).json").path)
            guard actual.process.ppid == recordedParent, knownParent else { throw invalid("prearm_native_parent_mismatch") }
            let peer = try XCTUnwrap(record["peer_after"] as? [String: Any])
            let permit: [String: Any] = ["peer": peer, "native_parent_checked": true]
            // The peer reads as soon as the final name appears. Publish only
            // after the complete receipt has its required private mode.
            let staged = root.appendingPathComponent(".permit-" + UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: staged) }
            try JSONSerialization.data(withJSONObject: permit, options: [.sortedKeys])
                .write(to: staged, options: [.withoutOverwriting])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: staged.path)
            guard renamex_np(staged.path, target.path, UInt32(RENAME_EXCL)) == 0 else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
        }
    }
    /// Runs from the ordinary parent after its owned XCTest worker has exited,
    /// including assertion/throw failure. Only pre-registered exact identities
    /// can be signalled. No killpg, descendant scan or guessed PID is used.
    private static func closeOwnedPeers(_ root: URL) throws -> Bool {
        var facts: [[String: Any]] = []
        var allClosed = true
        for name in try admissions(root) {
            let expected = try expectedPeer(readObject(root.appendingPathComponent(name)))
            let pid = expected.process.pid
            var signalRequested = false, failure: String?
            if let actual = RelaunchProcessCensus.signalIdentity(pid) {
                if actual.uid != expected.uid || !actual.process.sameProcess(as: expected.process) {
                    failure = "identity_mismatch_no_signal"
                } else if actual.process.live {
                    if expected.matches(actual, expectedUID: geteuid()) {
                        if Darwin.kill(pid, SIGKILL) == 0 { signalRequested = true }
                        else { failure = "signal_failed_errno_\(errno)" }
                    } else { failure = "identity_unknown_no_signal" }
                }
            } else if Darwin.kill(pid, 0) == 0 || errno != ESRCH { failure = "identity_unknown_no_signal" }
            var absentOrZombie = false
            let end = ProcessInfo.processInfo.systemUptime + 3
            repeat {
                if let actual = RelaunchProcessCensus.signalIdentity(pid) {
                    if actual.uid != expected.uid || !actual.process.sameProcess(as: expected.process) {
                        failure = "identity_changed_no_further_signal"; break
                    }
                    if !actual.process.live { absentOrZombie = true; break }
                } else if Darwin.kill(pid, 0) != 0 && errno == ESRCH { absentOrZombie = true; break }
                if failure != nil { break }
                usleep(20_000)
            } while ProcessInfo.processInfo.systemUptime < end
            if !absentOrZombie || failure != nil { allClosed = false }
            facts.append(["pid": pid, "birth_sec": expected.process.startSeconds,
                          "birth_usec": expected.process.startMicroseconds,
                          "signal_requested": signalRequested, "absent_or_zombie": absentOrZombie,
                          "failure": failure ?? (absentOrZombie ? "none" : "exit_observation_deadline")])
        }
        let cleanup: [String: Any] = ["all_registered_peers_closed": allClosed, "peers": facts]
        let raw = try JSONSerialization.data(withJSONObject: cleanup, options: [.sortedKeys])
        let file = root.appendingPathComponent("parent-cleanup.json")
        try raw.write(to: file, options: [.atomic]); try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        if !allClosed { XCTFail("INSTRUMENT_INVALID registered_peer_cleanup_unresolved") }
        return allClosed
    }

    private static func events(_ root: URL) throws -> [[String: Any]] {
        let names = try FileManager.default.contentsOfDirectory(atPath: root.path)
        guard names.count <= 40 else { throw invalid("fixture_file_bound") }
        var result: [[String: Any]] = []
        for name in names where name.hasPrefix("peer.") || name.hasPrefix("holder.") {
            let raw = try readData(root.appendingPathComponent(name))
            for line in raw.split(separator: 10) {
                if let value = try? JSONSerialization.jsonObject(with: Data(line)) as? [String: Any] { result.append(value) }
            }
        }
        guard result.count <= 96 else { throw invalid("event_bound") }; return result
    }
    private static func wait(seconds: Double, _ predicate: @MainActor () throws -> Bool) async throws -> Bool {
        let begin = ProcessInfo.processInfo.systemUptime
        let end = begin + seconds
        while ProcessInfo.processInfo.systemUptime < end {
            if try predicate() { return true }; try await Task.sleep(nanoseconds: 50_000_000)
        }
        if try predicate() { return true }
        lastWaitTimeout = FlakeDiagnostics.timeout("lifecycle wait", elapsed: ProcessInfo.processInfo.systemUptime - begin, deadline: seconds)
        return false
    }
    @MainActor private final class Completion { var returned = false }
    private static func joined(_ original: Task<Void, Never>, seconds: Double) async throws -> Bool {
        let observation = Completion()
        let waiter = Task { await original.value; observation.returned = true }
        defer { waiter.cancel() } // A cancelled observer is not claimed joined.
        return try await wait(seconds: seconds) { observation.returned }
    }
    private static func record(_ root: URL, case selected: Case, progress: StreamAttemptProgress, joined: Bool) throws {
        let value: [String: Any] = ["case": selected.rawValue, "requester_value_returned": joined,
            "stop_requested": progress.stopRequested, "watchdog_term_requested": progress.watchdogTermRequested,
            "process_exited": progress.processExited, "exit_code": progress.exitCode.map(Int.init) as Any,
            "stdout_eof": progress.stdoutEOF, "stderr_eof": progress.stderrEOF,
            "stdout_reader_returned": progress.stdoutReaderReturned, "stderr_reader_returned": progress.stderrReaderReturned,
            "read_task_await_finished": progress.readTaskAwaitFinished, "run_once_finished": progress.runOnceFinished,
            "requester_body_finished": progress.requesterReturned, "decoded_snapshots": progress.decodedSnapshots]
        // Normalize optional code before encoding; no path/payload/stderr enters.
        var safe = value
        if let code = progress.exitCode { safe["exit_code"] = Int(code) } else { safe["exit_code"] = NSNull() }
        let raw = try JSONSerialization.data(withJSONObject: safe, options: [.sortedKeys])
        guard raw.count <= 8192 else { throw invalid("state_receipt_bound") }
        let target = root.appendingPathComponent("requester-state.json")
        try raw.write(to: target, options: [.atomic]); try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
    }

    private static func qualification(_ root: URL, _ facts: [String: Any]) throws {
        let raw = try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys])
        guard raw.count <= 8192 else { throw invalid("qualification_receipt_bound") }
        let file = root.appendingPathComponent("qualification.json")
        try raw.write(to: file, options: [.atomic])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
    }

    func testOwnedLifecycleChildEntry() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let arm = env["COMMANDEM_SIDEBAR_LIFECYCLE_CHILD"] else { throw XCTSkip("owned lifecycle child entry; five mandatory parents invoke it") }
        guard arm == "1", let raw = env["COMMANDEM_SIDEBAR_LIFECYCLE_CASE"], let selected = Case(rawValue: raw) else { throw Self.invalid("explicit_arm") }
        let root = try Self.admitChild()
        try Data(raw.utf8).write(to: root.appendingPathComponent("entry"), options: [.withoutOverwriting])
        if selected == .wrongBirth {
            let file = root.appendingPathComponent("launcher.json"); var launch = try Self.readObject(file)
            var guardian = try XCTUnwrap(launch["guardian"] as? [String: Any]); let birth = try XCTUnwrap(guardian["birth_sec"] as? NSNumber)
            guardian["birth_sec"] = birth.uint64Value + 1; launch["guardian"] = guardian
            try JSONSerialization.data(withJSONObject: launch, options: [.sortedKeys]).write(to: file, options: [.atomic])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        }
        let suite = "sidebar-lifecycle-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        WebServerPrefs.setKeepAvailable(false, defaults: defaults)
        _ = WebServerSupervisor.shared.restoreIfEnabled(commandemPath: nil, boundURL: "", defaults: defaults)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false)
        let diagnosticsURL = root.appendingPathComponent("support/render_storms.log")
        // The TERM-ignoring case exercises the real silence watchdog; a 3 s
        // threshold polled every 0.5 s reaches it without the production
        // 20 s wait (testWatchdogDefaultsStayProduction pins the defaults).
        let fastWatchdog = selected == .ignoreTerm
        let stream = CommandemStream(model: model, diagnosticsSink: { line in RenderWatch.persistForTesting(line, to: diagnosticsURL) },
            staleThreshold: fastWatchdog ? 3 : CommandemStream.defaultStaleThreshold,
            watchdogPollNanoseconds: fastWatchdog ? 500_000_000 : CommandemStream.defaultWatchdogPollNanoseconds)
        defer { stream.stop(); TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let expectedCLI = root.appendingPathComponent("home/go/bin/commandem")
        guard let resolved = CommandemExec.commandemBinaryPath(), let expectedPath = realpath(expectedCLI.path, nil) else { throw Self.invalid("private_cli_resolver") }
        defer { free(expectedPath) }; guard let actualPath = realpath(resolved, nil) else { throw Self.invalid("private_cli_identity") }; defer { free(actualPath) }
        guard String(cString: expectedPath) == String(cString: actualPath) else { throw Self.invalid("private_cli_identity") }
        // The busy case must be won by the bounded retirement alone. With the
        // quiet-pipe exit left on, a writer descheduled for one poll (any CPU
        // load) lets the reader leave early and the case proves nothing; with
        // it off, only the grace can end the reader, whatever the writer's
        // speed. The quiet exit stays covered by the held-stdout case.
        let quietExit = StreamAttemptTransport.retiresOnQuietPipeAfterExit
        if selected == .busyHeldStdout { StreamAttemptTransport.retiresOnQuietPipeAfterExit = false }
        defer { StreamAttemptTransport.retiresOnQuietPipeAfterExit = quietExit }
        stream.start()
        let original = try XCTUnwrap(stream.requesterCompletion)
        if selected == .wrongBirth {
            let refused = try await Self.wait(seconds: 3) { stream.attemptDiagnostics?.snapshot().processExited == true }
            guard refused, let attempt = stream.attemptDiagnostics else { throw Self.invalid("wrong_birth_peer_result") }
            let recorded = try Self.events(root)
            XCTAssertFalse(recorded.contains { $0["event"] as? String == "term_armed" })
            XCTAssertEqual(attempt.snapshot().exitCode, 2)
            let refusedFiles = try FileManager.default.contentsOfDirectory(atPath: root.path).filter { $0.hasPrefix("ownership-refused.") }
            XCTAssertEqual(refusedFiles.count, 1)
            let refusal = try Self.readObject(root.appendingPathComponent(try XCTUnwrap(refusedFiles.first)))
            XCTAssertEqual(refusal["reason"] as? String, "owned_parent_or_guardian_identity_mismatch")
            XCTAssertEqual(refusal["guardian_birth_matches"] as? Bool, false)
            XCTAssertEqual(refusal["parent_birth_matches"] as? Bool, true)
            XCTAssertEqual(refusal["group_change_attempted"] as? Bool, false)
            XCTAssertEqual(refusal["group_change_performed"] as? Bool, false)
            XCTAssertEqual(refusal["armed"] as? Bool, false)
            XCTAssertEqual(refusal["watchdog_birth_matches"] as? Bool, true)
            XCTAssertEqual(refusal["same_owned_uid"] as? Bool, true)
            XCTAssertEqual(refusal["same_owned_session"] as? Bool, true)
            let admittedFiles = try FileManager.default.contentsOfDirectory(atPath: root.path).filter { $0.hasPrefix("group-admission.") }
            XCTAssertTrue(admittedFiles.isEmpty, "Wrong birth must refuse before parent permit or handler arming")
            try Self.qualification(root, ["case": selected.rawValue,
                "reason": refusal["reason"] ?? NSNull(),
                "group_change_attempted": refusal["group_change_attempted"] ?? NSNull(),
                "group_change_performed": refusal["group_change_performed"] ?? NSNull(),
                "armed": refusal["armed"] ?? NSNull(),
                "guardian_birth_matches": refusal["guardian_birth_matches"] ?? NSNull(),
                "parent_birth_matches": refusal["parent_birth_matches"] ?? NSNull(),
                "watchdog_birth_matches": refusal["watchdog_birth_matches"] ?? NSNull(),
                "same_owned_uid": refusal["same_owned_uid"] ?? NSNull(),
                "same_owned_session": refusal["same_owned_session"] ?? NSNull(),
                "group_admission_count": admittedFiles.count,
                "actual_term_armed": recorded.contains { $0["event"] as? String == "term_armed" }])
            stream.stop(); let returned = try await Self.joined(original, seconds: 5)
            try Self.record(root, case: selected, progress: attempt.snapshot(), joined: returned)
            XCTAssertTrue(returned)
        } else {
            let ready = try await Self.wait(seconds: 3) {
                try Self.permitOwnedPeers(root)
                let records = try Self.events(root)
                return model.projects.map(\.name) == ["lifecycle-attention", "lifecycle-active", "lifecycle-idle"]
                    && stream.attemptDiagnostics?.snapshot().decodedSnapshots == 1
                    && records.contains { $0["event"] as? String == "term_armed" }
            }
            guard ready, let attempt = stream.attemptDiagnostics else { throw Self.invalid("owned_peer_delivery_or_group") }
            let admittedFiles = try FileManager.default.contentsOfDirectory(atPath: root.path).filter { $0.hasPrefix("group-admission.") }
            guard !admittedFiles.isEmpty else { throw Self.invalid("kernel_group_admission_missing") }
            for name in admittedFiles {
                let admitted = try Self.readObject(root.appendingPathComponent(name))
                XCTAssertEqual(admitted["identity_validated_before_arm"] as? Bool, true)
                XCTAssertEqual(admitted["native_group_preserved"] as? Bool, true)
                XCTAssertEqual(admitted["armed_before_admission"] as? Bool, false)
                let peer = try XCTUnwrap(admitted["peer_after"] as? [String: Any])
                let before = try XCTUnwrap(admitted["peer_before"] as? [String: Any])
                XCTAssertEqual((peer["pgid"] as? NSNumber)?.int32Value, (before["pgid"] as? NSNumber)?.int32Value)
                XCTAssertEqual(admitted["group_change_attempted"] as? Bool, false)
                XCTAssertEqual(admitted["group_change_performed"] as? Bool, false)
            }
            if selected == .healthy || selected == .byteObservation {
                XCTAssertEqual(admittedFiles.count, 1)
                let admitted = try Self.readObject(root.appendingPathComponent(try XCTUnwrap(admittedFiles.first)))
                let admittedAt = try XCTUnwrap(admitted["monotonic_ns"] as? NSNumber).uint64Value
                let armedEvents = try Self.events(root).filter { $0["event"] as? String == "term_armed" }
                XCTAssertEqual(armedEvents.count, 1)
                let armed = try XCTUnwrap(armedEvents.first)
                let armedAt = try XCTUnwrap(armed["monotonic_ns"] as? NSNumber).uint64Value
                XCTAssertGreaterThan(armedAt, admittedAt, "Actual handler arming must follow native identity admission and parent permit")
            }
            var exitObservedAtMS: Int64 = 0
            var exitObserved = ProcessInfo.processInfo.systemUptime
            if selected == .heldStdout || selected == .busyHeldStdout {
                let ended = try await Self.wait(seconds: 3) { try Self.permitOwnedPeers(root); return attempt.snapshot().processExited && attempt.snapshot().exitCode == 7 }
                guard ended, (try Self.events(root)).contains(where: { $0["event"] as? String == "leader_exiting" && $0["holder_ready"] as? Bool == true }) else { throw Self.invalid("actual_leader_exit_and_holder") }
                exitObserved = ProcessInfo.processInfo.systemUptime
            }
            if selected == .busyHeldStdout {
                guard (try Self.events(root)).contains(where: { $0["event"] as? String == "busy_writer_started" }) else {
                    throw Self.invalid("actual_busy_holder_not_started")
                }
                let before = attempt.snapshot()
                let bytesObserved = try await Self.wait(seconds: 2) { attempt.snapshot().stdoutBytes >= before.stdoutBytes + 16_384 }
                guard bytesObserved else { throw Self.invalid("actual_busy_holder_bytes_not_received") }
                // Existing API: no new production symbol can make this RED.
                // Natural leader exit must retire even a continuously readable
                // inherited pipe. A silent-only timeout control misses this.
                let readersReturned = try await Self.wait(seconds: 5) {
                    let value = attempt.snapshot()
                    return value.stdoutReaderReturned && value.stderrReaderReturned && value.readTaskAwaitFinished
                }
                let progress = attempt.snapshot()
                let retiredAfter = ProcessInfo.processInfo.systemUptime - exitObserved
                // The writer never pauses (see the fixture), so a reader that
                // returns well before the 3 s grace left through the quiet
                // pipe path, not the bounded retirement this case covers.
                // This is a lower bound on elapsed time, which load can only
                // lengthen. The previous check (last byte at least 100 ms old
                // when this line runs) measured how late the 50 ms poll above
                // woke on a loaded machine, because the reader has by then
                // already retired and stopped receiving.
                if readersReturned, retiredAfter < 2.0 {
                    throw Self.invalid("busy_writer_gap_reader_retired_early")
                }
                XCTAssertTrue(readersReturned, "BUSY_INHERITED_WRITER_NOT_RETIRED")
                XCTAssertFalse(progress.stdoutEOF, "Reader retirement is not pipe EOF")
                XCTAssertEqual(progress.decodedSnapshots, 1)
                XCTAssertEqual(model.projects.map(\.name), ["lifecycle-attention", "lifecycle-active", "lifecycle-idle"])
                try Self.qualification(root, ["case": selected.rawValue,
                    "actual_leader_exit7": progress.processExited && progress.exitCode == 7,
                    "actual_busy_writer_bytes_received": bytesObserved,
                    "bytes_before": before.stdoutBytes, "bytes_after": progress.stdoutBytes,
                    "stdout_eof": progress.stdoutEOF, "reader_tasks_returned": readersReturned])
                stream.stop()
                let returned = try await Self.joined(original, seconds: 5)
                try Self.record(root, case: selected, progress: attempt.snapshot(), joined: returned)
                XCTAssertTrue(returned, "BUSY_WRITER_REQUESTER_NOT_JOINED")
                try Data(raw.utf8).write(to: root.appendingPathComponent("finished"), options: [.withoutOverwriting])
                return
            }
            if selected == .byteObservation {
                let awaiting = try await Self.wait(seconds: 2) { try Self.events(root).contains { $0["event"] as? String == "awaiting_byte_trigger" } }
                guard awaiting else { throw Self.invalid("owned_byte_trigger_not_delivered") }
                let trigger = root.appendingPathComponent("byte-trigger")
                let fd = Darwin.open(trigger.path, O_WRONLY | O_NONBLOCK | O_NOFOLLOW | O_CLOEXEC)
                guard fd >= 0 else { throw Self.invalid("owned_trigger_open") }
                var info = stat()
                guard fstat(fd, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFIFO),
                      info.st_uid == geteuid(), info.st_mode & mode_t(0o7777) == 0o600 else {
                    Darwin.close(fd); throw Self.invalid("owned_trigger_identity")
                }
                let before = attempt.snapshot()
                var byte: UInt8 = 82
                let wrote = Darwin.write(fd, &byte, 1); Darwin.close(fd)
                guard wrote == 1 else { throw Self.invalid("owned_byte_trigger_short_write") }
                // Intentionally hold only this fresh worker's MainActor. The
                // detached reader's actual byte witness remains independently
                // sampled. Producer write receipt alone cannot satisfy this.
                guard Darwin.usleep(800_000) == 0 else { throw Self.invalid("main_actor_hold_interrupted") }
                let held = attempt.snapshot()
                XCTAssertGreaterThan(held.stdoutBytes, before.stdoutBytes, "Actual off-main byte receipt was not observed")
                XCTAssertGreaterThan(held.parsedLines, before.parsedLines)
                XCTAssertEqual(held.processedLines, before.processedLines, "The controlled MainActor hold did not discriminate processing")
                XCTAssertLessThanOrEqual(held.lastByteAgeMS ?? Int64.max,
                    held.elapsedMS - before.elapsedMS + 1,
                    "byte age must fall within this same-process measured hold interval; one millisecond covers truncation")
                let processed = try await Self.wait(seconds: 1) { attempt.snapshot().processedLines > before.processedLines }
                XCTAssertTrue(processed, "MainActor processing must resume after the held interval")
                let records = try Self.events(root)
                guard records.contains(where: { $0["event"] as? String == "byte_control_line_written" }) else { throw Self.invalid("actual_byte_write_missing") }
                let facts: [String: Any] = ["stdout_bytes_before": before.stdoutBytes,
                    "stdout_bytes_while_held": held.stdoutBytes, "parsed_before": before.parsedLines,
                    "parsed_while_held": held.parsedLines, "processed_before": before.processedLines,
                    "processed_while_held": held.processedLines, "processing_resumed": processed]
                let file = root.appendingPathComponent("byte-control.json")
                try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]).write(to: file)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            }
            if selected == .ignoreTerm {
                let fired = try await Self.wait(seconds: 10) { attempt.snapshot().watchdogTermRequested }
                guard fired else { throw Self.invalid("watchdog_delivery_unconvicted") }
                let delivered = try await Self.wait(seconds: 1) {
                    try Self.events(root).contains { $0["event"] as? String == "term_received" && $0["survives"] as? Bool == true }
                }
                guard delivered else { throw Self.invalid("actual_term_delivery_missing") }
            }
            if selected == .heldStdout {
                let retired = try await Self.wait(seconds: 5) {
                    let value = attempt.snapshot()
                    return value.processExited && value.stdoutReaderReturned && value.stderrReaderReturned && value.readTaskAwaitFinished
                }
                let value = attempt.snapshot()
                XCTAssertTrue(retired, "EXITED_LEADER_READER_NOT_RETIRED")
                XCTAssertEqual(value.exitCode, 7)
                XCTAssertFalse(value.stdoutEOF, "Retirement of an inherited writer is not EOF")
                XCTAssertFalse(value.watchdogTermRequested, "Actual leader exit should retire without waiting for the silence watchdog")
                try Self.qualification(root, ["case": selected.rawValue,
                    "actual_leader_exit7": value.processExited && value.exitCode == 7,
                    "reader_tasks_returned": retired, "stdout_eof": value.stdoutEOF,
                    "watchdog_term_requested": value.watchdogTermRequested])
            }
            stream.stop()
            let returned = try await Self.joined(original, seconds: 5)
            if returned {
                _ = try await Self.wait(seconds: 1) { let value = attempt.snapshot(); return value.processExited && value.stdoutReaderReturned && value.stderrReaderReturned }
            }
            let progress = attempt.snapshot()
            try Self.record(root, case: selected, progress: progress, joined: returned)
            if selected == .healthy || selected == .byteObservation {
                let actualEvents = try Self.events(root)
                guard actualEvents.contains(where: { $0["event"] as? String == "term_received" && $0["survives"] as? Bool == false }) else {
                    throw Self.invalid("actual_TERM_delivery_missing_native_group")
                }
                let admission = try Self.readObject(root.appendingPathComponent(try XCTUnwrap(admittedFiles.first)))
                try Self.qualification(root, ["case": selected.rawValue,
                    "identity_validated_before_arm": admission["identity_validated_before_arm"] ?? NSNull(),
                    "native_group_preserved": admission["native_group_preserved"] ?? NSNull(),
                    "group_change_attempted": admission["group_change_attempted"] ?? NSNull(),
                    "group_change_performed": admission["group_change_performed"] ?? NSNull(),
                    "armed_before_admission": admission["armed_before_admission"] ?? NSNull(),
                    "actual_TERM_received": actualEvents.contains { $0["event"] as? String == "term_received" && $0["survives"] as? Bool == false },
                    "actual_exit_after_TERM": actualEvents.contains { $0["event"] as? String == "exit_after_term" },
                    "actual_child_exit0": progress.processExited && progress.exitCode == 0,
                    "requester_value_returned": returned])
            }
            XCTAssertTrue(returned, "REQUESTER_NOT_JOINED: TERM/cancel/disconnected is not completion")
            XCTAssertTrue(progress.processExited)
            // An inherited writer may still be open when our reader is
            // deliberately cancelled. Completion must not fabricate EOF.
            if selected == .heldStdout { XCTAssertFalse(progress.stdoutEOF) }
            else { XCTAssertTrue(progress.stdoutEOF) }
            if selected == .ignoreTerm {
                XCTAssertTrue(progress.signalled, "TERM-resistant owned direct child must actually exit by signal")
                XCTAssertEqual(progress.exitCode, SIGKILL, "The finite KILL escalation must be observed, not just requested")
            }
            XCTAssertTrue(progress.stderrEOF)
            XCTAssertTrue(progress.stdoutReaderReturned); XCTAssertTrue(progress.stderrReaderReturned)
            XCTAssertTrue(progress.readTaskAwaitFinished); XCTAssertTrue(progress.runOnceFinished)
            if selected == .healthy || selected == .byteObservation {
                XCTAssertEqual(progress.exitCode, 0)
                let actualEvents = try Self.events(root)
                XCTAssertTrue(actualEvents.contains { $0["event"] as? String == "term_received" && $0["survives"] as? Bool == false })
                XCTAssertTrue(actualEvents.contains { $0["event"] as? String == "exit_after_term" })
            }
        }
        try Data(raw.utf8).write(to: root.appendingPathComponent("finished"), options: [.withoutOverwriting])
    }

    private static let pythonPeer = #"""
#!/usr/bin/python3 -I
"""UNRUN private macOS fixture draft; see PLAN.md before any admission."""

import ctypes
import json
import os
from pathlib import Path
import select
import signal
import stat
import sys
import time


class Invalid(Exception):
    pass


class BSDInfo(ctypes.Structure):
    # macOS SDK sys/proc_info.h: struct proc_bsdinfo (MAXCOMLEN=16).
    _fields_ = [(name, ctypes.c_uint32) for name in (
        "flags", "status", "xstatus", "pid", "ppid", "uid", "gid", "ruid",
        "rgid", "svuid", "svgid", "reserved")]
    _fields_ += [("comm", ctypes.c_char * 16), ("name", ctypes.c_char * 32)]
    _fields_ += [(name, ctypes.c_uint32) for name in
                ("nfiles", "pgid", "pjobc", "tdev", "tpgid")]
    _fields_ += [("nice", ctypes.c_int32), ("start_sec", ctypes.c_uint64),
                ("start_usec", ctypes.c_uint64)]


def identity(pid):
    if sys.platform != "darwin" or ctypes.sizeof(BSDInfo) != 136 or pid <= 0:
        raise Invalid("kernel_identity_configuration")
    library = ctypes.CDLL("/usr/lib/libproc.dylib", use_errno=True)
    library.proc_pidinfo.argtypes = [ctypes.c_int, ctypes.c_int, ctypes.c_uint64,
                                    ctypes.c_void_p, ctypes.c_int]
    library.proc_pidinfo.restype = ctypes.c_int
    info = BSDInfo()
    count = library.proc_pidinfo(pid, 3, 0, ctypes.byref(info), ctypes.sizeof(info))
    if count != ctypes.sizeof(info) or info.pid != pid or info.uid != os.geteuid() or not info.start_sec:
        raise Invalid("kernel_identity_unavailable")
    if info.pgid != os.getpgid(pid):
        raise Invalid("kernel_group_disagrees")
    return {"pid": pid, "ppid": info.ppid, "pgid": info.pgid,
            "sid": os.getsid(pid), "uid": info.uid,
            "birth_sec": info.start_sec, "birth_usec": info.start_usec}


def same_process(left, right):
    return all(left[key] == right[key] for key in ("pid", "uid", "birth_sec", "birth_usec"))


def private_directory(path):
    value = os.lstat(path)
    if (not stat.S_ISDIR(value.st_mode) or value.st_uid != os.geteuid()
            or stat.S_IMODE(value.st_mode) != 0o700 or os.path.realpath(path) != str(path)):
        raise Invalid("private_directory_identity")


def read_private(path, maximum=8192):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC)
    try:
        value = os.fstat(fd)
        if (not stat.S_ISREG(value.st_mode) or value.st_uid != os.geteuid()
                or stat.S_IMODE(value.st_mode) != 0o600 or value.st_nlink != 1
                or not 0 < value.st_size <= maximum):
            raise Invalid("private_receipt_identity")
        raw = os.read(fd, maximum + 1)
        if len(raw) != value.st_size or len(raw) > maximum:
            raise Invalid("private_receipt_bound")
        return json.loads(raw)
    finally:
        os.close(fd)


def write_exclusive(path, value):
    raw = json.dumps(value, sort_keys=True).encode() + b"\n"
    if len(raw) > 4096:
        raise Invalid("receipt_bound")
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
    try:
        if os.write(fd, raw) != len(raw):
            raise Invalid("receipt_short_write")
        os.fsync(fd)
    finally:
        os.close(fd)


class Journal:
    def __init__(self, root, role):
        self.fd = os.open(root / (role + "." + str(os.getpid()) + ".jsonl"),
                          os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
        self.sequence = 0

    def event(self, name, **fields):
        if self.sequence >= 32:
            os._exit(96)
        value = {"seq": self.sequence, "event": name, "monotonic_ns": time.monotonic_ns(), **fields}
        raw = json.dumps(value, sort_keys=True).encode() + b"\n"
        if len(raw) > 2048 or os.write(self.fd, raw) != len(raw):
            os._exit(97)
        os.fsync(self.fd)
        self.sequence += 1


def admit():
    os.umask(0o077)
    raw = os.environ.get("COMMANDEM_SIDEBAR_LIFECYCLE_ROOT", "")
    if not raw.startswith("/private/tmp/commandem-sidebar-lifecycle-"):
        raise Invalid("private_root_prefix")
    root = Path(raw)
    for relative in ("", "home", "tmp", "support"):
        private_directory(root / relative)
    expected = {"HOME": str(root / "home"), "CFFIXED_USER_HOME": str(root / "home"),
                "TMPDIR": str(root / "tmp"), "COMMANDEM_HOME": str(root / "support"),
                "COMMANDEM_SUPPORT_DIR": str(root / "support"), "PATH": "/usr/bin:/bin"}
    if any(os.environ.get(key) != value for key, value in expected.items()):
        raise Invalid("private_environment_binding")
    config = read_private(root / "config.json")
    if set(config) != {"case", "xctest", "bundle", "selection"}:
        raise Invalid("configuration_keys")
    if config["case"] not in ("healthy_term", "ignore_term", "held_stdout", "busy_held_stdout", "byte_observation"):
        raise Invalid("configuration_case")
    if config["selection"] != "CommandemMenuBarTests.SidebarStreamLifecycleReceivingTests/testOwnedLifecycleChildEntry":
        raise Invalid("configuration_selection")
    return root, config


def launch_child(root, config):
    renderer = identity(os.getpid())
    watchdog = identity(os.getppid())
    guardian = identity(os.getpgrp())
    if not (guardian["pid"] != renderer["pid"] and guardian["pgid"] == guardian["pid"]
            and guardian["ppid"] == watchdog["pid"] and renderer["ppid"] == watchdog["pid"]
            and renderer["pgid"] == guardian["pid"]
            and renderer["sid"] == guardian["sid"] == watchdog["sid"]):
        raise Invalid("existing_guardian_group_not_delivered")
    write_exclusive(root / "launcher.json", {"renderer": renderer, "guardian": guardian, "watchdog": watchdog})
    # No new session/group: exec retains the existing watchdog's group and PID.
    os.execv(config["xctest"], [config["xctest"], "-XCTest", config["selection"], config["bundle"]])


def adopt(root, expected_parent=None):
    launch = read_private(root / "launcher.json")
    current = identity(os.getpid())
    parent = identity(os.getppid())
    guardian = identity(launch["guardian"]["pid"])
    watchdog = identity(launch["watchdog"]["pid"])
    expected_parent = launch["renderer"] if expected_parent is None else expected_parent

    def refuse(reason, **facts):
        write_exclusive(root / ("ownership-refused." + str(os.getpid()) + ".json"),
                        {"reason": reason, "armed": False,
                         "group_change_attempted": False, "group_change_performed": False,
                         "guardian_birth_matches": same_process(guardian, launch["guardian"]),
                         "parent_birth_matches": same_process(parent, expected_parent),
                         "watchdog_birth_matches": same_process(watchdog, launch["watchdog"]),
                         "same_owned_uid": current["uid"] == parent["uid"] == guardian["uid"] == watchdog["uid"] == os.geteuid(),
                         "same_owned_session": current["sid"] == parent["sid"] == guardian["sid"] == watchdog["sid"] == launch["renderer"]["sid"],
                         "peer": current, **facts})
        raise Invalid(reason)

    if not (same_process(parent, expected_parent)
            and same_process(guardian, launch["guardian"])
            and same_process(watchdog, launch["watchdog"])
            and current["uid"] == parent["uid"] == guardian["uid"] == watchdog["uid"] == os.geteuid()
            and current["sid"] == parent["sid"] == guardian["sid"] == watchdog["sid"] == launch["renderer"]["sid"]
            and guardian["pgid"] == guardian["pid"] and guardian["ppid"] == watchdog["pid"]):
        refuse("owned_parent_or_guardian_identity_mismatch")
    # Foundation may launch the direct peer in its own group. Preserve it:
    # moving it would change Process.terminate semantics under measurement.
    write_exclusive(root / ("group-admission." + str(os.getpid()) + ".json"),
                    {"identity_validated_before_arm": True, "native_group_preserved": True,
                     "monotonic_ns": time.monotonic_ns(),
                     "group_change_attempted": False, "group_change_performed": False,
                     "armed_before_admission": False, "peer_before": current, "peer_after": current,
                     "parent": parent, "guardian": guardian, "watchdog": watchdog})
    deadline = time.monotonic() + 2.5
    permit_path = root / ("arm-permit." + str(os.getpid()) + ".json")
    while not permit_path.exists() and time.monotonic() < deadline:
        time.sleep(0.01)
    if not permit_path.exists():
        refuse("native_parent_permit_deadline")
    permit = read_private(permit_path)
    after = identity(os.getpid())
    if not (permit.get("native_parent_checked") is True
            and same_process(permit["peer"], current) and same_process(after, current)
            and after["pgid"] == current["pgid"]):
        refuse("native_parent_permit_mismatch")
    return current, guardian


def arm(journal, survives_term):
    count = 0

    def deadline(signum, frame):
        journal.event("fixture_safety_deadline")
        os._exit(98)

    def term(signum, frame):
        nonlocal count
        count += 1
        journal.event("term_received", count=count, survives=survives_term)
        if not survives_term:
            journal.event("exit_after_term")
            os._exit(0)

    signal.signal(signal.SIGALRM, deadline)
    signal.setitimer(signal.ITIMER_REAL, 45.0)
    signal.signal(signal.SIGTERM, term)
    journal.event("term_armed", survives=survives_term, safety_deadline_seconds=45)


def block():
    while True:
        signal.pause()  # Kernel blocking; only actual signals wake the loop.


def emit_snapshot():
    projects = [{"name": "lifecycle-attention", "working_dir": "/fixture/attention", "bucket": "attention"},
                {"name": "lifecycle-active", "working_dir": "/fixture/active", "bucket": "active"},
                {"name": "lifecycle-idle", "working_dir": "/fixture/idle", "bucket": "quiet"}]
    raw = json.dumps({"event": "snapshot", "projects": projects}, separators=(",", ":")).encode() + b"\n"
    if os.write(1, raw) != len(raw):
        raise Invalid("snapshot_short_write")


def held_stdout(root, leader, journal, busy=False):
    read_ack, write_ack = os.pipe()
    holder_pid = os.fork()
    if holder_pid == 0:
        os.close(read_ack)
        child_journal = Journal(root, "holder")
        holder, guardian = adopt(root, expected_parent=leader)
        if not stat.S_ISFIFO(os.fstat(1).st_mode):
            raise Invalid("holder_stdout_not_pipe")
        null = os.open(os.devnull, os.O_RDWR | os.O_CLOEXEC)
        os.dup2(null, 0); os.dup2(null, 2); os.close(null)
        child_journal.event("ownership_validated", identity=holder, guardian=guardian, stdout_pipe_held=True)
        arm(child_journal, survives_term=False)
        if os.write(write_ack, b"R") != 1:
            raise Invalid("holder_readiness_short_write")
        os.close(write_ack)
        if busy:
            child_journal.event("busy_writer_started", chunk_bytes=4096, interval_ms=0, maximum_seconds=35)
            end = time.monotonic() + 35.0
            payload = b"x" * 4096  # Deliberately unfinished line; no extra event semantics.
            # Continuous means the pipe is never empty at a reader's poll: the
            # blocking write refills it the instant the reader drains it. A
            # sleep here (10 ms gaps) let a fast reader drain the pipe, see
            # "nothing readable and the leader has exited", and retire at once,
            # which is the quiet-pipe path, not the busy-pipe grace this case
            # exists to cover. A full pipe blocks this write; the reader
            # retirement (or the owner's cleanup) is what releases it.
            while time.monotonic() < end:
                if os.write(1, payload) != len(payload):
                    raise Invalid("busy_writer_short_write")
            child_journal.event("busy_writer_bound_reached")
        block()
        os._exit(99)
    os.close(write_ack)
    readable, _, _ = select.select([read_ack], [], [], 2.0)
    if not readable or os.read(read_ack, 1) != b"R":
        raise Invalid("holder_readiness_missing")
    os.close(read_ack)
    holder = identity(holder_pid)
    journal.event("leader_exiting", exit_code=7, holder=holder, holder_ready=True)
    os._exit(7)  # Holder deliberately retains stdout while leader exits.


def peer(root, config):
    journal = Journal(root, "peer")
    current, guardian = adopt(root)
    journal.event("ownership_validated", identity=current, guardian=guardian)
    if config["case"] in ("held_stdout", "busy_held_stdout"):
        # Install only a finite self-bound; no TERM-surviving behavior here.
        arm(journal, survives_term=False)
        emit_snapshot()
        journal.event("snapshot_written", complete_lines=1)
        held_stdout(root, current, journal, busy=config["case"] == "busy_held_stdout")
    arm(journal, survives_term=config["case"] == "ignore_term")
    emit_snapshot()
    journal.event("snapshot_written", complete_lines=1)
    if config["case"] == "byte_observation":
        fifo = root / "byte-trigger"
        os.mkfifo(fifo, 0o600)
        fd = os.open(fifo, os.O_RDWR | os.O_NONBLOCK | os.O_NOFOLLOW | os.O_CLOEXEC)
        info = os.fstat(fd)
        if not stat.S_ISFIFO(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o600:
            raise Invalid("private_trigger_identity")
        journal.event("awaiting_byte_trigger")
        readable, _, _ = select.select([fd], [], [], 3.0)
        if not readable or os.read(fd, 1) != b"R":
            raise Invalid("byte_trigger_missing")
        os.close(fd)
        raw = b'{"event":"future_fixture_heartbeat"}\n'
        if os.write(1, raw) != len(raw):
            raise Invalid("byte_control_short_write")
        journal.event("byte_control_line_written", complete_lines=1)
    block()


def main():
    root, config = admit()
    if sys.argv[1:] == ["--launch-child"]:
        launch_child(root, config)
    elif sys.argv[1:] == ["stream", "--interval", "3s", "--monitor", "--deploy-alerts"]:
        peer(root, config)
    else:
        raise Invalid("unexpected_fixture_invocation")


if __name__ == "__main__":
    try:
        main()
    except Invalid as error:
        print("SIDEBAR_LIFECYCLE_INSTRUMENT_INVALID field=" + str(error), file=sys.stderr)
        raise SystemExit(2)
    except (OSError, ValueError, KeyError, TypeError) as error:
        print("SIDEBAR_LIFECYCLE_INSTRUMENT_INVALID type=" + type(error).__name__
              + " errno=" + str(getattr(error, "errno", None)), file=sys.stderr)
        raise SystemExit(2)
"""#
}
