import AppKit
import CryptoKit
import SwiftUI
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Owned capture backing surface; the transparent production text view paints above it.
@MainActor
private final class AutomaticReasonCaptureCanvas: NSView {
    override var isOpaque: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        effectiveAppearance.performAsCurrentDrawingAppearance {
            NSColor.windowBackgroundColor.setFill()
            dirtyRect.fill()
        }
    }
}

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
        while [ "$SECONDS" -lt 7 ]; do
          remaining=$((7 - SECONDS))
          line=''
          if IFS= read -r -t "$remaining" line; then
            printf '%s\\n' "$line" >> "$root/frames.jsonl"
            count=$((count + 1))
          else
            [ -z "$line" ] || { printf '%s\\n' partial > "$root/termination"; exit 21; }
            [ "$SECONDS" -ge 7 ] || { printf '%s\\n' early-eof > "$root/termination"; exit 22; }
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

    private func observe(_ launch: () throws -> Void, completed: Bool, expectResume: Bool = true) async throws -> [String] {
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
        let resumeMatches = expectResume
            ? argv.contains("--resume") && argv.contains(session)
            : !argv.contains("--resume") && !argv.contains(session)
        try require(argv.first == "chat" && argv.last == project
            && resumeMatches && argv.contains("claude"), "actual start argv")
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

    // Separate actual-writer contract: original restart cases/helpers above
    // retain their exact source and admission bounds.
    private func observeContextOverflowWriter(completed: Bool, typedPayload: String?) async throws {
        ChatAutoContinuePrefs.setArmed(false, for: project)
        preferences.defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        chat.autoContinue = false
        script = root.appendingPathComponent("fake-overflow-commandem")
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
        launch=0
        [ ! -f "$root/overflow-launch-count" ] || launch=$(cat "$root/overflow-launch-count")
        launch=$((launch + 1))
        printf '%s\\n' "$launch" > "$root/overflow-launch-count"
        [ "$launch" -le 2 ] || { printf '%s\\n' '{"event":"error","message":"INSTRUMENT_INVALID: third overflow receiver"}'; exit 23; }
        run="$root/overflow-run-$launch"
        mkdir -m 700 "$run" || exit 24
        printf '%s\\n' "$@" > "$run/argv"
        printf '%s\\n' "$$" > "$run/pid"
        printf '%s\\n' "${COMMANDEM_CHAT_NO_SEED-}" > "$run/no-seed-env"
        : > "$run/frames.jsonl"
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
            printf '%s\\n' "$line" >> "$run/frames.jsonl"
            count=$((count + 1))
            if [ "$count" -eq 1 ]; then
              printf '%s\\n' '{"event":"thinking","text":"Synthetic owned receiver acknowledged its first frame."}'
            fi
          else
            [ -z "$line" ] || { printf '%s\\n' partial > "$run/termination"; exit 21; }
            [ "$SECONDS" -ge 6 ] || { printf '%s\\n' early-eof > "$run/termination"; exit 22; }
            break
          fi
        done
        printf '%s\\n' "timeout:$SECONDS:$count" > "$run/termination"
        exit 0
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        let firstReady = expectation(description: "overflow actual initial ready")
        let eof = expectation(description: "overflow active finite receiver EOF")
        let firstAck = typedPayload == nil ? nil : expectation(description: "overflow first actual frame acknowledged")
        let retryAck = typedPayload == nil ? nil : expectation(description: "overflow retry actual frame acknowledged")
        var readyCount = 0
        var firstReadyAt: TimeInterval?
        var firstAckSeen = false
        var retryAckSeen = false
        var eofAt: TimeInterval?
        chat.mentionEvent = { event in
            if event == "ready" {
                readyCount += 1
                if readyCount == 1 {
                    firstReadyAt = ProcessInfo.processInfo.systemUptime
                    firstReady.fulfill()
                }
            }
            if event == "thinking", typedPayload != nil {
                if readyCount == 1 && !firstAckSeen { firstAckSeen = true; firstAck?.fulfill() }
                if readyCount == 2 && !retryAckSeen { retryAckSeen = true; retryAck?.fulfill() }
            }
            if event == "eof", eofAt == nil {
                eofAt = ProcessInfo.processInfo.systemUptime
                eof.fulfill()
            }
        }
        let began = ProcessInfo.processInfo.systemUptime
        chat.start(commandemPath: script.path, project: project, mode: "default",
                   resume: session, agent: "claude")
        await fulfillment(of: [firstReady], timeout: 2)
        try require(readyCount == 1 && chat.connected && !chat.loading && chat.isRunning
                    && chat.sessionID == session && !chat.autoContinue, "actual overflow receiver initial ready")
        let firstPID = try XCTUnwrap(chat.processIdentifierForTesting, "INSTRUMENT_INVALID: overflow first PID")
        try require(chat.heldCount == 0 && chat.pendingResend == nil && chat.quotaHold == nil
                    && chat.pendingConfirm == nil && chat.pendingPlan == nil, "no prior pending overflow payload")
        if completed {
            try require(chat.messages.contains { $0.role == "assistant" && $0.historical && $0.text == "Nothing left to do." },
                        "completed overflow history actually replayed")
        } else {
            try require(chat.messages.isEmpty, "empty overflow initial history")
        }
        if let typedPayload, let firstAck {
            chat.sendOwnerMessage(typedPayload)
            await fulfillment(of: [firstAck], timeout: 2)
            try require(firstAckSeen && chat.busy, "real first frame acknowledged while turn in flight")
        } else {
            try require(!chat.busy, "idle overflow without an in-flight turn")
        }
        let error = Data(#"{"event":"error","message":"Prompt is too long"}"#.utf8)
        chat.handle(error) // existing decoder, after actual ready / actual writer ACK
        if typedPayload != nil, let retryAck {
            await fulfillment(of: [retryAck], timeout: 2)
            try require(retryAckSeen && readyCount == 2 && chat.busy, "real resumed retry frame acknowledged")
            XCTAssertEqual(chat.contextOverflowRetries, 1, "OVERFLOW_INFLIGHT_RETRY_MUST_BE_BOUNDED_ONCE")
            chat.handle(error) // same overflow at the retry cap must not create a third receiver
        }
        await fulfillment(of: [eof], timeout: 10)
        if completed && typedPayload == nil {
            let observedAt = ProcessInfo.processInfo.systemUptime
            let facts: [String: Any] = [
                "schema": 1, "phase": "after_finite_eof_wait_before_assertion",
                "began": began, "observed_at": observedAt, "ready_count": readyCount,
                "first_ready_at": firstReadyAt.map { $0 as Any } ?? NSNull(),
                "eof_at": eofAt.map { $0 as Any } ?? NSNull(),
                "eof_minus_began": eofAt.map { ($0 - began) as Any } ?? NSNull(),
                "observed_minus_began": observedAt - began,
                "is_running": chat.isRunning, "first_pid": Int(firstPID),
                "current_pid": chat.processIdentifierForTesting.map { Int($0) as Any } ?? NSNull()]
            let encoded = try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys])
            print("OVERFLOW_EOF_FAILURE_FACTS " + String(decoding: encoded, as: UTF8.self))
        }
        try require(eofAt != nil && eofAt! - began <= 12 && !chat.isRunning,
                    "overflow active receiver finite EOF observed")
        let launchesText = try String(contentsOf: root.appendingPathComponent("overflow-launch-count"), encoding: .utf8)
        let launches = try XCTUnwrap(Int(launchesText.trimmingCharacters(in: .whitespacesAndNewlines)))
        try require((1...2).contains(launches) && readyCount == launches, "bounded exact receiver generations")
        var allFrames: [[String]] = []
        var pids: [pid_t] = []
        var noSeedRetry = false
        for i in 1...launches {
            let run = root.appendingPathComponent("overflow-run-\(i)")
            let pidText = try String(contentsOf: run.appendingPathComponent("pid"), encoding: .utf8)
            let pid = try XCTUnwrap(Int32(pidText.trimmingCharacters(in: .whitespacesAndNewlines)))
            pids.append(pid)
            if i == 1 { try require(pid == firstPID, "initial receiver exact PID") }
            let argv = try String(contentsOf: run.appendingPathComponent("argv"), encoding: .utf8)
                .split(separator: "\n").map(String.init)
            try require(argv.first == "chat" && argv.last == project && argv.contains("--resume")
                        && argv.contains(session) && argv.contains("claude"), "overflow real argv/session")
            let noSeedEnvironment = try String(contentsOf: run.appendingPathComponent("no-seed-env"), encoding: .utf8)
            if i == 1 { try require(noSeedEnvironment == "\n", "initial no-seed environment absent") }
            if i == 2 { noSeedRetry = noSeedEnvironment == "1\n"; try require(noSeedRetry, "actual retry no-seed environment delivered") }
            let bytes = try Data(contentsOf: run.appendingPathComponent("frames.jsonl"))
            try require(bytes.isEmpty || bytes.last == 10, "overflow whole frames")
            let texts: [String] = try bytes.split(separator: 10).map { row in
                let object = try JSONSerialization.jsonObject(with: Data(row)) as? [String: Any]
                guard let text = object?["text"] as? String else {
                    XCTFail("INSTRUMENT_INVALID: overflow non-text stdin frame")
                    throw Invalid.admission
                }
                return text
            }
            allFrames.append(texts)
        }
        let ownedPIDs = pids
        let allAbsent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            ownedPIDs.allSatisfy { pid in errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH }
        }, object: nil)
        await fulfillment(of: [allAbsent], timeout: 2)
        try require(pids.allSatisfy { pid in errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH },
                    "all owned overflow receiver generations joined")
        joined = true
        let terminal = try String(contentsOf: root.appendingPathComponent("overflow-run-\(launches)/termination"), encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines).split(separator: ":")
        try require(terminal.count == 3 && terminal[0] == "timeout" && (Int(terminal[1]) ?? 0) >= 6
                    && Int(terminal[2]) == allFrames.last?.count, "active receiver natural six-second receipt")
        let kind = typedPayload != nil ? "inflight" : (completed ? "completed" : "idle")
        print("OVERFLOW_WRITER_BASELINE admitted=true all_receivers_joined=true kind=\(kind) generations=\(launches) frame_count=\(allFrames.flatMap { $0 }.count) no_seed_retry=\(noSeedRetry)")
        if let typedPayload {
            XCTAssertEqual(launches, 2, "OVERFLOW_INFLIGHT_RETRY_MUST_RESTART_ONCE")
            XCTAssertEqual(allFrames, [[typedPayload], ["⟳ commandem automatic v1: context_retry\n\n" + typedPayload]], "OVERFLOW_INFLIGHT_RETRY_MUST_PRESERVE_EXACT_PAYLOAD_ONCE_WITH_EXPLICIT_REASON")
        } else if completed {
            XCTAssertTrue(allFrames.flatMap { $0 }.isEmpty, "OVERFLOW_COMPLETED_NO_PENDING_MUST_NOT_REPLAY_FINISHED_PROMPT")
        } else {
            XCTAssertTrue(allFrames.flatMap { $0 }.isEmpty, "OVERFLOW_IDLE_NO_PENDING_MUST_NOT_GENERATE_TURN")
        }
    }

    func testIdleContextOverflowDoesNotManufactureContinuationWithoutPendingTurn() async throws {
        try await observeContextOverflowWriter(completed: false, typedPayload: nil)
    }

    func testCompletedContextOverflowDoesNotReplayFinishedPromptWithoutPendingTurn() async throws {
        try await observeContextOverflowWriter(completed: true, typedPayload: nil)
    }

    func testRejectedInFlightContextOverflowRetriesExactPayloadOnceWithoutSeed() async throws {
        try await observeContextOverflowWriter(completed: false, typedPayload: "Continue the synthetic unfinished implementation.")
    }
}

