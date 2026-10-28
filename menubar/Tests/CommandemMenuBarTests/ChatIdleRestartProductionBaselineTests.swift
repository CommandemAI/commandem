import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Untreated production start/hello/ready/stdin; no provider or pending-flag mirror.
@MainActor
final class ChatIdleRestartProductionBaselineTests: XCTestCase {
    private enum Invalid: Error { case admission }
    private var root: URL!
    private var script: URL!
    private var preferences: AppTestDriverOwnedPreferences!
    private var previousJournal: URL?
    private var chat: CommandemChat!
    private var joined = false
    private var installed = false
    private let session = "synthetic-idle-restart-" + UUID().uuidString.lowercased()
    private var project: String!

    private func require(_ condition: @autoclosure () -> Bool, _ fact: String,
                         file: StaticString = #filePath, line: UInt = #line) throws {
        guard condition() else {
            XCTFail("INSTRUMENT_INVALID: " + fact, file: file, line: line)
            throw Invalid.admission
        }
    }

    override func setUpWithError() throws {
        try super.setUpWithError()
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_IDLE_RESTART_BASELINE_ROOT"] else {
            throw XCTSkip("Opt-in private idle-restart fixture requires COMMANDEM_IDLE_RESTART_BASELINE_ROOT")
        }
        let base = URL(fileURLWithPath: raw).standardizedFileURL
        // Failure facts only: this log does not itself admit any path.
        let resolvedBase = base.resolvingSymlinksInPath().path
        let rawHasOwnedPrefix = raw.hasPrefix("/private/var/tmp/cma-assembled-")
        var rawRoot = stat(), standardizedRoot = stat(), resolvedRoot = stat()
        let rawStatus = rawHasOwnedPrefix ? Darwin.lstat(raw, &rawRoot) : -1
        let standardizedStatus = rawHasOwnedPrefix ? Darwin.lstat(base.path, &standardizedRoot) : -1
        let resolvedStatus = rawHasOwnedPrefix ? Darwin.lstat(resolvedBase, &resolvedRoot) : -1
        let sameInode = rawStatus == 0 && standardizedStatus == 0 && resolvedStatus == 0
            && rawRoot.st_dev == standardizedRoot.st_dev && rawRoot.st_ino == standardizedRoot.st_ino
            && rawRoot.st_dev == resolvedRoot.st_dev && rawRoot.st_ino == resolvedRoot.st_ino
        let rootFacts: [String: Any] = [
            "raw": raw, "standardized": base.path, "resolved": resolvedBase,
            "raw_prefix": rawHasOwnedPrefix,
            "standardized_prefix": base.path.hasPrefix("/private/var/tmp/cma-assembled-"),
            "raw_equals_standardized": raw == base.path,
            "standardized_equals_resolved": base.path == resolvedBase,
            "raw_lstat": rawStatus, "standardized_lstat": standardizedStatus,
            "resolved_lstat": resolvedStatus, "same_inode": sameInode]
        let factsJSON = try JSONSerialization.data(withJSONObject: rootFacts, options: [.sortedKeys])
        print("IDLE_RESTART_ROOT_FACTS " + String(decoding: factsJSON, as: UTF8.self))
        let rootToken = String(raw.dropFirst("/private/var/tmp/cma-assembled-".count))
        let exactLogicalRoot = String(raw.dropFirst("/private".count))
        try require(rawHasOwnedPrefix && !rootToken.isEmpty && !rootToken.contains("/")
                    && rootToken != "." && rootToken != ".."
                    && (base.path == raw || base.path == exactLogicalRoot)
                    && base.path == resolvedBase
                    && rawStatus == 0 && standardizedStatus == 0 && resolvedStatus == 0 && sameInode,
                    "physical owned root or exact OS alias")
        let attributes = try FileManager.default.attributesOfItem(atPath: base.path)
        try require(attributes[.type] as? FileAttributeType == .typeDirectory
            && (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid()
            && (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700, "root ownership/mode")
        let home = base.appendingPathComponent("home").path
        let support = base.appendingPathComponent("state/commandem").path
        func resolved(_ path: String?) -> String? {
            path.map { URL(fileURLWithPath: $0).resolvingSymlinksInPath().path }
        }
        try require([env["HOME"], env["CFFIXED_USER_HOME"], NSHomeDirectory(),
                     FileManager.default.homeDirectoryForCurrentUser.path].allSatisfy { resolved($0) == home },
                    "all home aliases admitted")
        try require(["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
            .allSatisfy { resolved(env[$0]) == support }, "all support aliases admitted")
        try require(["COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"]
            .allSatisfy { env[$0] == "/usr/bin/false" }
            && env["COMMANDEM_AGENT_RUN"]?.isEmpty != false
            && env["COMMANDEM_PLUGIN"]?.isEmpty != false, "real providers disabled")
        let marker = base.appendingPathComponent("LIMIT_RESUME_ASSEMBLED_ADMISSION")
        let markerAttributes = try FileManager.default.attributesOfItem(atPath: marker.path)
        try require(marker.path == marker.resolvingSymlinksInPath().path
            && markerAttributes[.type] as? FileAttributeType == .typeRegular
            && (markerAttributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid()
            && (markerAttributes[.posixPermissions] as? NSNumber)?.intValue == 0o600,
                    "owned marker identity")
        let markerText = try String(contentsOf: marker, encoding: .utf8)
        try require(markerText == "synthetic-owned-pane-settings-capture-only\n",
                    "owned marker contents")
        root = base.appendingPathComponent("idle-case-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        project = "synthetic-idle-" + UUID().uuidString.lowercased()
        preferences = try AppTestDriverOwnedPreferences(root: root)
        try preferences.installHook()
        previousJournal = InteractionEventJournal.pathOverride
        installed = true
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        let defaults = preferences.defaults
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        defaults.set(false, forKey: ChatLifecyclePrefs.sendAtResetKey)
        defaults.set(false, forKey: "commandem.chatSuggestions")
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        ChatAutoContinuePrefs.setDefaultOn(false)
        ChatAutoContinuePrefs.setArmed(true, for: project)
        defaults.set("current", forKey: ChatAutoContinuePrefs.restartModeKey)
        chat = CommandemChat()
        try require(!KillSentinel.active, "owned kill sentinel is inactive")
    }

    override func tearDown() async throws {
        let pid = chat?.processIdentifierForTesting
        if let chat {
            chat.autoContinue = false
            chat.stop() // only this fixture's process, including an INVALID attempt
        }
        if !joined, let pid {
            let absent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                errno = 0
                return Darwin.kill(pid, 0) == -1 && errno == ESRCH
            }, object: nil)
            await fulfillment(of: [absent], timeout: 2)
            errno = 0
            joined = Darwin.kill(pid, 0) == -1 && errno == ESRCH
        } else if pid == nil { joined = true }
        if installed {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
        }
        if installed, let preferences, joined {
            XCTAssertTrue(preferences.restoreHookAfterCleanup(), "INSTRUMENT_INVALID: restore owned hook")
            XCTAssertTrue(preferences.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true),
                          "INSTRUMENT_INVALID: cleanup owned suite")
        }
        XCTAssertTrue(joined, "INSTRUMENT_INVALID: cleanup could not join owned receiver")
        // No directory deletion: preserve all fake receipts for the carrier.
        try await super.tearDown()
    }

    private func makeReceiver(completed: Bool) throws {
        script = root.appendingPathComponent("fake-commandem")
        let escaped = root.path.replacingOccurrences(of: "'", with: "'\\''")
        let history = completed ? """
        printf '%s\\n' '{"event":"message","role":"user","text":"Finish the synthetic task.","historical":true}'
        printf '%s\\n' '{"event":"message","role":"assistant","text":"Nothing left to do.","historical":true}'
        """ : ""
        let body = """
        #!/bin/bash
        umask 077
        [ "$1" = chat ] || { printf '%s\\n' '{}'; exit 0; }
        root='\(escaped)'
        printf '%s\\n' "$@" > "$root/argv"
        printf '%s\\n' "$$" > "$root/pid"
        : > "$root/frames.jsonl"
        printf '%s\\n' '{"event":"hello","provider":"claude","account":"default","resumed":"\(session)","capabilities":["steer"]}'
        printf '%s\\n' '{"event":"session","session_id":"\(session)"}'
        \(history)
        SECONDS=0
        printf '%s\\n' '{"event":"ready"}'
        count=0
        while [ "$SECONDS" -lt 6 ]; do
          remaining=$((6 - SECONDS))
          line=''
          if IFS= read -r -t "$remaining" line; then
            printf '%s\\n' "$line" >> "$root/frames.jsonl"
            count=$((count + 1))
          else
            [ -z "$line" ] || { printf '%s\\n' partial > "$root/termination"; exit 21; }
            [ "$SECONDS" -ge 6 ] || { printf '%s\\n' early-eof > "$root/termination"; exit 22; }
            break
          fi
        done
        printf '%s\\n' "timeout:$SECONDS:$count" > "$root/termination"
        exit 0
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
    }

    private func frames() throws -> [String] {
        let bytes = try Data(contentsOf: root.appendingPathComponent("frames.jsonl"))
        try require(bytes.isEmpty || bytes.last == 10, "complete stdin frames")
        return try bytes.split(separator: 10).map { line in
            let object = try JSONSerialization.jsonObject(with: Data(line)) as? [String: Any]
            guard let text = object?["text"] as? String else {
                XCTFail("INSTRUMENT_INVALID: non-text stdin frame")
                throw Invalid.admission
            }
            return text
        }
    }

    private func observe(_ launch: () throws -> Void, completed: Bool) async throws -> [String] {
        let ready = expectation(description: "real provider ready")
        let eof = expectation(description: "finite real pipe EOF")
        var readyAt: TimeInterval?
        var eofAt: TimeInterval?
        chat.mentionEvent = { event in
            if event == "ready", readyAt == nil { readyAt = ProcessInfo.processInfo.systemUptime; ready.fulfill() }
            if event == "eof", eofAt == nil { eofAt = ProcessInfo.processInfo.systemUptime; eof.fulfill() }
        }
        let began = ProcessInfo.processInfo.systemUptime
        try launch()
        await fulfillment(of: [ready], timeout: 2)
        try require(readyAt != nil && readyAt! - began <= 2 && chat.connected && !chat.loading && chat.isRunning,
                    "actual hello/ready admitted within two seconds")
        let pid = try XCTUnwrap(chat.processIdentifierForTesting, "INSTRUMENT_INVALID: real PID")
        let receiverPID = try String(contentsOf: root.appendingPathComponent("pid"), encoding: .utf8)
        try require(receiverPID.trimmingCharacters(in: .whitespacesAndNewlines) == String(pid), "receiver exact PID")
        let argv = try String(contentsOf: root.appendingPathComponent("argv"), encoding: .utf8)
            .split(separator: "\n").map(String.init)
        try require(argv.first == "chat" && argv.last == project
            && argv.contains("--resume") && argv.contains(session) && argv.contains("claude"), "actual start argv")
        try require(chat.sessionID == session && chat.autoContinue && chat.quotaHold == nil
            && chat.heldCount == 0 && chat.pendingResend == nil, "real ready state")
        if completed {
            try require(chat.messages.contains { $0.role == "assistant" && $0.historical && $0.text == "Nothing left to do." },
                        "completed history delivered through real replay")
        }
        let checkpoint = expectation(description: "main actor beyond 1.5s restart callback")
        DispatchQueue.main.asyncAfter(deadline: .now() + 4) { checkpoint.fulfill() }
        await fulfillment(of: [checkpoint], timeout: 4.5)
        let checkpointAt = ProcessInfo.processInfo.systemUptime
        try require(chat.isRunning && checkpointAt - readyAt! >= 4 && checkpointAt - readyAt! <= 4.75,
                    "same receiver live at bounded callback checkpoint")
        let beforeQuietTail = try frames()
        await fulfillment(of: [eof], timeout: 4)
        try require(eofAt != nil && eofAt! - checkpointAt >= 1 && eofAt! - began <= 9,
                    "at least one-second finite quiet tail observed")
        let absent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            errno = 0
            return Darwin.kill(pid, 0) == -1 && errno == ESRCH
        }, object: nil)
        await fulfillment(of: [absent], timeout: 2)
        errno = 0
        try require(Darwin.kill(pid, 0) == -1 && errno == ESRCH && !chat.isRunning,
                    "owned finite receiver naturally reaped")
        joined = true
        let receipt = try String(contentsOf: root.appendingPathComponent("termination"), encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines).split(separator: ":")
        let final = try frames()
        try require(receipt.count == 3 && receipt[0] == "timeout"
            && (Int(receipt[1]) ?? 0) >= 6 && Int(receipt[2]) == final.count, "natural finite timeout receipt")
        try require(final == beforeQuietTail, "no missed late stdin frame during quiet tail")
        print("IDLE_RESTART_BASELINE admitted=true receiver_joined=true frame_count=\(final.count)")
        return final
    }

    func testCompletedIdleResumeDoesNotManufactureUserTurn() async throws {
        try makeReceiver(completed: true)
        let received = try await observe({
            try self.require(self.chat.heldCount == 0 && self.chat.pendingResend == nil && self.chat.quotaHold == nil,
                             "completed idle has no held/resend/interruption")
            self.chat.start(commandemPath: self.script.path, project: self.project, mode: "default",
                            resume: self.session, agent: "claude")
        }, completed: true)
        try require(received.allSatisfy { $0 == CommandemChat.autoContinuePrompt }, "exact static unwanted prompt")
        XCTAssertTrue(received.isEmpty, "IDLE_COMPLETED_RESTART_MANUFACTURED_TURN")
    }

    func testEmptyIdleResumeDoesNotManufactureUserTurn() async throws {
        try makeReceiver(completed: false)
        let received = try await observe({
            try self.require(self.chat.messages.isEmpty && self.chat.heldCount == 0
                && self.chat.pendingResend == nil && self.chat.quotaHold == nil, "empty idle initial state")
            self.chat.start(commandemPath: self.script.path, project: self.project, mode: "default",
                            resume: self.session, agent: "claude")
        }, completed: false)
        try require(received.allSatisfy { $0 == CommandemChat.autoContinuePrompt }, "exact static unwanted prompt")
        XCTAssertTrue(received.isEmpty, "IDLE_EMPTY_RESTART_MANUFACTURED_TURN")
    }

    func testTypedHeldDispatchWritesOnlyTheHeldPayload() async throws {
        preferences.defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        try makeReceiver(completed: false)
        let payload = "synthetic typed follow-up after a provider limit"
        chat.setLastStartArgsForTesting(commandemPath: script.path, project: project, agent: "claude")
        chat.setSessionIDForTesting(session)
        chat.enterQuotaHold(kind: .limit, raw: "Synthetic usage limit.", midTurn: false)
        chat.send(payload)
        try require(chat.quotaHold?.midTurn == false && chat.heldCount == 1
            && chat.pendingResend == nil && !chat.isRunning, "actual typed message held before restart")
        let received = try await observe({ self.chat.releaseQuotaHold(dispatch: true) }, completed: false)
        XCTAssertEqual(received, [payload], "HELD_RESTART_MUST_WRITE_EXACT_TYPED_PAYLOAD_ONCE")
    }

    // New contract only: old baseline methods and their two-second ready
    // admission remain byte-for-byte unchanged above.
    private func observeDelayedReadyReplay(unfinished: Bool) async throws {
        try require(ProcessInfo.processInfo.environment["COMMANDEM_CHAT_TIMING"] == "1",
                    "closed matching child enables existing timing diagnostic")
        preferences.defaults.set(180.0, forKey: CommandemChat.autoContinueDelayKey)
        let goal = "Finish the synthetic multi-step task."
        let tail = unfinished ? "Completed step one of three. Next I will add the remaining cases." : "Nothing left to do."
        try makeReceiver(completed: false)
        let original = try String(contentsOf: script, encoding: .utf8)
        let readyBoundary = "SECONDS=0\nprintf '%s\\n' '{\"event\":\"ready\"}'"
        try require(original.components(separatedBy: readyBoundary).count == 2, "unique owned receiver ready boundary")
        let delayed = """
        /bin/sleep 2
        printf '%s\\n' '{"event":"message","role":"user","text":"\(goal)","historical":true}'
        printf '%s\\n' '{"event":"message","role":"assistant","text":"\(tail)","historical":true}'
        SECONDS=0
        printf '%s\\n' '{"event":"ready"}'
        printf '%s\\n' '{"event":"ready"}'
        """
        try original.replacingOccurrences(of: readyBoundary, with: delayed)
            .write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        let ready = expectation(description: "late real provider ready")
        let eof = expectation(description: "late finite real pipe EOF")
        var readyAt: TimeInterval?
        var eofAt: TimeInterval?
        var readyCount = 0
        chat.mentionEvent = { event in
            if event == "ready" {
                readyCount += 1
                if readyAt == nil { readyAt = ProcessInfo.processInfo.systemUptime; ready.fulfill() }
            }
            if event == "eof", eofAt == nil { eofAt = ProcessInfo.processInfo.systemUptime; eof.fulfill() }
        }
        let began = ProcessInfo.processInfo.systemUptime
        chat.start(commandemPath: script.path, project: project, mode: "default", resume: session, agent: "claude")
        await fulfillment(of: [ready], timeout: 4)
        try require(readyAt != nil && readyAt! - began >= 2 && readyAt! - began <= 4,
                    "late history/ready delivered after two seconds within four seconds")
        let pid = try XCTUnwrap(chat.processIdentifierForTesting, "INSTRUMENT_INVALID: late real PID")
        let receiverPID = try String(contentsOf: root.appendingPathComponent("pid"), encoding: .utf8)
        try require(receiverPID.trimmingCharacters(in: .whitespacesAndNewlines) == String(pid), "late receiver exact PID")
        let argv = try String(contentsOf: root.appendingPathComponent("argv"), encoding: .utf8)
            .split(separator: "\n").map(String.init)
        try require(argv.first == "chat" && argv.last == project && argv.contains("--resume")
                    && argv.contains(session) && argv.contains("claude"), "late actual start argv")
        try require(chat.connected && !chat.loading && chat.isRunning && chat.sessionID == session
                    && chat.autoContinue && chat.quotaHold == nil && chat.heldCount == 0
                    && chat.pendingResend == nil, "late actual ready state")
        try require(chat.messages.contains { $0.role == "user" && $0.historical && $0.text == goal }
                    && chat.messages.contains { $0.role == "assistant" && $0.historical && $0.text == tail }
                    && ContinuationPrompt.goalFrom(chat.messages) == goal
                    && ContinuationPrompt.lastAssistantText(chat.messages) == tail, "late exact goal/tail replay")
        let budget = chat.autoContinueCap
        XCTAssertEqual(chat.autoContinueRemaining, budget, "LATE_READY_RESTART_MUST_NOT_SPEND_BUDGET")
        let checkpoint = expectation(description: "late main actor callback checkpoint")
        DispatchQueue.main.asyncAfter(deadline: .now() + 4) { checkpoint.fulfill() }
        await fulfillment(of: [checkpoint], timeout: 4.5)
        let checkpointAt = ProcessInfo.processInfo.systemUptime
        try require(chat.isRunning && chat.processIdentifierForTesting == pid && readyCount == 2
                    && checkpointAt - readyAt! >= 4 && checkpointAt - readyAt! <= 4.75,
                    "duplicate ready consumed once while exact receiver remains live at checkpoint")
        let beforeQuietTail = try frames()
        XCTAssertEqual(chat.autoContinueRemaining, budget, "LATE_READY_RESTART_MUST_NOT_SPEND_BUDGET")
        await fulfillment(of: [eof], timeout: 4)
        try require(eofAt != nil && eofAt! - checkpointAt >= 1 && eofAt! - began <= 11,
                    "late at least one-second finite quiet tail observed")
        let absent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            errno = 0
            return Darwin.kill(pid, 0) == -1 && errno == ESRCH
        }, object: nil)
        await fulfillment(of: [absent], timeout: 2)
        errno = 0
        try require(Darwin.kill(pid, 0) == -1 && errno == ESRCH && !chat.isRunning,
                    "late owned finite receiver naturally reaped")
        joined = true
        let receipt = try String(contentsOf: root.appendingPathComponent("termination"), encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines).split(separator: ":")
        let final = try frames()
        try require(receipt.count == 3 && receipt[0] == "timeout"
                    && (Int(receipt[1]) ?? 0) >= 6 && Int(receipt[2]) == final.count,
                    "late natural finite timeout receipt")
        try require(final == beforeQuietTail, "late no missed stdin frame during quiet tail")
        XCTAssertTrue(final.isEmpty, "LATE_READY_RESTART_MUST_WAIT_FOR_NORMAL_IDLE_WINDOW")
        XCTAssertEqual(chat.autoContinueRemaining, budget, "LATE_READY_RESTART_MUST_NOT_SPEND_BUDGET")
        print("IDLE_RESTART_LATE_READY admitted=true receiver_joined=true unfinished=\(unfinished) duplicate_ready_count=\(readyCount) frame_count=\(final.count)")
    }

    func testLateReadyUnfinishedResumeArmsNormalIdleOnceWithoutImmediateTurn() async throws {
        try await observeDelayedReadyReplay(unfinished: true)
    }

    func testLateReadyCompletedResumeDoesNotArmOrManufactureTurn() async throws {
        try await observeDelayedReadyReplay(unfinished: false)
    }
}
