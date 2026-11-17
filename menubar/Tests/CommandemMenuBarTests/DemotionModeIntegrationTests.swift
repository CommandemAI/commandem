import Foundation
import XCTest
@testable import CommandemMenuBar

/// Exercises roles.demotion_mode (ask/auto/never) end to end through the
/// real desktop transport and real Go proxy, the same way
/// CodexModelSwitchIntegrationTests proves the model-switch restart
/// machinery -- only the vendor executable (codex) is a fixture.
///
/// Run with COMMANDEM_TEST_CHAT_CLI pointing to a freshly built Go CLI.
@MainActor
final class DemotionModeIntegrationTests: XCTestCase {
    /// "auto" (the pre-existing default): a trivial draft demotes
    /// immediately, restarting onto the worker binding, and the post-send
    /// insist chip appears with the new clearer label and survives an
    /// unrelated restart (the bug fixed alongside this feature) until the
    /// user's own next routed send or an explicit dismiss.
    func testAutoModeDemotesImmediatelyAndChipPersists() async throws {
        let h = try Harness(mode: "auto")
        defer { h.cleanup() }
        try await h.startAsSuper()

        h.chat.send("hi")
        try await h.waitFor("demoted to worker") {
            h.settled() && h.argv().contains("model-b")
        }
        XCTAssertEqual(h.chat.tierDemotionText, "Answered by Model-b. Re-ask on Model-a.")
        XCTAssertNil(h.chat.pendingDemotion, "auto mode never shows the pre-send banner")

        // An unrelated restart (not tier-routed) must NOT silently clear the
        // chip -- the exact bug this feature's spec called out ("the
        // timeout... is way too quick").
        h.chat.pendingResend = nil
        h.chat.stop()
        h.chat.start(commandemPath: h.shim.path, project: h.project, mode: "plan",
                     resume: h.chat.sessionID, model: "model-b", agent: "codex")
        try await h.waitFor("reconnected") { h.chat.connected && !h.chat.loading }
        XCTAssertNotNil(h.chat.tierDemotionText, "an unrelated restart must not drop the insist chip")

        // Explicit dismiss clears it with no side effects.
        h.chat.dismissDemotionChip()
        XCTAssertNil(h.chat.tierDemotionText)
        XCTAssertNil(h.chat.tierDemotionDraft)
    }

    /// Owner report 2026-10-12: "the reask button isn't working". The chip's
    /// tap used to call `send("@super " + text)`, which re-enters ORDINARY
    /// tier routing on a mangled draft (the literal "@super " marker
    /// leaking into the wire text) instead of insisting on the super
    /// binding, and never records an escalation. reaskOnSuper() must
    /// restart onto the super binding with the ORIGINAL draft, verbatim,
    /// and record exactly one escalation -- mirroring what "Keep <super>"
    /// already proves for the ask-mode countdown banner's equivalent
    /// choice (see case 2 of testAskModeConfirmKeepSuperAndCancel above).
    func testAutoModeInsistChipReasksOnSuperWithOriginalDraftAndRecordsEscalation() async throws {
        let h = try Harness(mode: "auto")
        defer { h.cleanup() }
        try await h.startAsSuper()

        h.chat.send("hi")
        try await h.waitFor("demoted to worker") {
            h.settled() && h.argv().contains("model-b")
        }
        XCTAssertEqual(h.chat.tierDemotionText, "Answered by Model-b. Re-ask on Model-a.")
        XCTAssertEqual(h.chat.tierDemotionDraft, "hi")

        let modelACountBeforeReask = h.argv().filter { $0 == "model-a" }.count
        let escalationsBefore = h.escalationCount()

        h.chat.reaskOnSuper()
        try await h.waitFor("reasked on super") {
            h.settled() && h.argv().filter { $0 == "model-a" }.count > modelACountBeforeReask
        }

        // The original draft, verbatim, must be what reaches the super
        // binding -- never the chip's literal label and never the old
        // "@super "-prefixed mangling of it.
        XCTAssertTrue(h.argv().contains("hi"), "the previous user message must be re-sent, verbatim")
        XCTAssertFalse(h.argv().contains { $0.contains("@super") },
                       "re-asking must never leak an @super marker into the wire text")
        XCTAssertEqual(h.escalationCount(), escalationsBefore + 1, "re-asking records exactly one escalation")
        XCTAssertNil(h.chat.tierDemotionText, "re-asking clears the chip, like Keep <super> does")
        XCTAssertNil(h.chat.tierDemotionDraft)
    }