// NEW known-origin carriage through the existing real held/start/ready writer.
extension ChatIdleRestartProductionBaselineTests {
    func testKnownOperatorReasonSurvivesHeldRestartAndActualReadyWrite() async throws {
        preferences.defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        try makeReceiver(completed: false)
        let payload = "[operator] Synthetic real queued work after the usage hold."
        chat.setLastStartArgsForTesting(commandemPath: script.path, project: project, agent: "claude")
        chat.setSessionIDForTesting(session)
        chat.enterQuotaHold(kind: .limit, raw: "Synthetic usage limit.", midTurn: false)
        chat.send(payload, automaticReason: .operatorNote)
        try require(chat.heldCount == 1 && !chat.isRunning && chat.pendingResend == nil,
                    "known-origin payload is really held before restart")
        let received = try await observe({ self.chat.releaseQuotaHold(dispatch: true) }, completed: false)
        XCTAssertEqual(received, ["⟳ commandem automatic v1: operator_note\n\n" + payload])
        let users = chat.messages.filter { $0.role == "user" && !$0.historical }
        XCTAssertEqual(users.count, 1)
        XCTAssertEqual(users.first?.automaticReason, .operatorNote)
    }
}

// NEW opt-in retained pixels, reusing this class's admitted owned root/prefs.
extension ChatIdleRestartProductionBaselineTests {
    func testAutomaticReasonRowAndDocumentRetainFourPrivateSenderOffPNGs() async throws {
        _ = NSApplication.shared
        let directory = root.appendingPathComponent("captures", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let automatic = CommandemChat.ChatMessage(role: "user",
            text: "⟳ commandem automatic v1: operator_note\n\n[operator] Review the synthetic queued work.",
            automaticReason: .operatorNote)
        let owner = CommandemChat.ChatMessage(role: "user", text: "Owner instruction remains ordinary.")
        let assistant = CommandemChat.ChatMessage(role: "assistant",
            text: "⟳ commandem automatic v1: operator_note\n\nAssistant literal marker body.", historical: true)
        let messages = [automatic, owner, assistant]
        let size = CGSize(width: 680, height: 420)
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        var records: [[String: Any]] = []
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            for renderer in ["row", "document"] {
                let view: NSView
                if renderer == "row" {
                    let content = VStack(alignment: .leading, spacing: 18) {
                        ForEach(messages) { message in
                            ChatMessageRow(message: message, bubbleColorName: "Blue",
                                fontDesignName: "System", fontSizeName: "Medium", busy: false,
                                toolExpanded: false, userIndex: nil, showSenderHeader: false, actions: actions)
                        }
                    }
                    .padding(20)
                    .frame(width: size.width, height: size.height, alignment: .topLeading)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .environment(\.colorScheme, dark ? .dark : .light)
                    .defaultAppStorage(preferences.defaults)
                    view = NSHostingView(rootView: content)
                } else {
                    // Same TextKit-1 storage/layout/container/view stack as production makeNSView.
                    let storage = NSTextStorage()
                    let layout = BubbleLayoutManager()
                    let container = NSTextContainer(size: NSSize(width: size.width - 40,
                        height: CGFloat.greatestFiniteMagnitude))
                    container.widthTracksTextView = true
                    container.lineFragmentPadding = 0
                    storage.addLayoutManager(layout)
                    layout.addTextContainer(container)
                    let text = TranscriptTextView(frame: CGRect(x: 20, y: 20,
                        width: size.width - 40, height: size.height - 40), textContainer: container)
                    text.isEditable = false
                    text.isSelectable = true
                    text.drawsBackground = false
                    text.linkTextAttributes = [.cursor: NSCursor.pointingHand]
                    text.textContainerInset = .zero
                    text.isVerticallyResizable = true
                    text.isHorizontallyResizable = false
                    text.autoresizingMask = []
                    var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
                    style.showSender = false
                    layout.bubbleRadius = style.bubbleRadius
                    appearance.performAsCurrentDrawingAppearance {
                        let document = NSMutableAttributedString(string: "")
                        for message in messages { document.append(TranscriptDoc.fragment(message, style: style)) }
                        storage.setAttributedString(document)
                    }
                    layout.ensureLayout(for: container)
                    let canvas = AutomaticReasonCaptureCanvas(frame: CGRect(origin: .zero, size: size))
                    canvas.addSubview(text)
                    view = canvas
                }
                view.appearance = appearance
                view.frame = CGRect(origin: .zero, size: size)
                let window = NSWindow(contentRect: CGRect(x: -10000, y: -10000,
                    width: size.width, height: size.height), styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.isRestorable = false
                window.appearance = appearance
                window.contentView = view
                defer { window.orderOut(nil); window.contentView = nil; window.close() }
                window.initialFirstResponder = nil
                window.setIsVisible(true)
                window.makeFirstResponder(nil)
                await Task.yield()
                view.layoutSubtreeIfNeeded()
                view.displayIfNeeded()
                let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds),
                                           "INSTRUMENT_INVALID: private capture bitmap")
                view.cacheDisplay(in: view.bounds, to: bitmap)
                let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]),
                                        "INSTRUMENT_INVALID: private PNG encoding")
                try require(bitmap.pixelsWide >= Int(size.width) && bitmap.pixelsHigh >= Int(size.height)
                            && png.count > 2000, "complete nontrivial private PNG")
                let name = "automatic-reason-\(renderer)-\(dark ? "dark" : "light").png"
                let file = directory.appendingPathComponent(name)
                try png.write(to: file, options: .withoutOverwriting)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
                records.append(["file": name, "renderer": renderer, "dark": dark,
                    "width": bitmap.pixelsWide, "height": bitmap.pixelsHigh, "bytes": png.count,
                    "showSender": false, "requiresVisualReview": true])
            }
        }
        try require(records.count == 4, "exact four retained current originals")
        let receipt: [String: Any] = ["schema": 1, "kind": "owned-automatic-reason-row-and-document",
            "state_pass": true, "capture_acceptance": false, "requiresVisualReview": true,
            "mainAppChrome": false, "providerExecution": false, "ownerPreferencesUsed": false,
            "captures": records]
        let manifest = directory.appendingPathComponent("CAPTURE-automatic-reasons.json")
        try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys, .prettyPrinted])
            .write(to: manifest, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: manifest.path)
    }
}

