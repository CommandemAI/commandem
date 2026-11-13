import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// UNRUN external proposal: async within-one-process registry reconstruction.
/// Actual native Process/preferences edges; no App or process relaunch claim.
/// Fake CLI records native routing, not real Go scope validation or a paid turn.
@MainActor
final class ChatCheckColdScopeRoutingTests: XCTestCase {
    private func admittedHome() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        func physical(_ raw: String?) -> String? {
            guard let raw, raw.hasPrefix("/") else { return nil }
            return URL(fileURLWithPath: raw, isDirectory: true).standardizedFileURL.resolvingSymlinksInPath().path
        }
        let expected = physical(env["COMMANDEM_CHAT_CHECK_EXPECT_HOME"])
        let actual = physical(NSHomeDirectory())
        var info = stat()
        guard let expected, actual == expected, physical(env["HOME"]) == expected,
              physical(env["CFFIXED_USER_HOME"]) == expected,
              Darwin.lstat(expected, &info) == 0, info.st_uid == geteuid(),
              info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_mode & 0o7777 == 0o700 else {
            XCTFail("INSTRUMENT_INVALID: private physical Foundation/HOME/CFFIXED binding missing")
            throw NSError(domain: "ChatCheckFixtureHome", code: 1)
        }
        return URL(fileURLWithPath: expected, isDirectory: true)
    }

    // EXIT receipts plus liveness probes are observation only. Never signal a
    // PID reconstructed from a file; missing/reused/active identity stays unknown.
    private func knownClosed(_ root: URL, expectedStarts: Int? = nil) -> Bool {
        guard let files = try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil) else { return false }
        let starts = files.filter { $0.pathExtension == "started" }
        if let expectedStarts, starts.count != expectedStarts { return false }
        for start in starts {
            guard let pid = Int32(start.deletingPathExtension().lastPathComponent),
                  let data = try? String(contentsOf: root.appendingPathComponent("\(pid).exit"), encoding: .utf8),
                  Int(data.trimmingCharacters(in: .whitespacesAndNewlines)) != nil else { return false }
            errno = 0
            guard Darwin.kill(pid, 0) == -1 && errno == ESRCH else { return false }
        }
        return true
    }

    private func observeClosure(_ root: URL, expectedStarts: Int? = nil) async -> Bool {
        let deadline = Date().addingTimeInterval(5)
        repeat {
            if knownClosed(root, expectedStarts: expectedStarts) { return true }
            do { try await Task.sleep(nanoseconds: 10_000_000) }
            catch { return false }
        } while Date() < deadline
        return false
    }

    private func until(_ label: String, _ predicate: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        repeat {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < deadline
        XCTFail("INSTRUMENT_INVALID: bounded async native delivery did not settle: " + label)
        throw NSError(domain: "ChatCheckColdFixture", code: 1)
    }

    func testReconstructedCheckedConversationRetainsScopeOrRefusesContinuation() async throws {
        // Ordinary suites do not supply this private-process integration caller.
        // Presence with any other value is a malformed request, never opt-out.
        guard let lifecycle = ProcessInfo.processInfo.environment["COMMANDEM_CHAT_CHECK_LIFECYCLE"] else {
            throw XCTSkip("Requires the dedicated private-process Chat Check lifecycle caller with COMMANDEM_CHAT_CHECK_LIFECYCLE=1 and private HOME/output")
        }
        guard lifecycle == "1" else {
            XCTFail("INSTRUMENT_INVALID: COMMANDEM_CHAT_CHECK_LIFECYCLE must equal 1")
            throw NSError(domain: "ChatCheckLifecycleOptIn", code: 1)
        }
        let home = try admittedHome()
        let env = ProcessInfo.processInfo.environment
        guard let output = env["COMMANDEM_CHAT_CHECK_OUTPUT"], output.hasPrefix(home.path + "/"),
              URL(fileURLWithPath: output, isDirectory: true).standardizedFileURL.resolvingSymlinksInPath().path == output else {
            XCTFail("INSTRUMENT_INVALID: explicit physical private-home output missing")
            throw NSError(domain: "ChatCheckFixtureOutput", code: 1)
        }
        let root = URL(fileURLWithPath: output, isDirectory: true)
        var outputInfo = stat()
        guard Darwin.lstat(output, &outputInfo) == 0, outputInfo.st_uid == geteuid(),
              outputInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              outputInfo.st_mode & 0o7777 == 0o700,
              try FileManager.default.contentsOfDirectory(atPath: output).isEmpty else {
            XCTFail("INSTRUMENT_INVALID: output must be fresh empty owned 0700 directory")
            throw NSError(domain: "ChatCheckFixtureOutput", code: 2)
        }
        let suite = "commandem-chat-check-cold-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        let priorJournal = InteractionEventJournal.pathOverride
        let startupEnvironment = ProcessInfo.processInfo.environment
        let priorEnvironment: [String: String?] = Dictionary(uniqueKeysWithValues:
            ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
                (key, startupEnvironment[key])
            })
        let project = "chat-check-cold-fixture-" + UUID().uuidString
        let decoy = "chat-check-cold-decoy-" + UUID().uuidString
        let namespace = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        let decoyNamespace = ChatRegistry.chatTabKey(paneKey: decoy, tab: 1)
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            // Retain every routing/closure witness, including the expected RED.
            // No signal by recorded PID, lifetime guess or unresolved-tree removal.
            print("CHAT_CHECK_COLD_EVIDENCE " + root.path)
        }
        TestPrefsOverride.active = defaults
        for key in priorEnvironment.keys { setenv(key, root.path, 1) }
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        ChatAutoContinuePrefs.setArmed(false, for: project)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        ChatAutoContinuePrefs.setArmed(false, for: decoy)
        let registry = ChatRegistry.shared
        guard registry.allChats().isEmpty else {
            XCTFail("INSTRUMENT_INVALID: single-method process already has registry chats")
            throw NSError(domain: "ChatCheckColdFixture", code: 4)
        }
        let executable = root.appendingPathComponent("fake-commandem")
        var primaryError: Error?
        var expectedChatStarts: Int?
        do {
        func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let script = #"""
        #!/bin/sh
        set -eu
        umask 077
        fixture=__FIXTURE_ROOT__
        id=$$
        printf '%s\n' started > "$fixture/$id.started"
        trap 'rc=$?; printf "%s\n" "$rc" > "$fixture/$id.exit"' EXIT
        trap 'exit 0' TERM INT HUP
        if [ "$1" != chat ]; then
          printf '%s\n' "$@" >> "$fixture/auxiliary.argv"
          printf '%s\n' '{}'
          exit 0
        fi
        printf '%s\n' "$@" > "$fixture/$id.argv"
        printf '%s\n' "${COMMANDEM_CHAT_CHECK_SCOPE-}" > "$fixture/$id.scope"
        provider=''
        resumed=''
        previous=''
        for arg in "$@"; do
          [ "$previous" = --agent ] && provider="$arg"
          [ "$previous" = --resume ] && resumed="$arg"
          previous="$arg"
        done
        printf '%s\n' "$resumed" > "$fixture/$id.resume"
        emit() { printf '%s\n' "$1" >> "$fixture/$id.stdout"; printf '%s\n' "$1"; }
        emit "{\"event\":\"hello\",\"provider\":\"$provider\",\"resumed\":\"$resumed\",\"incognito\":false}"
        emit '{"event":"session","session_id":"chat-check-cold-synthetic-session"}'
        emit '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\n' "$line" >> "$fixture/$id.stdin"
          emit '{"event":"result"}'
        done
        """#.replacingOccurrences(of: "__FIXTURE_ROOT__", with: quote(root.path))
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        func launches() -> [Int32] {
            ((try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)) ?? [])
                .filter { $0.pathExtension == "argv" && $0.deletingPathExtension().lastPathComponent != "auxiliary" }
                .compactMap { Int32($0.deletingPathExtension().lastPathComponent) }.sorted()
        }
        func field(_ pid: Int32, _ suffix: String) throws -> String {
            try String(contentsOf: root.appendingPathComponent("\(pid).\(suffix)"), encoding: .utf8)
                .trimmingCharacters(in: .newlines)
        }
        func closed(_ pid: Int32) -> Bool {
            errno = 0
            return FileManager.default.fileExists(atPath: root.appendingPathComponent("\(pid).exit").path)
                && Darwin.kill(pid, 0) == -1 && errno == ESRCH
        }
        let scopeID = "1234567890abcdef12345678"
        let savedSID = "chat-check-cold-synthetic-session"
        let preference = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "codex", account: "default")
        ChatPickPrefs.setPick(.fresh, for: preference, agent: "codex")
        let warm = registry.chat(project: project, key: namespace, agent: "codex")
        // Accepted scope attachment is the fixture boundary, matching the
        // production adopter's assignment. No fake persistent key is invented.
        warm.checkScopeID = scopeID
        warm.start(commandemPath: executable.path, project: project, mode: "default", resume: nil,
                   model: "default", effort: "high", agent: "codex", account: "default",
                   workbench: false, privacyMode: .standard)
        try await until("warm native session event and saved preference") {
            launches().count == 1 && warm.connected && warm.sessionID == savedSID
                && ChatLiveSessionPrefs.id(for: project, agent: "codex", preferenceKey: preference) == savedSID
        }
        let warmPID = try XCTUnwrap(launches().first)
        XCTAssertEqual(try field(warmPID, "scope"), scopeID, "INSTRUMENT_INVALID: warm opaque env not delivered")
        guard try field(warmPID, "scope") == scopeID else { throw NSError(domain: "ChatCheckWarmNotCalibrated", code: 1) }
        XCTAssertEqual(try field(warmPID, "resume"), "", "healthy warm request is fresh")
        XCTAssertEqual(warm.registryPreferenceKey, namespace)
        XCTAssertEqual(warm.registryAgent, "codex")
        XCTAssertFalse(warm.hasMessages, "fixture sends no prompt")
        warm.stop() // existing controller owns exactly this Process handle
        try await until("warm owned fake closed") { closed(warmPID) }
        // Current production dead-entry reaping, not a test reset or bare
        // manually constructed object: stopped, unshown empty warm is evicted.
        _ = registry.chat(project: decoy, key: decoyNamespace, agent: "codex")
        let cold = registry.chat(project: project, key: namespace, agent: "codex")
        guard cold !== warm else {
            XCTFail("INSTRUMENT_INVALID: actual registry reconstruction not delivered")
            throw NSError(domain: "ChatCheckColdFixture", code: 2)
        }
        let resume = CommandemChat.resumeID(agent: "codex", pick: .auto, project: project,
                                          preferenceKey: preference)
        XCTAssertEqual(resume, savedSID, "INSTRUMENT_INVALID: saved exact native SID was not retained")
        guard resume == savedSID else { throw NSError(domain: "ChatCheckColdFixture", code: 5) }
        cold.start(commandemPath: executable.path, project: project, mode: "default", resume: resume,
                   model: "default", effort: "high", agent: "codex", account: "default",
                   workbench: false, privacyMode: .standard)
        try await until("cold routed start or explicit refusal") {
            launches().count == 2 || (!cold.isRunning && cold.lastError?.isEmpty == false)
        }
        let later = launches().filter { $0 != warmPID }
        if let coldPID = later.first {
            expectedChatStarts = 2
            try await until("cold fake route metadata complete") {
                FileManager.default.fileExists(atPath: root.appendingPathComponent("\(coldPID).resume").path)
            }
            let forwardedScope = try field(coldPID, "scope")
            let forwardedResume = try field(coldPID, "resume")
            let argv = try field(coldPID, "argv").split(separator: "\n").map(String.init)
            XCTAssertEqual(argv.first, "chat")
            XCTAssertEqual(argv.last, project)
            XCTAssertEqual(cold.registryPreferenceKey, namespace)
            XCTAssertEqual(cold.registryAgent, "codex")
            // An opaque scope may let Go select its own bound SID. What is
            // forbidden is launching this prior checked conversation outside it.
            XCTAssertEqual(forwardedScope, scopeID,
                "CHAT_CHECK_COLD_SCOPE_LOST: reconstructed checked chat silently launched without its scope")
            XCTAssertTrue(forwardedResume == savedSID || forwardedResume.isEmpty,
                          "CHAT_CHECK_COLD_WRONG_SESSION: scoped continuation selected another SID")
            print("CHAT_CHECK_COLD_BOUNDARY warmPID=\(warmPID) coldPID=\(coldPID) namespace=\(namespace) provider=codex scopePresent=\(!forwardedScope.isEmpty) resumedExact=\(forwardedResume == savedSID)")
            cold.stop()
            try await until("cold owned fake closed") { closed(coldPID) }
        } else {
            expectedChatStarts = 1
            XCTAssertFalse(cold.isRunning)
            XCTAssertFalse(cold.lastError?.isEmpty ?? true, "refusal must be explicit, not a silent no-op")
            print("CHAT_CHECK_COLD_BOUNDARY explicitRefusal=true launches=1 provider=codex")
        }
        // Ordinary unscoped opposite begins only after the cold child closed
        // (or continuation was explicitly refused without launching one).
        let priorPIDs = Set(launches())
        let checkedStarts = try XCTUnwrap(expectedChatStarts, "INSTRUMENT_INVALID: cold route not classified")
        XCTAssertEqual(priorPIDs.count, checkedStarts, "INSTRUMENT_INVALID: unexpected starts before ordinary opposite")
        guard priorPIDs.count == checkedStarts else { throw NSError(domain: "ChatCheckColdFixture", code: 6) }
        let ordinaryPreference = AgentAccountPrefs.sessionPreferenceKey(decoyNamespace, agent: "codex", account: "default")
        ChatPickPrefs.setPick(.fresh, for: ordinaryPreference, agent: "codex")
        let ordinary = registry.chat(project: decoy, key: decoyNamespace, agent: "codex")
        XCTAssertNil(ordinary.checkScopeID, "INSTRUMENT_INVALID: ordinary fixture acquired scope before start")
        guard ordinary.checkScopeID == nil else { throw NSError(domain: "ChatCheckOrdinaryFixture", code: 1) }
        ordinary.start(commandemPath: executable.path, project: decoy, mode: "default", resume: nil,
                       model: "default", effort: "high", agent: "codex", account: "default",
                       workbench: false, privacyMode: .standard)
        try await until("ordinary unscoped native session event and saved preference") {
            launches().count == priorPIDs.count + 1 && ordinary.connected && ordinary.sessionID == savedSID
                && ChatLiveSessionPrefs.id(for: decoy, agent: "codex", preferenceKey: ordinaryPreference) == savedSID
        }
        let ordinaryPIDs = launches().filter { !priorPIDs.contains($0) }
        XCTAssertEqual(ordinaryPIDs.count, 1, "INSTRUMENT_INVALID: ordinary launch not unique")
        let ordinaryPID = try XCTUnwrap(ordinaryPIDs.first)
        let ordinaryScope = try field(ordinaryPID, "scope")
        let ordinaryResume = try field(ordinaryPID, "resume")
        let ordinaryArgv = try field(ordinaryPID, "argv").split(separator: "\n").map(String.init)
        XCTAssertEqual(ordinaryScope, "", "CHAT_CHECK_ORDINARY_OPPOSITE: ordinary fresh chat must remain unscoped")
        XCTAssertEqual(ordinaryResume, "", "CHAT_CHECK_ORDINARY_OPPOSITE: ordinary fresh chat must not resume checked SID")
        XCTAssertEqual(ordinaryArgv.first, "chat")
        XCTAssertEqual(ordinaryArgv.last, decoy)
        XCTAssertEqual(ordinary.registryPreferenceKey, decoyNamespace)
        XCTAssertEqual(ordinary.registryAgent, "codex")
        XCTAssertFalse(ordinary.hasMessages, "fixture sends no prompt")
        print("CHAT_CHECK_ORDINARY_BOUNDARY pid=\(ordinaryPID) scopePresent=\(!ordinaryScope.isEmpty) resumed=\(!ordinaryResume.isEmpty) provider=codex")
        ordinary.stop()
        try await until("ordinary owned fake closed") { closed(ordinaryPID) }
        expectedChatStarts = checkedStarts + 1
        XCTAssertTrue(launches().allSatisfy(closed), "INSTRUMENT_INVALID: preserve unresolved owned child evidence")
        XCTAssertEqual(launches().count, expectedChatStarts, "INSTRUMENT_INVALID: unexpected chat start count")
        for pid in launches() {
            XCTAssertFalse(FileManager.default.fileExists(atPath: root.appendingPathComponent("\(pid).stdin").path),
                           "INSTRUMENT_INVALID: no prompt or automatic continuation may be sent")
        }
        } catch { primaryError = error }
        // Stop only exact controller objects owned by the two synthetic
        // projects, then allow their asynchronous EOF/termination work to run.
        for entry in registry.allChats() where entry.project == project || entry.project == decoy {
            entry.chat.stop()
        }
        registry.closeChatTab(namespace: namespace)
        registry.closeChatTab(namespace: decoyNamespace)
        let closedAll = await observeClosure(root)
        // Closure is observed independently of feature assertions; all evidence
        // remains retained even when the expected feature assertion is RED.
        XCTAssertTrue(closedAll, "INSTRUMENT_INVALID: active/missing fake closure; fixture preserved")
        if let primaryError { throw primaryError }
    }
}