    /// "never": equivalent to floor=off for interactive chat only -- a
    /// trivial draft never demotes, never restarts, never shows a chip.
    func testNeverModeSkipsDemotionEntirely() async throws {
        let h = try Harness(mode: "never")
        defer { h.cleanup() }
        try await h.startAsSuper()

        h.chat.send("hi")
        try await h.waitFor("sent on super, unchanged") {
            h.settled() && h.argv().contains("hi")
        }
        XCTAssertFalse(h.argv().contains("model-b"), "never mode must not restart onto worker")
        XCTAssertNil(h.chat.tierDemotionText)
        XCTAssertNil(h.chat.pendingDemotion)
    }

    /// "ask": a trivial draft does NOT send immediately -- it waits behind
    /// pendingDemotion for one of three outcomes, each exercised against a
    /// FRESH trivial send so each owns its own decision.
    func testAskModeConfirmKeepSuperAndCancel() async throws {
        let h = try Harness(mode: "ask", countdownSeconds: 30)  // long enough no real timer fires
        defer { h.cleanup() }
        try await h.startAsSuper()

        // 1) Countdown expiry / "Send now" both call confirmPendingDemotion;
        // exercise that action directly (the pure countdown ARITHMETIC that
        // decides WHEN to call it is covered by DemotionCountdownTests).
        h.chat.send("hi")
        try await h.waitFor("ask-mode banner shown") { h.chat.pendingDemotion != nil }
        XCTAssertFalse(h.argv().contains("model-b"), "ask mode must not send before a decision")
        XCTAssertEqual(h.chat.pendingDemotion?.workerLabel, "Model-b")
        XCTAssertEqual(h.chat.pendingDemotion?.superLabel, "Model-a")
        XCTAssertEqual(h.chat.pendingDemotion?.tierLabel, "trivial request")
        h.chat.confirmPendingDemotion()
        try await h.waitFor("confirmed demotion delivered") {
            h.settled() && h.argv().contains("model-b") && h.chat.pendingDemotion == nil
        }
        XCTAssertNotNil(h.chat.tierDemotionText, "confirming still offers the insist chip afterward")

        // 2) "Keep <super>": the session is currently on worker (model-b);
        // a second trivial send re-enters ask mode (tierSuperSession is
        // sticky), and Keep Opus restarts BACK onto super (model-a) and
        // records an escalation rather than a demotion. "model-a" already
        // appears once from the initial start, so a SECOND occurrence
        // proves a real restart happened, not just the original one.
        let modelACountBeforeKeepSuper = h.argv().filter { $0 == "model-a" }.count
        h.chat.send("hi")
        try await h.waitFor("second ask-mode banner shown") { h.chat.pendingDemotion != nil }
        h.chat.keepSuperForPendingDemotion()
        try await h.waitFor("kept on super") {
            h.settled() && h.chat.pendingDemotion == nil &&
                h.argv().filter { $0 == "model-a" }.count > modelACountBeforeKeepSuper
        }
        XCTAssertNil(h.chat.tierDemotionText, "insisting on super clears any stale insist chip")

        // 3) Escape / editing the draft: cancel hands the draft back via
        // pendingDraft and sends nothing new -- no new "hi" delivered, and
        // no further restart (the model-a count from step 2 is unchanged).
        let beforeCancelHi = h.argv().filter { $0 == "hi" }.count
        let beforeCancelModelA = h.argv().filter { $0 == "model-a" }.count
        h.chat.send("hi")
        try await h.waitFor("third ask-mode banner shown") { h.chat.pendingDemotion != nil }
        h.chat.cancelPendingDemotion()
        XCTAssertNil(h.chat.pendingDemotion)
        XCTAssertEqual(h.chat.pendingDraft, "hi")
        XCTAssertFalse(h.chat.busy)
        // Give any wrongly-fired async work a beat, then confirm nothing new
        // reached the vendor and the session never restarted again.
        try await Task.sleep(nanoseconds: 150_000_000)
        XCTAssertEqual(h.argv().filter { $0 == "hi" }.count, beforeCancelHi, "cancel must not deliver the draft")
        XCTAssertEqual(h.argv().filter { $0 == "model-a" }.count, beforeCancelModelA, "cancel must not restart")
    }

    // MARK: - Harness

    /// Shared scaffold for all three cases: a fixture registry with
    /// super=codex/model-a, worker=codex/model-b, a single generic codex
    /// vendor shim that answers any model, and the real commandem binary
    /// (COMMANDEM_TEST_CHAT_CLI) wired to a hermetic COMMANDEM_HOME so the
    /// global roles.demotion_mode preference this test sets never touches
    /// the developer's own settings.toml.
    @MainActor
    private final class Harness {
        let root: URL
        let project: String
        let shim: URL
        let argvLog: URL
        let chat = CommandemChat()