// NEW cross-language replay proof. Input bytes come only from the actual Go writer capture.
extension ChatIdleRestartProductionBaselineTests {
    func testActualSeededProviderWireReplayShowsReportedReasonAndOriginalInstruction() throws {
        enum WireRefusal: Error, Equatable { case hashDeclaration, file, metadata, bytes, hash }
        let expected = try XCTUnwrap(ProcessInfo.processInfo.environment["COMMANDEM_AUTOMATIC_REASON_SEEDED_WIRE_SHA256"],
                                    "INSTRUMENT_INVALID: bound actual Go wire SHA missing")
        func load(_ file: URL, expected: String) throws -> Data {
            guard expected.utf8.count == 64,
                  expected.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }) else {
                throw WireRefusal.hashDeclaration
            }
            let descriptor = Darwin.open(file.path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
            guard descriptor >= 0 else { throw WireRefusal.file }
            defer { Darwin.close(descriptor) }
            var before = stat()
            guard Darwin.fstat(descriptor, &before) == 0,
                  before.st_mode & 0o170000 == 0o100000, before.st_mode & 0o777 == 0o600,
                  before.st_uid == getuid(), before.st_nlink == 1,
                  before.st_size > 0, before.st_size <= 65536 else { throw WireRefusal.metadata }
            let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: false)
            let bytes = try handle.read(upToCount: 65537) ?? Data()
            var after = stat()
            guard Darwin.fstat(descriptor, &after) == 0,
                  after.st_dev == before.st_dev, after.st_ino == before.st_ino,
                  after.st_size == before.st_size, bytes.count == Int(before.st_size) else {
                throw WireRefusal.bytes
            }
            let actual = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
            guard actual == expected else { throw WireRefusal.hash }
            return bytes
        }
        let file = root.deletingLastPathComponent().appendingPathComponent("seeded-replay-wire.txt")
        let captured: Data
        do { captured = try load(file, expected: expected) }
        catch {
            XCTFail("INSTRUMENT_INVALID: bound actual Go wire read/hash refused: \(error)")
            throw error
        }
        let wire = try XCTUnwrap(String(data: captured, encoding: .utf8),
                                "INSTRUMENT_INVALID: captured actual provider wire UTF8")
        // These are source-known synthetic original instructions, never a constructed marker.
        let instruction = "Actual cross-language synthetic instruction."
        try require(wire.hasSuffix(instruction) && wire.contains("synthetic retained context"),
                    "actual Go seeded genuine instruction and context delivered")

        // Real captured bytes with a one-byte mutation must fail before any replay or UTF8 fallback.
        let tamperedFile = root.appendingPathComponent("seeded-wire-tampered.txt")
        var tampered = captured
        tampered[tampered.startIndex] ^= 1
        try tampered.write(to: tamperedFile, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: tamperedFile.path)
        XCTAssertThrowsError(try load(tamperedFile, expected: expected)) { error in
            XCTAssertEqual(error as? WireRefusal, .hash, "Tampered real capture must be hash-refused")
        }
        XCTAssertThrowsError(try load(root.appendingPathComponent("missing-seeded-wire.txt"), expected: expected)) { error in
            XCTAssertEqual(error as? WireRefusal, .file, "Missing real capture must be file-refused")
        }

        let event: [String: Any] = ["event": "message", "role": "user", "text": wire, "historical": true]
        chat.handle(try JSONSerialization.data(withJSONObject: event))
        chat.flushHistory()
        let users = chat.messages.filter { $0.role == "user" }
        try require(users.count == 1 && users[0].historical && users[0].text == wire,
                    "existing production replay preserves exact captured actual wire")
        let message = users[0]
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        style.showSender = false
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [message.id], expandedTools: [])
        let document = TranscriptDoc.build([message], style: style, newMarker: nil, policy: policy).string
        let caption = "Automatic · operator note (reported, unverified)"
        XCTAssertEqual(document.components(separatedBy: caption).count - 1, 1,
                       "ACTUAL_SEEDED_REPLAY_MUST_DISCLOSE_REPORTED_REASON_ONCE")
        XCTAssertTrue(document.contains(instruction), "ACTUAL_SEEDED_REPLAY_MUST_RETAIN_ORIGINAL_INSTRUCTION")
        XCTAssertTrue(document.contains("synthetic retained context"), "Actual carried context remains available")
        XCTAssertFalse(document.contains("… folded"), "Expanded replay does not hide the meaningful suffix")
        XCTAssertFalse(document.hasPrefix("● You"), "Reported automatic replay is not authenticated owner authorship")
        print("AUTOMATIC_REASON_SEEDED_REPLAY admitted=true sha256=\(expected) bytes=\(captured.count) user_count=1 tamper_refused=true missing_refused=true")
    }
}

// NEW quota-trigger disclosure baseline. All original private fixture helpers above are reused unchanged.
extension ChatIdleRestartProductionBaselineTests {
    private func prepareHeldReasonPayload(_ payload: String) throws {
        preferences.defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        try makeReceiver(completed: false)
        chat.setLastStartArgsForTesting(commandemPath: script.path, project: project, agent: "claude")
        chat.setSessionIDForTesting(session)
        chat.enterQuotaHold(kind: .limit, raw: "Synthetic reason-only usage limit.", midTurn: false)
        chat.send(payload)
        try require(chat.quotaHold?.midTurn == false && chat.heldCount == 1
            && chat.pendingResend == nil && !chat.isRunning,
                    "genuine owner payload held before reason-trigger release")
    }

    func testAutomaticQuotaResetHeldReleaseKeepsOwnerLabelWithHeldNote() async throws {
        let payload = "synthetic automatically released held owner payload"
        try prepareHeldReasonPayload(payload)
        chat.armSendAtReset(true)
        try require(chat.quotaHold?.sendAtReset == true, "private reset dispatch explicitly armed")
        let received = try await observe({ self.chat.fireLimitResetForTesting() }, completed: false)
        print("QUOTA_HELD_REASON_BASELINE kind=automatic admitted=true receivers_joined=1 frame_count=\(received.count)")
        // Owner decision 2026-11-28: an owner-typed message held at a limit keeps
        // the owner's label when released at reset; the transcript notes the hold.
        XCTAssertEqual(received, [payload], "QUOTA_HELD_OWNER_MESSAGE_KEEPS_OWNER_LABEL_AT_RESET")
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text.contains("held until the usage limit reset") },
                      "QUOTA_HELD_OWNER_MESSAGE_SHOWS_HELD_UNTIL_RESET_NOTE")
    }

    func testManualQuotaHeldReleaseRemainsExactOwnerPayload() async throws {
        let payload = "synthetic manually released held owner payload"
        try prepareHeldReasonPayload(payload)
        let received = try await observe({ self.chat.releaseQuotaHold(dispatch: true) }, completed: false)
        print("QUOTA_HELD_REASON_BASELINE kind=manual admitted=true receivers_joined=1 frame_count=\(received.count)")
        XCTAssertEqual(received, [payload], "QUOTA_MANUAL_HELD_RELEASE_MUST_REMAIN_OWNER")
    }

    func testConsumedAutomaticQuotaReleaseDoesNotLabelNextOwnerSend() async throws {
        let firstPayload = "synthetic reset-trigger payload before an ordinary owner send"
        try prepareHeldReasonPayload(firstPayload)
        chat.armSendAtReset(true)
        let first = try await observe({ self.chat.fireLimitResetForTesting() }, completed: false)
        // Untreated baseline expectation; matching must explicitly migrate only this first-frame equality.
        XCTAssertEqual(first, [firstPayload], "QUOTA_HELD_OWNER_MESSAGE_KEEPS_OWNER_LABEL_AT_RESET")
        try require(chat.heldCount == 0 && chat.quotaHold == nil && chat.pendingResend == nil && !chat.isRunning,
                    "first reset release consumed before a distinct owner request")
        // A joined EOF receiver leaves its Process object installed. End that fixture
        // lifecycle explicitly before creating the independent second receiver.
        chat.stop()
        try require(chat.processIdentifierForTesting == nil, "joined first receiver lifecycle explicitly ended")
        try makeReceiver(completed: false)
        let owner = "synthetic distinct manual owner follow-up after consumed reset"
        let second = try await observe({ self.chat.send(owner) }, completed: false)
        print("QUOTA_HELD_REASON_BASELINE kind=consumed_then_owner admitted=true receivers_joined=2 frame_count=\(second.count)")
        XCTAssertEqual(second, [owner], "QUOTA_RESET_REASON_MUST_NOT_BLEED_TO_NEXT_OWNER_SEND")
    }
}

