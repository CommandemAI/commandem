import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Dedicated two-XCTest-process witness. No App relaunch, provider or Go gate.
@MainActor
final class ChatCheckFreshProcessPersistenceTests: XCTestCase {
    private let scope = "1234567890abcdef12345678"
    private let checkedSID = "chat-check-fresh-checked-session"
    private let ordinarySID = "chat-check-fresh-ordinary-session"
    private struct Identity: Codable, Equatable {
        let pid: Int32, group: Int32
        let uid: UInt32
        let birth: String, runID: String, phase: String
        let hostExecutable: String, testBundle: String, testExecutable: String
    }
    private struct PhaseResult: Codable {
        let identity: Identity
        let completed: Bool, featurePassed: Bool, allClosed: Bool
        let chatStarts: Int
        let preferenceBaseline: String, scopeRestoration: String
    }
    // Later caller writes this only after actual warm native wait/closure.
    private struct ParentWait: Codable {
        let identity: Identity
        let exit: Int, selectedMethods: Int, selectedSkips: Int
        let timedOut: Bool, processAbsent: Bool, groupAbsent: Bool
    }
    private struct Invalid: Error { let message: String }
    private func require(_ condition: @autoclosure () throws -> Bool, _ message: String) throws {
        guard try condition() else {
            XCTFail("INSTRUMENT_INVALID: " + message)
            throw Invalid(message: message)
        }
    }
    private func physical(_ path: String) -> String {
        URL(fileURLWithPath: path, isDirectory: true).standardizedFileURL.resolvingSymlinksInPath().path
    }
    private func directory(_ path: String, beneath home: URL? = nil, empty: Bool = false) throws -> URL {
        var info = stat()
        try require(path.hasPrefix("/") && physical(path) == path, "directory must be physical absolute path")
        if let home { try require(path.hasPrefix(home.path + "/"), "directory escaped private HOME") }
        try require(lstat(path, &info) == 0 && info.st_uid == geteuid()
            && info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
            && info.st_mode & 0o7777 == 0o700, "directory must be owned0700")
        if empty { try require(try FileManager.default.contentsOfDirectory(atPath: path).isEmpty, "output is not fresh empty") }
        return URL(fileURLWithPath: path, isDirectory: true)
    }
    private func bytes(_ url: URL, maximum: Int = 65_536) throws -> Data {
        var info = stat()
        try require(lstat(url.path, &info) == 0 && info.st_uid == geteuid() && info.st_nlink == 1
            && info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
            && info.st_mode & 0o7777 == 0o600 && info.st_size >= 0 && info.st_size <= off_t(maximum), "private bounded receipt refused")
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        let data = try handle.read(upToCount: maximum + 1) ?? Data()
        try require(data.count <= maximum, "receipt exceeded byte cap")
        return data
    }
    private func write<T: Encodable>(_ value: T, to url: URL) throws {
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        try encoder.encode(value).write(to: url, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
    private func identity(runID: String, phase: String) throws -> Identity {
        guard case .alive(let birth) = ChatProcessLedger.lookupStatus(getpid(), timeout: 1), !birth.isEmpty else {
            throw Invalid(message: "bounded self birth lookup failed")
        }
        let test = Bundle(for: ChatCheckFreshProcessPersistenceTests.self)
        guard let hostURL = Bundle.main.executableURL, let testURL = test.executableURL else {
            throw Invalid(message: "runtime Foundation executable metadata unavailable")
        }
        let host = hostURL.standardizedFileURL.resolvingSymlinksInPath().path
        let bundle = test.bundleURL.standardizedFileURL.resolvingSymlinksInPath().path
        let executable = testURL.standardizedFileURL.resolvingSymlinksInPath().path
        try require([host, bundle, executable].allSatisfy { !$0.isEmpty && $0.hasPrefix("/") && physical($0) == $0 },
                    "runtime Foundation paths must be physical absolute paths")
        return Identity(pid: getpid(), group: getpgrp(), uid: geteuid(), birth: birth, runID: runID, phase: phase,
                        hostExecutable: host, testBundle: bundle, testExecutable: executable)
    }
    private func absent(_ id: Int32, group: Bool = false) -> Bool {
        guard id > 0 else { return false }
        errno = 0
        return Darwin.kill(group ? -id : id, 0) == -1 && errno == ESRCH
    }
    private func until(_ label: String, _ predicate: () -> Bool) async throws {
        let end = Date().addingTimeInterval(5)
        repeat {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < end
        throw Invalid(message: "bounded async observation failed: " + label)
    }
    private func files(_ root: URL) -> [URL]? {
        guard let result = try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil),
              result.count <= 256 else { return nil }
        return result
    }
    private func launches(_ root: URL) -> [Int32] {
        (files(root) ?? []).filter { $0.pathExtension == "argv" && $0.deletingPathExtension().lastPathComponent != "auxiliary" }
            .compactMap { Int32($0.deletingPathExtension().lastPathComponent) }.sorted()
    }
    private func field(_ root: URL, _ pid: Int32, _ suffix: String) throws -> String {
        String(decoding: try bytes(root.appendingPathComponent("\(pid).\(suffix)")), as: UTF8.self)
            .trimmingCharacters(in: .newlines)
    }
    private func closed(_ root: URL, _ pid: Int32) -> Bool {
        // A live child has not produced its EXIT receipt yet. Only ENOENT is
        // normal pending; every present/refused receipt keeps strict bytes().
        var info = stat()
        let exit = root.appendingPathComponent("\(pid).exit")
        if lstat(exit.path, &info) != 0 && errno == ENOENT { return false }
        guard let raw = try? field(root, pid, "exit"), Int(raw) != nil else { return false }
        return absent(pid)
    }
    private func allClosed(_ root: URL) -> Bool {
        guard let entries = files(root) else { return false }
        let starts = entries.filter { $0.pathExtension == "started" }
        return starts.allSatisfy { file in
            guard let pid = Int32(file.deletingPathExtension().lastPathComponent) else { return false }
            return closed(root, pid)
        }
    }
    private func installFake(_ root: URL) throws -> URL {
        let quoted = "'" + root.path.replacingOccurrences(of: "'", with: "'\\''") + "'"
        let body = #"""
        #!/bin/sh
        set -eu
        umask 077
        fixture=__ROOT__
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
        scoped="${COMMANDEM_CHAT_CHECK_SCOPE-}"
        printf '%s\n' "$scoped" > "$fixture/$id.scope"
        provider=''; resumed=''; previous=''
        for arg in "$@"; do
          [ "$previous" = --agent ] && provider="$arg"
          [ "$previous" = --resume ] && resumed="$arg"
          previous="$arg"
        done
        printf '%s\n' "$resumed" > "$fixture/$id.resume"
        sid=chat-check-fresh-checked-session
        if [ -z "$scoped" ] && [ -z "$resumed" ]; then sid=chat-check-fresh-ordinary-session; fi
        emit() { printf '%s\n' "$1" >> "$fixture/$id.stdout"; printf '%s\n' "$1"; }
        emit "{\"event\":\"hello\",\"provider\":\"$provider\",\"resumed\":\"$resumed\",\"incognito\":false}"
        emit "{\"event\":\"session\",\"session_id\":\"$sid\"}"
        emit '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\n' "$line" >> "$fixture/$id.stdin"
          emit '{"event":"result"}'
        done
        """#.replacingOccurrences(of: "__ROOT__", with: quoted)
        let executable = root.appendingPathComponent("fake-commandem")
        try body.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        return executable
    }
    private func start(_ chat: CommandemChat, executable: URL, context: ChatCheckScopePrefs.Context,
                       resume: String?, privacy: PrivacyMode = .standard) {
        chat.start(commandemPath: executable.path, project: context.project, mode: "default", resume: resume,
            model: "default", effort: "high", agent: context.agent, account: context.account,
            workbench: false, privacyMode: privacy)
    }
    private func delivered(_ chat: CommandemChat, root: URL, count: Int, sid: String) async throws -> Int32 {
        try await until("actual receiver and session event") {
            launches(root).count == count && chat.connected && chat.sessionID == sid
        }
        // PID allocation order is not launch order. Select the unique live child.
        let live = launches(root).filter { !closed(root, $0) }
        try require(live.count == 1, "actual receiver not uniquely live")
        return try XCTUnwrap(live.first)
    }
    private func route(_ root: URL, pid: Int32, project: String, scope: String, resume: String) throws -> Bool {
        let args = try field(root, pid, "argv").split(separator: "\n").map(String.init)
        let gotScope = try field(root, pid, "scope"), gotResume = try field(root, pid, "resume")
        XCTAssertEqual(args.first, "chat"); XCTAssertEqual(args.last, project)
        XCTAssertEqual(gotScope, scope, "CHAT_CHECK_FRESH_SCOPE_LOST")
        XCTAssertEqual(gotResume, resume, "CHAT_CHECK_FRESH_WRONG_SESSION")
        return args.first == "chat" && args.last == project && gotScope == scope && gotResume == resume
    }

    func testCheckedConversationPersistsAcrossIndependentNativeProcesses() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let opt = env["COMMANDEM_CHAT_CHECK_LIFECYCLE"] else {
            throw XCTSkip("Requires dedicated private-process warm/cold Chat Check caller")
        }
        try require(opt == "1", "lifecycle opt-in must equal1")
        let phase = env["COMMANDEM_CHAT_CHECK_PHASE"] ?? ""
        try require(phase == "warm" || phase == "cold", "exact warm/cold phase required")
        let runID = env["COMMANDEM_CHAT_CHECK_RUN_ID"] ?? ""
        try require(UUID(uuidString: runID)?.uuidString.lowercased() == runID, "canonical random run UUID required")
        let suite = "commandem.tests.chat-check-fresh." + runID
        try require(env["COMMANDEM_CHAT_CHECK_SUITE"] == suite, "fixed unique private suite required")
        let home = try directory(env["COMMANDEM_CHAT_CHECK_EXPECT_HOME"] ?? "")
        try require(physical(NSHomeDirectory()) == home.path && physical(env["HOME"] ?? "") == home.path
            && physical(env["CFFIXED_USER_HOME"] ?? "") == home.path, "Foundation/HOME/CFFIXED binding differs")
        let root = try directory(env["COMMANDEM_CHAT_CHECK_OUTPUT"] ?? "", beneath: home, empty: true)
        let support = try directory(home.appendingPathComponent("support").path, beneath: home)
        try require(env["COMMANDEM_HOME"] == support.path && env["COMMANDEM_SUPPORT_DIR"] == support.path,
                    "stable private support binding differs")
        let me = try identity(runID: runID, phase: phase)
        try write(me, to: root.appendingPathComponent("identity.json"))
        if phase == "cold" {
            let warmRoot = try directory(env["COMMANDEM_CHAT_CHECK_WARM_OUTPUT"] ?? "", beneath: home)
            try require(warmRoot != root, "warm/cold outputs must differ")
            let warm = try JSONDecoder().decode(PhaseResult.self, from: bytes(warmRoot.appendingPathComponent("phase-result.json")))
            let wait = try JSONDecoder().decode(ParentWait.self, from: bytes(warmRoot.appendingPathComponent("PARENT_WAIT.json")))
            try require(warm.identity.runID == runID && warm.identity.phase == "warm" && warm.identity.uid == me.uid
                && warm.completed && warm.featurePassed && warm.allClosed && warm.chatStarts == 1,
                "warm calibration receipt not admitted")
            try require(wait.identity == warm.identity && wait.exit == 0 && wait.selectedMethods == 1 && wait.selectedSkips == 0
                && !wait.timedOut && wait.processAbsent && wait.groupAbsent, "actual warm parent wait not admitted")
            try require(me.pid != warm.identity.pid && me != warm.identity && !me.birth.isEmpty,
                        "cold process identity is not fresh")
            try require(absent(warm.identity.pid) && absent(warm.identity.group, group: true), "warm process/group still live or unknown")
        }
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        if phase == "warm" { try require((defaults.persistentDomain(forName: suite) ?? [:]).isEmpty, "warm suite not new") }
        let priorDefaults = TestPrefsOverride.active, priorJournal = InteractionEventJournal.pathOverride
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal; InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            // Keep the unique private suite and every receiving file across exit.
            print("CHAT_CHECK_FRESH_RETAINED phase=\(phase) output=\(root.path)")
        }
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl"); InteractionEventJournal.resetForTesting()
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false); defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        let project = "chat-check-fresh-" + runID
        let namespace = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        let context = ChatCheckScopePrefs.Context(project: project, namespace: namespace, agent: "codex", account: "default")
        let preference = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: context.agent, account: context.account)
        let registry = ChatRegistry.shared
        try require(registry.allChats().isEmpty, "phase process already has registry chats")
        let chat = registry.chat(project: project, key: namespace, agent: context.agent)
        try require(chat.checkScopeID == nil && chat.sessionID == nil, "controller is not newly constructed")
        let executable = try installFake(root)
        var primaryError: Error?, featurePassed = true, completed = false
        var expectedStarts = 0, baseline = "NOT_RUN", scopeVerdict = "NOT_RUN"
        do {
            if phase == "warm" {
                ChatPickPrefs.setPick(.fresh, for: preference, agent: context.agent)
                chat.checkScopeID = scope // accepted synthetic adoption; warm only
                start(chat, executable: executable, context: context, resume: nil)
                let pid = try await delivered(chat, root: root, count: 1, sid: checkedSID)
                featurePassed = try route(root, pid: pid, project: project, scope: scope, resume: "")
                try await until("production SID and checked binding written") {
                    ChatLiveSessionPrefs.id(for: project, agent: context.agent, preferenceKey: preference) == checkedSID
                        && ChatCheckScopePrefs.resolve(context: context, sessionID: checkedSID) == .scope(scope)
                }
                baseline = "PRODUCED"; scopeVerdict = "PRODUCED"; expectedStarts = 1
                chat.stop(); try await until("warm child closed") { closed(root, pid) }
            } else {
                // Before restoration: no scope/SID/pick setter or receipt replay.
                let saved = CommandemChat.resumeID(agent: context.agent, pick: .auto, project: project, preferenceKey: preference)
                if saved != checkedSID {
                    baseline = "INVALID_PRIVATE_PREFERENCE_DELIVERY"
                    featurePassed = false
                    XCTAssertEqual(saved, checkedSID, "INSTRUMENT_INVALID: normal saved SID baseline missing; scope verdict NOT_RUN")
                } else {
                    baseline = "PASS"
                    let savedScope = ChatCheckScopePrefs.resolve(context: context, sessionID: checkedSID)
                    XCTAssertEqual(savedScope, .scope(scope), "CHAT_CHECK_FRESH_SCOPE_NOT_PERSISTED_WITH_SID_BASELINE")
                    featurePassed = savedScope == .scope(scope)
                    scopeVerdict = featurePassed ? "PENDING_RECEIVER" : "FAIL_BINDING_WITH_PRESERVED_SID"
                    start(chat, executable: executable, context: context, resume: saved)
                    try await until("cold receiver or explicit checked refusal") {
                        (launches(root).count == 1 && chat.connected && chat.sessionID == checkedSID)
                            || (launches(root).isEmpty && !chat.isRunning && chat.lastError?.isEmpty == false)
                    }
                    if launches(root).isEmpty {
                        scopeVerdict = "FAIL_REFUSED_WITH_PRESERVED_SID"; featurePassed = false
                        XCTFail("CHAT_CHECK_FRESH_PERSISTED_SCOPE_CONTINUATION_REFUSED: normal SID baseline retained")
                    } else {
                        let pid = try await delivered(chat, root: root, count: 1, sid: checkedSID)
                        expectedStarts = 1
                        let restored = try route(root, pid: pid, project: project, scope: scope, resume: checkedSID)
                        featurePassed = restored && featurePassed
                        scopeVerdict = featurePassed ? "PASS" : "FAIL_RECEIVER_WITH_PRESERVED_SID"
                        chat.stop(); try await until("cold restored child closed") { closed(root, pid) }
                        if restored && chat.checkScopeID == scope {
                            start(chat, executable: executable, context: context, resume: nil)
                            let reconnect = try await delivered(chat, root: root, count: 2, sid: checkedSID)
                            expectedStarts = 2
                            featurePassed = try route(root, pid: reconnect, project: project, scope: scope, resume: "") && featurePassed
                            chat.stop(); try await until("same-controller reconnect closed") { closed(root, reconnect) }
                            let before = launches(root).count, generation = chat.generation
                            start(chat, executable: executable, context: context, resume: checkedSID, privacy: .incognito)
                            let refused = launches(root).count == before && !chat.isRunning && chat.generation == generation
                                && chat.lastError?.contains("cannot resume outside its workspace") == true
                            XCTAssertTrue(refused, "CHAT_CHECK_FRESH_PRIVATE_RESUME_NOT_REFUSED")
                            featurePassed = refused && featurePassed
                            if !refused { throw Invalid(message: "private refusal control failed; stop and reconcile its owned child") }
                        } else { featurePassed = false }
                    }
                }
                // Explicit post-verdict detachment is the only cold scope setter.
                chat.checkScopeID = nil
                let before = launches(root).count
                start(chat, executable: executable, context: context, resume: nil)
                let ordinary = try await delivered(chat, root: root, count: before + 1, sid: ordinarySID)
                expectedStarts += 1
                featurePassed = try route(root, pid: ordinary, project: project, scope: "", resume: "") && featurePassed
                try await until("ordinary SID saved separately") {
                    ChatLiveSessionPrefs.id(for: project, agent: context.agent, preferenceKey: preference) == ordinarySID
                }
                if baseline == "PASS" {
                    let old = ChatCheckScopePrefs.resolve(context: context, sessionID: checkedSID)
                    XCTAssertEqual(old, .scope(scope), "CHAT_CHECK_FRESH_ARCHIVED_CHECKED_SCOPE_LOST")
                    featurePassed = old == .scope(scope) && featurePassed
                }
                let ordinaryScope = ChatCheckScopePrefs.resolve(context: context, sessionID: ordinarySID)
                XCTAssertEqual(ordinaryScope, .ordinary, "CHAT_CHECK_FRESH_ORDINARY_SCOPE_CONTAMINATION")
                featurePassed = ordinaryScope == .ordinary && featurePassed
                chat.stop(); try await until("ordinary child closed") { closed(root, ordinary) }
            }
            let count = launches(root).count
            XCTAssertEqual(count, expectedStarts, "INSTRUMENT_INVALID: extra unexplained fake chat start")
            featurePassed = featurePassed && count == (phase == "warm" ? 1 : 3)
            for pid in launches(root) {
                XCTAssertFalse(FileManager.default.fileExists(atPath: root.appendingPathComponent("\(pid).stdin").path), "INSTRUMENT_INVALID: prompt sent")
                XCTAssertEqual(try field(root, pid, "exit"), "0", "INSTRUMENT_INVALID: fake child nonzero exit")
            }
            completed = true
        } catch { primaryError = error }
        chat.stop(); registry.closeChatTab(namespace: namespace)
        var closedAll = false
        do { try await until("all phase fake children closed") { allClosed(root) }; closedAll = true }
        catch { if primaryError == nil { primaryError = Invalid(message: "phase child closure unknown") } }
        XCTAssertTrue(closedAll, "INSTRUMENT_INVALID: child closure unknown; preserve evidence")
        try write(PhaseResult(identity: me, completed: completed, featurePassed: featurePassed && primaryError == nil && completed,
                              allClosed: closedAll, chatStarts: launches(root).count,
                              preferenceBaseline: baseline, scopeRestoration: scopeVerdict), to: root.appendingPathComponent("phase-result.json"))
        if let primaryError { throw primaryError }
    }
}