        init(mode: String, countdownSeconds: Int? = nil) throws {
            guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"],
                  FileManager.default.isExecutableFile(atPath: cli) else {
                throw XCTSkip("Build commandem and set COMMANDEM_TEST_CHAT_CLI to test the desktop/Go boundary")
            }
            root = FileManager.default.temporaryDirectory.appendingPathComponent("demotion-mode-" + UUID().uuidString)
            let registryDir = root.appendingPathComponent("state/projects")
            try FileManager.default.createDirectory(at: registryDir, withIntermediateDirectories: true)
            project = "demotion-mode-" + UUID().uuidString
            let pathJSON = String(data: try JSONSerialization.data(
                withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
            try """
            name = "\(project)"
            working_dir = \(pathJSON)
            """.write(to: registryDir.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
            // The registry entry above is only a pointer; role BINDINGS are a
            // manifest field read from commandem.toml in the project's own
            // working_dir (registry.LoadManifest), not the registry file.
            try """
            name = "\(project)"

            [roles]
            super = "codex/model-a"
            worker = "codex/model-b"
            """.write(to: root.appendingPathComponent("commandem.toml"), atomically: true, encoding: .utf8)

            argvLog = root.appendingPathComponent("argv.txt")
            let vendor = root.appendingPathComponent("fixture-codex")
            let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
            let nativeEvents = """
            {"type":"thread.started","thread_id":"fixture-thread"}
            {"type":"item.completed","item":{"type":"agent_message","text":"fixture reply"}}
            {"type":"turn.completed","usage":{"input_tokens":5,"output_tokens":3}}
            """
            try """
            #!/bin/sh
            printf '%s\\n' "$@" >> \(quote(argvLog.path))
            printf '%s\\n' \(quote(nativeEvents))
            """.write(to: vendor, atomically: true, encoding: .utf8)
            shim = root.appendingPathComponent("fixture-commandem")
            try """
            #!/bin/sh
            export HOME=\(quote(root.path))
            export COMMANDEM_HOME=\(quote(root.appendingPathComponent("state").path))
            export COMMANDEM_SUPPORT_DIR=\(quote(root.appendingPathComponent("state").path))
            export CODEX_HOME=\(quote(root.appendingPathComponent("codex").path))
            export COMMANDEM_CODEX_BIN=\(quote(vendor.path))
            exec \(quote(cli)) "$@"
            """.write(to: shim, atomically: true, encoding: .utf8)
            for executable in [vendor, shim] {
                try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            }

            // Set the global preference through the SAME shim/binary the
            // chat proxy shells -- proving the CLI contract this feature
            // added (internal/support/prefs.go), not a Swift-side stub.
            try run(shim, ["prefs", "roles.demotion_mode", mode])
            if let seconds = countdownSeconds {
                try run(shim, ["prefs", "roles.demotion_countdown_seconds", String(seconds)])
            }
        }

        private func run(_ bin: URL, _ args: [String]) throws {
            let p = Process()
            p.executableURL = bin
            p.arguments = args
            try p.run()
            p.waitUntilExit()
        }

        func startAsSuper() async throws {
            chat.controlKey = CommandemChat.controlKey(project: project, resume: nil, mode: "plan",
                                                        agent: "codex", autonomy: "guarded")
            chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: nil,
                       model: "model-a", agent: "codex")
            try await waitFor("initial proxy ready") { chat.connected && !chat.loading }
        }

        func settled() -> Bool { !chat.busy && !chat.tierRoutingPending }

        func argv() -> [String] {
            ((try? String(contentsOf: argvLog, encoding: .utf8)) ?? "").components(separatedBy: "\n")
        }

        /// Counts this project's recorded `roles record-routing escalate`
        /// audit entries (internal/agents.AuditRoleRouting), read straight
        /// from the hermetic policy_audit.jsonl the shim's COMMANDEM_HOME
        /// points at -- proving the escalation landed in the SAME durable
        /// record the Roles pane's 7-day counts read, not a Swift-side flag.
        func escalationCount() -> Int {
            let path = root.appendingPathComponent("state/policy_audit.jsonl")
            let text = (try? String(contentsOf: path, encoding: .utf8)) ?? ""
            return text.components(separatedBy: "\n").filter {
                $0.contains("\"kind\":\"escalate\"") && $0.contains(project)
            }.count
        }

        func waitFor(_ description: String, condition: () -> Bool) async throws {
            let deadline = Date().addingTimeInterval(8)
            while !condition() && Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            guard condition() else {
                XCTFail("Timed out waiting for \(description). Chat error: \(chat.lastError ?? "none")")
                throw NSError(domain: "DemotionModeIntegrationTests", code: 1)
            }
        }

        func cleanup() {
            chat.stop()
            try? FileManager.default.removeItem(at: root)
        }
    }
}