// NEW provider-fallback disclosure baseline: explicit model fixture, actual shared action and ready writer.
extension ChatIdleRestartProductionBaselineTests {
    private func observeFlaggedFallbackReason(automaticCaller: Bool) async throws {
        preferences.defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        try makeReceiver(completed: false)
        let payload = automaticCaller
            ? "synthetic owner payload automatically retried on a fallback model"
            : "synthetic owner payload manually retried on a fallback model"
        // Retained owner turn is synthetic; the production result decoder creates the real flagged state.
        chat.messages = [CommandemChat.ChatMessage(role: "user", text: payload)]
        chat.handle(try JSONSerialization.data(withJSONObject: [
            "event": "result", "flagged": true, "stop_reason": "refusal"
        ]))
        try require(chat.flaggedTurn?.text == payload && chat.flaggedTurn?.automaticReason == nil,
                    "decoder retains exact owner flagged payload with nil automatic origin")
        var selectedModel = "opus"
        let fixtureModel = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let pane = ChatPaneView(project: project, model: fixtureModel, chat: chat,
            mode: .constant("default"),
            chatModel: Binding(get: { selectedModel }, set: { selectedModel = $0 }),
            chatEffort: .constant("default"), chatAgent: .constant("claude"),
            chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
        // Current automatic onChange and manual Button both call this shared action without reason metadata.
        // Only explicit fallbackModel is injected; nil-coalescing never evaluates owner AppStorage here.
        if automaticCaller {
            pane.retryFlaggedOnFallback(fallbackModel: "sonnet", automaticReason: .providerRetry)
        } else {
            pane.retryFlaggedOnFallback(fallbackModel: "sonnet")
        }
        try require(selectedModel == "sonnet" && chat.flaggedTurn == nil && chat.pendingResend == payload,
                    "actual shared fallback action selects model and retains exactly one pending payload")
        let received = try await observe({
            self.chat.start(commandemPath: self.script.path, project: self.project, mode: "default",
                            resume: self.session, model: selectedModel, agent: "claude")
        }, completed: false)
        print("FLAGGED_FALLBACK_REASON_BASELINE kind=\(automaticCaller ? "automatic" : "manual") admitted=true receiver_joined=true frame_count=\(received.count)")
        if automaticCaller {
            XCTAssertEqual(received, ["⟳ commandem automatic v1: provider_retry\n\n" + payload],
                           "FLAGGED_AUTOMATIC_FALLBACK_MUST_DISCLOSE_PROVIDER_RETRY")
        } else {
            XCTAssertEqual(received, [payload], "FLAGGED_MANUAL_FALLBACK_MUST_REMAIN_OWNER")
        }
    }

    func testAutomaticFlaggedFallbackDisclosesProviderRetryReason() async throws {
        try await observeFlaggedFallbackReason(automaticCaller: true)
    }

    func testManualFlaggedFallbackRemainsExactOwnerPayload() async throws {
        try await observeFlaggedFallbackReason(automaticCaller: false)
    }
}

// NEW regression baseline: only the production retry method may decide the carried bytes.
extension ChatIdleRestartProductionBaselineTests {
    func testAutomaticIdleCompactPayloadCarriagePreservesExactOriginalMarker() throws {
        let compact = CommandemChat.autoMarkerLabel(kind: "implementation", remaining: 3,
                                                    sentText: "synthetic original automatic instruction")
        try require(compact == "⟳ auto-continue: implementation (3 left)", "source-known original idle compact marker delivered")
        let encoded = ChatAutomaticReason.envelope(compact, reason: .idleContinue)
        chat.messages = [CommandemChat.ChatMessage(role: "user", text: encoded, automaticReason: .idleContinue)]
        try require(chat.prepareModelCapacityRetry(), "actual production capacity-retry path accepted known pending message")
        try require(chat.pendingResend != nil && chat.pendingResendAutomaticReason == .idleContinue,
                    "actual pending payload and origin retained")
        print("AUTOMATIC_PAYLOAD_CARRIAGE_BASELINE admitted=true kind=known_idle production_retry=true")
        XCTAssertEqual(chat.pendingResend, compact,
                       "AUTOMATIC_REASON_PAYLOAD_CARRIAGE_MUST_PRESERVE_COMPACT_BYTES")
    }

    func testOwnerLiteralMarkerCapacityRetryPreservesExactUnknownOriginBytes() throws {
        let literal = "⟳ commandem automatic v1: idle_continue\n\n⟳ auto-continue: literal owner text (3 left)"
        chat.messages = [CommandemChat.ChatMessage(role: "user", text: literal)]
        try require(chat.prepareModelCapacityRetry(), "actual production capacity-retry path accepted literal owner message")
        try require(chat.pendingResend != nil, "actual owner pending payload exists")
        print("AUTOMATIC_PAYLOAD_CARRIAGE_BASELINE admitted=true kind=owner_literal production_retry=true")
        XCTAssertEqual(chat.pendingResend, literal)
        XCTAssertNil(chat.pendingResendAutomaticReason)
    }
}

// NEW matching-only opposite: cancel the automatic reset before its first ready, then submit an owner turn.
extension ChatIdleRestartProductionBaselineTests {
    func testCancelledBeforeReadyQuotaTriggerDoesNotLabelNextOwnerSend() async throws {
        let retained = "synthetic retained held payload after cancelled automatic reset"
        try prepareHeldReasonPayload(retained)
        let readyLine = "printf '%s\\n' '{\"event\":\"ready\"}'"
        let original = try String(contentsOf: script, encoding: .utf8)
        try require(original.components(separatedBy: readyLine).count == 2,
                    "exact existing fake ready line before cancellation gate")
        // A bounded first-read gate keeps this particular receiver before ready; Stop must close it.
        try original.replacingOccurrences(of: readyLine,
            with: "IFS= read -r -t 2 unused || :\n" + readyLine)
            .write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        let hello = expectation(description: "cancelled quota receiver actual hello before ready")
        var helloSeen = false
        var readySeen = false
        chat.mentionEvent = { event in
            if event == "hello", !helloSeen { helloSeen = true; hello.fulfill() }
            if event == "ready" { readySeen = true }
        }
        chat.armSendAtReset(true)
        chat.fireLimitResetForTesting()
        await fulfillment(of: [hello], timeout: 2)
        try require(helloSeen && !readySeen && chat.loading && chat.isRunning && chat.heldCount == 1,
                    "automatic held restart admitted before actual first ready")
        let cancelledPID = try XCTUnwrap(chat.processIdentifierForTesting,
                                        "INSTRUMENT_INVALID: cancelled receiver PID")
        let beforeCancellation = try frames()
        try require(beforeCancellation.isEmpty, "cancelled-before-ready receiver wrote no frame")
        chat.stop()
        chat.releaseQuotaHold(dispatch: false) // explicit manual dismissal, held payload retained as before
        let absent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            errno = 0
            return Darwin.kill(cancelledPID, 0) == -1 && errno == ESRCH
        }, object: nil)
        await fulfillment(of: [absent], timeout: 2)
        errno = 0
        try require(Darwin.kill(cancelledPID, 0) == -1 && errno == ESRCH,
                    "only cancelled receiver joined before new owner request")
        try require(chat.heldCount == 1 && chat.pendingResend == nil && !chat.isRunning,
                    "cancellation retained genuine held text without a live writer")
        try makeReceiver(completed: false)
        let owner = "synthetic new manual owner request after cancelled reset"
        let received = try await observe({ self.chat.send(owner) }, completed: false, expectResume: false)
        print("QUOTA_CANCELLED_REASON_MATCHING admitted=true cancelled_receiver_joined=true ready_receiver_joined=true cancelled_frames=0 frame_count=\(received.count)")
        XCTAssertEqual(received, [retained, owner], "QUOTA_CANCELLED_RESET_REASON_MUST_NOT_BLEED_TO_OWNER_BATCH")
    }
}

extension ChatIdleRestartProductionBaselineTests {
    private func observeOwnerSendAfterNaturalEOF(explicitStop: Bool) async throws {
        // Per-case fake instrumentation only. The actual ordinary public owner path
        // invokes roles --json; {} deliberately exercises the existing fallback,
        // not a real cost-tier decision or provider. Record that delivery explicitly.
        func prepareReceiver() throws {
            try makeReceiver(completed: false)
            let original = try String(contentsOf: script, encoding: .utf8)
            let old = "[ \"$1\" = chat ] || { printf '%s\\n' '{}'; exit 0; }"
            try require(original.components(separatedBy: old).count == 2,
                        "unique owned fake non-chat branch")
            let escapedRoot = root.path.replacingOccurrences(of: "'", with: "'\\''")
            let escapedProject = project.replacingOccurrences(of: "'", with: "'\\''")
            let replacement = """
            root='\(escapedRoot)'
            if [ "$1" != chat ]; then
              if [ "$1" = roles ]; then
                printf '%s\\n' "$@" >> "$root/eof-roles-argv"
                printf '%s\\n' call >> "$root/eof-roles-calls"
                [ "$#" -eq 3 ] && [ "$2" = --json ] && [ "$3" = '\(escapedProject)' ] || exit 24
                printf '%s\\n' '{}'
                exit 0
              fi
              printf '%s\\n' "$@" >> "$root/eof-unexpected-argv"
              exit 25
            fi
            """
            try original.replacingOccurrences(of: old, with: replacement)
                .write(to: script, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        }
        func lines(_ name: String) throws -> [String] {
            try String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)
                .split(separator: "\n").map(String.init)
        }
        func respawnRows() throws -> [[String: Any]] {
            InteractionEventJournal.flushForTesting()
            let data = try Data(contentsOf: root.appendingPathComponent("interaction.jsonl"))
            return try data.split(separator: 10).map {
                try JSONSerialization.jsonObject(with: Data($0)) as? [String: Any] ?? [:]
            }.filter {
                $0["stage"] as? String == "queued"
                    && $0["outcome"] as? String == "respawn"
                    && $0["source"] as? String == "composer"
            }
        }

        // The same real hello/ready/stdin and calibrated finite receiver as the
        // accepted empty-idle case. It must emit NO user frame before natural EOF.
        try prepareReceiver()
        let first = try await observe({
            self.chat.start(commandemPath: self.script.path, project: self.project,
                            mode: "default", resume: self.session, agent: "claude")
        }, completed: false)
        try require(first.isEmpty && joined && !chat.isRunning && !chat.connected
                    && !chat.busy && !chat.loading && chat.heldCount == 0
                    && chat.quotaHold == nil && chat.pendingResend == nil,
                    "first actual EOF naturally joined without pending owner work")
        let firstPID = try XCTUnwrap(Int32(try lines("pid").joined()),
                                    "INSTRUMENT_INVALID: first receiver exact PID receipt")
        // Keep first-generation artifacts separately; receiver2 may overwrite the
        // legacy current-slot files, so stale receipts cannot masquerade as new.
        for name in ["pid", "argv", "frames.jsonl", "termination"] {
            let bytes = try Data(contentsOf: root.appendingPathComponent(name))
            let saved = root.appendingPathComponent("first-" + name)
            try bytes.write(to: saved, options: [.atomic])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: saved.path)
        }
        let quiet = XCTestExpectation(description: "post-EOF no-work observation horizon")
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { quiet.fulfill() }
        let quietResult = await XCTWaiter.fulfillment(of: [quiet], timeout: 2.5)
        try require(quietResult == .completed, "post-EOF main actor observation completed")
        let pidAfterQuiet = try lines("pid")
        let framesAfterQuiet = try frames()
        try require(pidAfterQuiet == [String(firstPID)] && framesAfterQuiet.isEmpty
                    && !chat.isRunning && chat.heldCount == 0 && chat.pendingResend == nil
                    && !FileManager.default.fileExists(atPath: root.appendingPathComponent("eof-roles-calls").path),
                    "natural EOF alone did not spawn query or manufacture an owner send")
        if explicitStop {
            chat.stop() // HEALTHY OPPOSITE ONLY: the old repaired two-receiver lifecycle.
            try require(chat.processIdentifierForTesting == nil, "explicit clean reconnect control")
        }

        try prepareReceiver()
        let owner = "synthetic explicit manual owner payload after naturally joined EOF"
        let ready = XCTestExpectation(description: "second manual receiver actual ready")
        let eof = XCTestExpectation(description: "second manual receiver natural EOF")
        var readyAt: TimeInterval?
        var eofAt: TimeInterval?
        var readyCount = 0
        chat.mentionEvent = { event in
            if event == "ready" {
                readyCount += 1
                if readyAt == nil { readyAt = ProcessInfo.processInfo.systemUptime; ready.fulfill() }
            }
            if event == "eof", eofAt == nil {
                eofAt = ProcessInfo.processInfo.systemUptime; eof.fulfill()
            }
        }
        // A second process may be launched by the real owner action; cleanup must
        // not inherit the first generation's joined=true, even on the RED branch.
        joined = false
        let began = ProcessInfo.processInfo.systemUptime
        chat.sendOwnerMessage(owner)
        // A standalone waiter returns a result without XCTestCase's automatic
        // timeout failure. Missing second ready is the PRODUCT assertion below.
        let readyResult = await XCTWaiter.fulfillment(of: [ready], timeout: 2)
        let roleCalls = try lines("eof-roles-calls")
        let roleArguments = try lines("eof-roles-argv")
        let ownerRespawns = try respawnRows()
        let roleQuery = ["roles", "--json", project]
        // Ready drains heldSends through generic send, which starts the second
        // existing roles-empty query asynchronously. Do not race that query or
        // the temporary removal/reappend of its owner bubble at the ready hook.
        try require((roleCalls == ["call"] || roleCalls == ["call", "call"])
                    && Array(roleArguments.prefix(roleQuery.count)) == roleQuery
                    && ownerRespawns.count == 1
                    && !FileManager.default.fileExists(atPath: root.appendingPathComponent("eof-unexpected-argv").path),
                    "actual initial roles-empty fallback and queued-respawn path delivered without unexpected command")
        if readyResult != .completed {
            try require(roleCalls == ["call"] && roleArguments == roleQuery,
                        "missing-ready target stopped after the sole original owner roles query")
            let ownerRows = chat.messages.filter { $0.role == "user" && !$0.historical }
            try require(ownerRows.count == 1 && ownerRows[0].text == owner
                        && ownerRows[0].originalPlainText == owner && ownerRows[0].automaticReason == nil,
                        "exact one held manual owner bubble admitted without automatic label")
        }
        let facts: [String: Any] = [
            "schema": 1, "kind": explicitStop ? "explicit_stop_control" : "natural_eof_target",
            "first_pid": firstPID, "first_joined": true, "first_frames": first.count,
            "owner_roles_calls": roleCalls.count, "queued_respawn_rows": 1,
            "second_ready": readyResult == .completed, "ready_count": readyCount,
            "current_pid": chat.processIdentifierForTesting.map { $0 as Any } ?? NSNull(),
            "running": chat.isRunning, "held_count": chat.heldCount]
        print("DISCONNECTED_EOF_OWNER_FACTS " + String(decoding:
            try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]), as: UTF8.self))
        guard readyResult == .completed else {
            XCTFail("OWNER_SEND_AFTER_NATURAL_EOF_MUST_RESPAWN_AND_DELIVER_ONCE")
            return
        }
        let secondPID = try XCTUnwrap(chat.processIdentifierForTesting,
                                      "INSTRUMENT_INVALID: second actual receiver PID")
        let secondPIDReceipt = try lines("pid")
        try require(secondPID != firstPID && secondPIDReceipt == [String(secondPID)]
                    && readyCount == 1 && readyAt != nil && readyAt! - began <= 2
                    && chat.connected && !chat.loading && chat.isRunning && chat.sessionID == session,
                    "new exact second receiver hello/ready and retained session admitted")
        let argv = try lines("argv")
        try require(argv.first == "chat" && argv.last == project && argv.contains("--resume")
                    && argv.contains(session) && argv.contains("claude"), "second actual same-owner resume argv")
        let checkpoint = XCTestExpectation(description: "second receiver bounded quiet checkpoint")
        DispatchQueue.main.asyncAfter(deadline: .now() + 4) { checkpoint.fulfill() }
        let checkpointResult = await XCTWaiter.fulfillment(of: [checkpoint], timeout: 4.5)
        try require(checkpointResult == .completed, "second receiver checkpoint observer delivered")
        let checkpointAt = ProcessInfo.processInfo.systemUptime
        try require(chat.isRunning && checkpointAt - readyAt! >= 4 && checkpointAt - readyAt! <= 4.75,
                    "second receiver remains live through unchanged checkpoint")
        let replayRoleCalls = try lines("eof-roles-calls")
        let replayRoleArguments = try lines("eof-roles-argv")
        try require(replayRoleCalls == ["call", "call"]
                    && replayRoleArguments == roleQuery + roleQuery
                    && !FileManager.default.fileExists(atPath: root.appendingPathComponent("eof-unexpected-argv").path),
                    "initial owner and held replay each used the existing roles-empty fallback once")
        let beforeQuietTail = try frames()
        let eofResult = await XCTWaiter.fulfillment(of: [eof], timeout: 4)
        try require(eofResult == .completed && eofAt != nil && eofAt! - checkpointAt >= 1 && eofAt! - began <= 9,
                    "second actual finite natural EOF and quiet tail")
        let absent = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            errno = 0; return Darwin.kill(secondPID, 0) == -1 && errno == ESRCH
        }, object: nil)
        let absentResult = await XCTWaiter.fulfillment(of: [absent], timeout: 2)
        try require(absentResult == .completed, "second owned receiver exit observer delivered")
        errno = 0
        try require(Darwin.kill(secondPID, 0) == -1 && errno == ESRCH && !chat.isRunning,
                    "second owned receiver naturally reaped")
        joined = true
        let received = try frames()
        let terminal = try lines("termination").joined().split(separator: ":")
        try require(terminal.count == 3 && terminal[0] == "timeout"
                    && (Int(terminal[1]) ?? 0) >= 6 && Int(terminal[2]) == received.count
                    && received == beforeQuietTail && readyCount == 1,
                    "same calibrated terminal receipt with no late or duplicate frame")
        let finalRoleCalls = try lines("eof-roles-calls")
        let finalRoleArguments = try lines("eof-roles-argv")
        try require(finalRoleCalls == ["call", "call"] && finalRoleArguments == roleQuery + roleQuery
                    && !FileManager.default.fileExists(atPath: root.appendingPathComponent("eof-unexpected-argv").path),
                    "exact two expected role queries and no unexpected command through natural EOF")
        XCTAssertEqual(received, [owner], "OWNER_SEND_AFTER_NATURAL_EOF_MUST_DELIVER_EXACT_MANUAL_BYTES_ONCE")
        XCTAssertEqual(chat.heldCount, 0, "EOF_OWNER_SEND_MUST_DRAIN_THE_ONE_REAL_HELD_OWNER_REQUEST")
        XCTAssertNil(chat.pendingResend, "EOF_OWNER_SEND_MUST_NOT_MANUFACTURE_A_RESEND")
        let finalOwnerRows = chat.messages.filter { $0.role == "user" && !$0.historical }
        XCTAssertTrue(finalOwnerRows.count == 1 && finalOwnerRows.allSatisfy {
            $0.text == owner && $0.originalPlainText == owner && $0.automaticReason == nil && !$0.queued
        }, "EOF_OWNER_SEND_MUST_RETAIN_ONE_UNLABELLED_NONQUEUED_OWNER_ROW")
        print("DISCONNECTED_EOF_OWNER_MATCHING admitted=true explicit_stop=\(explicitStop) receivers_joined=2 frame_count=\(received.count) manual_reason_nil=true")
    }

    func testOwnerSendAfterNaturalEOFRespawnsWithoutExplicitStop() async throws {
        try await observeOwnerSendAfterNaturalEOF(explicitStop: false)
    }

    func testOwnerSendAfterNaturalEOFWithExplicitStopIsHealthyControl() async throws {
        try await observeOwnerSendAfterNaturalEOF(explicitStop: true)
    }
}

import Observation

extension ChatIdleRestartProductionBaselineTests {
    private enum ResumeFallbackArm: String {
        case replacementBeforeStop = "replacement_before_stop"
        case ownerStopBeforeStart = "owner_stop_before_start"
        case successfulRetry = "successful_retry"
        case repeatedEmptyDegrades = "repeated_empty_degrades"
    }

    private func observeSpecificResumeFallback(_ arm: ResumeFallbackArm) async throws {
        let originalSession = session
        let replacementSession = session + "-replacement"
        let escapedRoot = root.path.replacingOccurrences(of: "'", with: "'\\''")
        script = root.appendingPathComponent("fake-resume-commandem")
        // First receiver emits HELLO ONLY. Synchronously replacing it from the
        // hello observer must not leave old session/ready rows in the same batch.
        let body = """
        #!/bin/bash
        umask 077
        root='\(escapedRoot)'
        [ "$1" = chat ] || { printf '%s\\n' "$@" >> "$root/unexpected-argv"; exit 25; }
        attempt=1
        while ! mkdir "$root/launch-$attempt" 2>/dev/null; do
          attempt=$((attempt + 1))
          [ "$attempt" -le 8 ] || exit 26
        done
        dir="$root/launch-$attempt"
        printf '%s\\n' "$@" > "$dir/argv"
        printf '%s\\n' "$$" > "$dir/pid"
        : > "$dir/frames.jsonl"
        count=0
        SECONDS=0
        trap 'printf "%s\\n" "stopped:$SECONDS:$count" > "$dir/termination"; exit 0' TERM INT
        requested=''
        previous=''
        for value in "$@"; do
          [ "$previous" != --resume ] || requested="$value"
          previous="$value"
        done
        [ "$requested" = '\(originalSession)' ] || [ "$requested" = '\(replacementSession)' ] || exit 27
        resumed=''
        actual="synthetic-fresh-$attempt"
        if [ "$requested" = '\(replacementSession)' ]; then
          resumed="$requested"
          actual="$requested"
        elif [ "$attempt" -gt 1 ] && [ '\(arm.rawValue)' = successful_retry ]; then
          resumed="$requested"
          actual="$requested"
        fi
        printf '%s\\n' "$resumed" > "$dir/resumed"
        emit() {
          printf '%s\\n' "$1" >> "$dir/stdout.jsonl"
          printf '%s\\n' "$1"
        }
        hello=$(printf '{"event":"hello","provider":"claude","account":"default","resumed":"%s","capabilities":["steer"]}' "$resumed")
        emit "$hello"
        if [ "$attempt" -gt 1 ]; then
          session_row=$(printf '{"event":"session","session_id":"%s"}' "$actual")
          emit "$session_row"
          emit '{"event":"ready"}'
        fi
        while [ "$SECONDS" -lt 7 ]; do
          remaining=$((7 - SECONDS))
          line=''
          if IFS= read -r -t "$remaining" line; then
            printf '%s\\n' "$line" >> "$dir/frames.jsonl"
            count=$((count + 1))
          else
            [ -z "$line" ] || { printf '%s\\n' partial > "$dir/termination"; exit 21; }
            if [ "$SECONDS" -lt 7 ]; then
              printf '%s\\n' "closed:$SECONDS:$count" > "$dir/termination"
              exit 0
            fi
            break
          fi
        done
        printf '%s\\n' "timeout:$SECONDS:$count" > "$dir/termination"
        exit 0
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        ChatPickPrefs.setPick(.resume(originalSession), for: project, agent: "claude")
        chat.controlKey = "\(project!)|\(originalSession)|synthetic-fallback"
        let originalKey = chat.controlKey
        let replacementKey = "\(project!)|\(replacementSession)|synthetic-fallback"
        let firstHello = XCTestExpectation(description: "actual empty-resumed first hello")
        let intervention = XCTestExpectation(description: "observed callback edge intervention")
        let ready = XCTestExpectation(description: "actual successor ready")
        var firstPID: Int32?
        var firstGeneration: Int?
        var firstHelloAt: TimeInterval?
        var interventionAt: TimeInterval?
        var interventionGeneration: Int?
        var replacementPID: Int32?
        var replacementReadyAt: TimeInterval?
        var replacementReadyPID: Int32?
        var replacementReadyGeneration: Int?
        var callbackFailure: String?
        var readyCount = 0
        var helloCount = 0
        var observerActive = true
        defer { observerActive = false; chat.mentionEvent = nil }
        let began = ProcessInfo.processInfo.systemUptime
        chat.mentionEvent = { event in
            if event == "ready" {
                readyCount += 1
                if readyCount == 1 { ready.fulfill() }
                if arm == .replacementBeforeStop, replacementReadyAt == nil,
                   self.chat.sessionID == replacementSession {
                    replacementReadyAt = ProcessInfo.processInfo.systemUptime
                    replacementReadyPID = self.chat.processIdentifierForTesting
                    replacementReadyGeneration = self.chat.generation
                }
            }
            guard event == "hello" else { return }
            helloCount += 1
            guard helloCount == 1 else { return }
            firstPID = self.chat.processIdentifierForTesting
            firstGeneration = self.chat.generation
            firstHelloAt = ProcessInfo.processInfo.systemUptime
            firstHello.fulfill()
            guard self.chat.connected, self.chat.loading, self.chat.isRunning,
                  firstPID != nil, self.chat.sessionID == nil,
                  self.chat.heldCount == 0, self.chat.pendingResend == nil else {
                callbackFailure = "first actual empty hello state was not delivered"
                intervention.fulfill()
                return
            }
            switch arm {
            case .replacementBeforeStop:
                // This is an explicit owner replacement, synchronously after
                // the real hello branch schedules its first delayed callback.
                self.chat.stop()
                self.chat.controlKey = replacementKey
                self.chat.start(commandemPath: self.script.path, project: self.project,
                                mode: "default", resume: replacementSession, agent: "claude")
                replacementPID = self.chat.processIdentifierForTesting
                interventionGeneration = self.chat.generation
                interventionAt = ProcessInfo.processInfo.systemUptime
                if replacementPID == nil || replacementPID == firstPID
                    || interventionGeneration != firstGeneration! + 2
                    || interventionAt! - firstHelloAt! >= 1.2 {
                    callbackFailure = "replacement was not installed before outer callback"
                }
                intervention.fulfill()
            case .ownerStopBeforeStart:
                // Observe the existing connected true -> false write in the
                // OUTER fallback stop. Observation fires before mutation; a
                // queued main callback runs only after that synchronous stop.
                // No guessed 1.3-second sleep or new product seam is used.
                let observedChat = self.chat!
                withObservationTracking {
                    _ = observedChat.connected
                } onChange: {
                    DispatchQueue.main.async {
                        guard observerActive else { return }
                        guard observedChat.processIdentifierForTesting == nil,
                              !observedChat.connected, !observedChat.loading,
                              observedChat.generation == firstGeneration! + 1,
                              !FileManager.default.fileExists(atPath:
                                self.root.appendingPathComponent("launch-2").path) else {
                            callbackFailure = "first fallback stop edge was not observed before inner start"
                            intervention.fulfill()
                            return
                        }
                        observedChat.stop() // explicit owner cancellation in the real 300ms window
                        interventionGeneration = observedChat.generation
                        interventionAt = ProcessInfo.processInfo.systemUptime
                        intervention.fulfill()
                    }
                }
            case .successfulRetry, .repeatedEmptyDegrades:
                break
            }
        }
        joined = false
        chat.start(commandemPath: script.path, project: project, mode: "default",
                   resume: originalSession, agent: "claude")
        let helloResult = await XCTWaiter.fulfillment(of: [firstHello], timeout: 2)
        try require(helloResult == .completed && firstHelloAt != nil
                    && firstHelloAt! - began <= 2 && firstPID != nil && firstGeneration != nil,
                    "first actual failed-specific-resume hello observed")
        if arm == .replacementBeforeStop || arm == .ownerStopBeforeStart {
            let interventionResult = await XCTWaiter.fulfillment(of: [intervention], timeout: 2)
            try require(interventionResult == .completed && callbackFailure == nil
                        && interventionAt != nil && interventionGeneration != nil,
                        "exact callback-edge intervention admitted: \(callbackFailure ?? "none")")
            if arm == .replacementBeforeStop {
                let replacementReadyResult = await XCTWaiter.fulfillment(of: [ready], timeout: 2)
                try require(replacementReadyResult == .completed && replacementReadyAt != nil
                            && replacementReadyPID == replacementPID
                            && replacementReadyGeneration == interventionGeneration
                            && replacementReadyAt! - firstHelloAt! < 1.2,
                            "actual replacement hello/session/ready precedes outer callback with exact PID/generation")
            }
            if arm == .ownerStopBeforeStart {
                try require(interventionGeneration == firstGeneration! + 2
                            && interventionAt! - firstHelloAt! >= 1.2,
                            "explicit Stop follows actual outer-stop generation")
            }
        } else {
            let readyResult = await XCTWaiter.fulfillment(of: [ready], timeout: 3)
            try require(readyResult == .completed && callbackFailure == nil,
                        "healthy real retry reached hello/session/ready")
        }
        // Same four-second checkpoint and 4.5-second observer deadline as the
        // retained baseline helper. Its horizon follows the actual first hello.
        let checkpoint = XCTestExpectation(description: "past both existing delayed fallback edges")
        let remaining = max(0, 4 - (ProcessInfo.processInfo.systemUptime - firstHelloAt!))
        DispatchQueue.main.asyncAfter(deadline: .now() + remaining) { checkpoint.fulfill() }
        let checkpointResult = await XCTWaiter.fulfillment(of: [checkpoint], timeout: 4.5)
        let checkpointAt = ProcessInfo.processInfo.systemUptime
        try require(checkpointResult == .completed && checkpointAt - firstHelloAt! >= 4
                    && checkpointAt - firstHelloAt! <= 4.75, "bounded actual delayed-callback checkpoint")
        func directories() -> [URL] {
            (1...8).map { root.appendingPathComponent("launch-\($0)") }
                .filter { FileManager.default.fileExists(atPath: $0.path) }
        }
        func lines(_ url: URL) throws -> [String] {
            try String(contentsOf: url, encoding: .utf8).split(separator: "\n").map(String.init)
        }
        let checkpointLaunches = directories().count
        let checkpointPID = chat.processIdentifierForTesting
        let checkpointGeneration = chat.generation
        let checkpointSession = chat.sessionID
        let checkpointRunning = chat.isRunning
        let checkpointKey = chat.controlKey
        let checkpointPick = ChatPickPrefs.pick(for: project, agent: "claude")
        switch arm {
        case .replacementBeforeStop:
            XCTAssertEqual(checkpointLaunches, 2, "STALE_RESUME_OUTER_CALLBACK_MUST_NOT_LAUNCH_OLD_SESSION")
            XCTAssertEqual(checkpointPID, replacementPID, "STALE_RESUME_OUTER_CALLBACK_MUST_NOT_STOP_REPLACEMENT")
            XCTAssertEqual(checkpointGeneration, interventionGeneration,
                           "STALE_RESUME_OUTER_CALLBACK_MUST_NOT_ADVANCE_REPLACEMENT_GENERATION")
            XCTAssertTrue(checkpointRunning && checkpointSession == replacementSession && checkpointKey == replacementKey,
                          "STALE_RESUME_OUTER_CALLBACK_MUST_PRESERVE_LIVE_REPLACEMENT")
        case .ownerStopBeforeStart:
            XCTAssertEqual(checkpointLaunches, 1, "STALE_RESUME_INNER_CALLBACK_MUST_NOT_RESURRECT_AFTER_OWNER_STOP")
            XCTAssertNil(checkpointPID, "STALE_RESUME_INNER_CALLBACK_MUST_KEEP_OWNER_STOPPED")
            XCTAssertFalse(checkpointRunning, "STALE_RESUME_INNER_CALLBACK_MUST_KEEP_OWNER_STOPPED")
            XCTAssertEqual(checkpointGeneration, interventionGeneration,
                           "STALE_RESUME_INNER_CALLBACK_MUST_NOT_ADVANCE_CANCELLED_GENERATION")
        case .successfulRetry:
            XCTAssertEqual(checkpointLaunches, 2, "CURRENT_RESUME_FALLBACK_MUST_RETRY_EXACTLY_ONCE")
            XCTAssertTrue(checkpointRunning && checkpointSession == originalSession,
                          "CURRENT_RESUME_FALLBACK_MUST_RECOVER_THE_SAME_SESSION")
            XCTAssertEqual(checkpointGeneration, firstGeneration! + 2,
                           "CURRENT_RESUME_FALLBACK_MUST_HAVE_ONE_STOP_START")
            XCTAssertEqual(checkpointKey, originalKey, "SUCCESSFUL_RESUME_MUST_KEEP_ITS_CONTROL_IDENTITY")
        case .repeatedEmptyDegrades:
            XCTAssertEqual(checkpointLaunches, 2, "REPEATED_EMPTY_RESUME_MUST_DEGRADE_WITHOUT_THIRD_LAUNCH")
            XCTAssertTrue(checkpointRunning && checkpointSession == "synthetic-fresh-2",
                          "REPEATED_EMPTY_RESUME_MUST_EXPOSE_ITS_ACTUAL_FRESH_SESSION")
            XCTAssertEqual(checkpointPick, .auto, "REPEATED_EMPTY_RESUME_MUST_DEGRADE_OWNED_PICK")
            XCTAssertEqual(checkpointKey, "\(project!)|@latest|synthetic-fallback",
                           "REPEATED_EMPTY_RESUME_MUST_REPAIR_CONTROL_IDENTITY")
        }
        let facts: [String: Any] = [
            "schema": 1, "phase": "checkpoint", "arm": arm.rawValue, "first_pid": firstPID!, "first_generation": firstGeneration!,
            "requested_session": originalSession, "checkpoint_launches": checkpointLaunches,
            "checkpoint_pid": checkpointPID.map { $0 as Any } ?? NSNull(),
            "checkpoint_generation": checkpointGeneration, "checkpoint_session": checkpointSession ?? "",
            "replacement_pid": replacementPID.map { $0 as Any } ?? NSNull(),
            "replacement_ready_after_hello_s": replacementReadyAt.map { ($0 - firstHelloAt!) as Any } ?? NSNull(),
            "replacement_ready_pid": replacementReadyPID.map { $0 as Any } ?? NSNull(),
            "replacement_ready_generation": replacementReadyGeneration.map { $0 as Any } ?? NSNull(),
            "intervention_generation": interventionGeneration.map { $0 as Any } ?? NSNull(),
            "intervention_after_hello_s": interventionAt.map { $0 - firstHelloAt! } as Any,
            "checkpoint_after_hello_s": checkpointAt - firstHelloAt!, "ready_count": readyCount,
            "callback_failure": callbackFailure ?? ""]
        // Optional values must be explicit JSON null rather than Swift Optional.
        var serializable = facts
        serializable["intervention_after_hello_s"] = interventionAt.map { ($0 - firstHelloAt!) as Any } ?? NSNull()
        print("SPECIFIC_RESUME_FALLBACK_FACTS " + String(decoding:
            try JSONSerialization.data(withJSONObject: serializable, options: [.sortedKeys]), as: UTF8.self))
        // Preserve every actual child artifact, including semantic RED extra
        // launches. The shell has a finite seven-SECOND receiver lifetime; a
        // stopped child instead has an explicit controlled-closure receipt.
        let allExited = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            let dirs = directories()
            return !dirs.isEmpty && dirs.allSatisfy { directory in
                guard FileManager.default.fileExists(atPath: directory.appendingPathComponent("termination").path),
                      let text = try? String(contentsOf: directory.appendingPathComponent("pid"), encoding: .utf8),
                      let pid = Int32(text.trimmingCharacters(in: .whitespacesAndNewlines)) else { return false }
                errno = 0
                return Darwin.kill(pid, 0) == -1 && errno == ESRCH
            }
        }, object: nil)
        let terminalResult = await XCTWaiter.fulfillment(of: [allExited], timeout: 9)
        try require(terminalResult == .completed, "all actual finite receivers reached terminal receipt and ESRCH")
        joined = true
        let finalDirectories = directories()
        try require(!FileManager.default.fileExists(atPath: root.appendingPathComponent("unexpected-argv").path),
                    "no unsupported fake command was invoked")
        var originalArgv: [String]?
        var finalFrameCount = 0
        var receiverFacts: [[String: Any]] = []
        for (offset, directory) in finalDirectories.enumerated() {
            let argv = try lines(directory.appendingPathComponent("argv"))
            let original = argv.contains(originalSession)
            let requested = original ? originalSession : replacementSession
            let exactArguments = ["chat", "--agent", "claude", "--mode", "default", "--resume", requested, project!]
            try require(argv == exactArguments,
                        "each actual receiver has exact owned start argv and parameters")
            if original {
                if let originalArgv { try require(argv == originalArgv, "all original retry argv preserved exactly") }
                else { originalArgv = argv }
            }
            let stdoutData = try Data(contentsOf: directory.appendingPathComponent("stdout.jsonl"))
            try require(!stdoutData.isEmpty && stdoutData.last == 10, "complete actual stdout receipts")
            let stdoutRows = try stdoutData.split(separator: 10).map {
                try JSONSerialization.jsonObject(with: Data($0)) as? [String: Any] ?? [:]
            }
            let events = stdoutRows.compactMap { $0["event"] as? String }
            try require(events == (offset == 0 ? ["hello"] : ["hello", "session", "ready"]),
                        "initial hello-only or successor actual hello/session/ready stdout order")
            try require(stdoutRows[0]["provider"] as? String == "claude"
                        && stdoutRows[0]["account"] as? String == "default",
                        "actual receiver hello provider/account identity")
            let frames = try Data(contentsOf: directory.appendingPathComponent("frames.jsonl"))
            try require(frames.isEmpty || frames.last == 10, "complete actual receiver frames")
            finalFrameCount += frames.split(separator: 10).count
            let terminal = try lines(directory.appendingPathComponent("termination")).joined().split(separator: ":")
            try require(terminal.count == 3 && ["timeout", "stopped", "closed"].contains(String(terminal[0]))
                        && Int(terminal[2]) == frames.split(separator: 10).count,
                        "actual receiver terminal framing and exact frame count")
            let pidText = try lines(directory.appendingPathComponent("pid")).joined()
            let actualPID = try XCTUnwrap(Int32(pidText), "INSTRUMENT_INVALID: actual terminal receiver PID")
            if offset == 0 {
                try require(actualPID == firstPID && original,
                            "launch1 raw PID and requested session match actual first hello observer")
            }
            if offset == 1, arm == .successfulRetry || arm == .repeatedEmptyDegrades {
                try require(actualPID != firstPID && actualPID == checkpointPID
                            && terminal[0] == "timeout" && (Int(terminal[1]) ?? 0) >= 6,
                            "healthy successor exact distinct PID naturally survives calibrated finite horizon")
            }
            if offset == 1, arm == .replacementBeforeStop {
                try require(actualPID == replacementPID && argv.contains(replacementSession)
                            && !original, "launch2 raw PID/request match actual ready replacement")
            }
            errno = 0
            let absent = Darwin.kill(actualPID, 0) == -1 && errno == ESRCH
            try require(absent, "each actual original receiver PID remains ESRCH")
            let resumed = try lines(directory.appendingPathComponent("resumed")).joined()
            try require(stdoutRows[0]["resumed"] as? String == resumed,
                        "actual hello resumed field matches per-launch receipt")
            if offset == 0 {
                try require(resumed.isEmpty && ["stopped", "closed"].contains(String(terminal[0])),
                            "failed first hello had no resume and was explicitly stopped/closed")
            } else {
                let expectedSession = resumed.isEmpty ? "synthetic-fresh-\(offset + 1)" : resumed
                try require(stdoutRows[1]["session_id"] as? String == expectedSession,
                            "actual successor session row matches its hello result")
            }
            receiverFacts.append(["ordinal": offset + 1, "pid": actualPID,
                                  "resumed": resumed, "argv_preserved": true, "stdout_events": events,
                                  "terminal": terminal.joined(separator: ":"),
                                  "frame_count": frames.split(separator: 10).count,
                                  "joined_esrch": absent])
        }
        XCTAssertEqual(finalDirectories.count, checkpointLaunches, "RESUME_FALLBACK_MUST_NOT_ADD_LATE_LAUNCHES")
        XCTAssertEqual(finalFrameCount, 0, "RESUME_FALLBACK_MUST_NOT_MANUFACTURE_A_USER_FRAME")
        XCTAssertEqual(chat.heldCount, 0, "RESUME_FALLBACK_MUST_NOT_MANUFACTURE_HELD_WORK")
        XCTAssertNil(chat.pendingResend, "RESUME_FALLBACK_MUST_NOT_MANUFACTURE_RESEND_WORK")
        var terminalFacts = serializable
        terminalFacts["phase"] = "terminal"
        terminalFacts["receivers"] = receiverFacts
        terminalFacts["final_launches"] = finalDirectories.count
        terminalFacts["final_frame_count"] = finalFrameCount
        terminalFacts["held_count"] = chat.heldCount
        terminalFacts["pending_resend"] = chat.pendingResend != nil
        terminalFacts["all_receivers_joined_esrch"] = true
        terminalFacts["elapsed_s"] = ProcessInfo.processInfo.systemUptime - began
        print("SPECIFIC_RESUME_FALLBACK_FACTS " + String(decoding:
            try JSONSerialization.data(withJSONObject: terminalFacts, options: [.sortedKeys]), as: UTF8.self))
    }

    func testSpecificResumeFallbackCannotStopInterveningReplacement() async throws {
        try await observeSpecificResumeFallback(.replacementBeforeStop)
    }
    func testSpecificResumeFallbackCannotRestartAfterInterveningOwnerStop() async throws {
        try await observeSpecificResumeFallback(.ownerStopBeforeStart)
    }
    func testSpecificResumeFallbackRetriesOnceAndRecoversSameSession() async throws {
        try await observeSpecificResumeFallback(.successfulRetry)
    }
    func testSpecificResumeFallbackRepeatedEmptyDegradesWithoutPhantomTurn() async throws {
        try await observeSpecificResumeFallback(.repeatedEmptyDegrades)
    }
}
