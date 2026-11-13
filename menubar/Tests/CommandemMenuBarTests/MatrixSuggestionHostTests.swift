import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MatrixSuggestionHostTests: XCTestCase {
    @MainActor private final class Driver {
        var pane: ChatPaneView?
        var boundOwner: ObjectIdentifier?
    }

    @MainActor private final class Fixture {
        let project = "matrix-host-" + UUID().uuidString
        let root: URL
        let executable: URL
        let journal: URL
        let driver = Driver()
        let model = CommandemModel()
        let namespace: String
        let otherNamespace: String
        let state: ProjectViewState
        let source: CommandemChat
        let host: NSHostingView<AnyView>
        let window: NSWindow
        let payload = "PRIVATE_MATRIX_PAYLOAD_CANARY"
        // ISOLATION: PrivacyModePrefs/ChatTabPrefs and the other pref
        // stores this fixture's state touches have no injectable
        // `defaults` parameter (or, for PrivacyModePrefs, default to
        // TestPrefsOverride.defaults) -- armed here so this fixture's
        // whole lifecycle lives in an isolated suite instead of racing
        // other `swift test` processes on the real, shared
        // UserDefaults.standard domain.
        let suiteName = "commandem-matrix-suggestion-host-test-\(UUID().uuidString)"
        let isolatedDefaults: UserDefaults

        init(privacy: PrivacyMode = .standard, failSeal: Bool = false) throws {
            isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
            TestPrefsOverride.active = isolatedDefaults
            root = FileManager.default.temporaryDirectory.appendingPathComponent(project)
            executable = root.appendingPathComponent("fake-commandem")
            journal = root.appendingPathComponent("events.jsonl")
            // A secondary namespace discriminates the exact-pane lookup from
            // accidentally binding the project's default provider slot.
            let paneKey = ChatRegistry.storageKey(for: project, secondary: true)
            namespace = ChatRegistry.chatTabKey(paneKey: paneKey, tab: 1)
            otherNamespace = ChatRegistry.chatTabKey(paneKey: paneKey, tab: 2)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
            let preview: [String: Any] = [
                "schema_version": 1,
                "plan": ["transition_id": "transition:host", "status": "needs_review", "errors": []],
                "preview": ["transition_id": "transition:host", "preview_revision": "sha256:preview",
                    "items": [["candidate_id": "candidate:host", "kind": "session",
                        "source": ["project_id": project, "provider": "codex", "account": "default",
                                   "session": ["native_session_id": "source-session"]],
                        "title": "Fixture context", "display_text": "PRIVATE_PREVIEW_CANARY",
                        "rank": 1, "reason_codes": ["current_source"], "state": "selected"]]]]
            let previewJSON = String(decoding: try JSONSerialization.data(withJSONObject: preview), as: UTF8.self)
            let reviewJSON = #"{"reviewed":{"status":"ready","payload":"PRIVATE_MATRIX_PAYLOAD_CANARY","payload_revision":"sha256:payload"}}"#
            let script = """
            #!/bin/sh
            if [ "$1" = transition ] && [ "$2" = preview ]; then
              printf '%s\\n' "$@" > '\(root.path)/preview.argv'
              printf '%s\\n' '\(previewJSON)'
              exit 0
            fi
            if [ "$1" = transition ] && [ "$2" = review ]; then
              printf '%s\\n' "$@" > '\(root.path)/review.argv'
              cat > '\(root.path)/review.stdin'
              \(failSeal ? "exit 1" : "printf '%s\\n' '\(reviewJSON)'\nexit 0")
            fi
            [ "$1" = chat ] || exit 0
            provider=claude
            previous=''
            for arg in "$@"; do
              [ "$previous" = --agent ] && provider="$arg"
              previous="$arg"
            done
            printf '%s\\n' "$@" >> "\(root.path)/$provider.argv"
            printf '%s\\n' "{\\"event\\":\\"hello\\",\\"provider\\":\\"$provider\\",\\"incognito\\":\(privacy.usesEphemeralRetention)}"
            printf '%s\\n' '{"event":"session","session_id":"source-session"}'
            # Keep the source chat genuinely occupied so the host does not
            # release its idle process when selecting the destination.
            if [ "$provider" = codex ]; then
              printf '%s\\n' '{"event":"message","role":"user","text":"Fixture source history","historical":true}'
            fi
            printf '%s\\n' '{"event":"ready"}'
            while IFS= read -r line; do
              printf '%s\\n' "$line" >> "\(root.path)/$provider.requests"
              printf '%s\\n' '{"event":"result"}'
            done
            """
            try script.write(to: executable, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            ChatAgentPrefs.setAgent("codex", for: namespace)
            AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
            AgentAccountPrefs.set("default", agent: "claude", for: project, preferenceKey: namespace)
            ChatPickPrefs.setPick(.fresh, for: namespace, agent: "codex")
            PrivacyModePrefs.set(privacy, project: project, paneKey: namespace)
            state = ChatRegistry.shared.viewState(project: project, key: namespace)
            state.chatAgent = "codex"
            state.chatPick = .fresh
            source = ChatRegistry.shared.chat(project: project, key: namespace, agent: "codex")
            model.commandemPath = executable.path
            InteractionEventJournal.pathOverride = journal
            InteractionEventJournal.resetForTesting()
            let driver = driver
            let admission = MatrixSuggestionHostFixture(directory: root, executable: executable,
                bound: { driver.boundOwner = $0 }) {
                driver.pane = $0
            }
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(ChatTabHost(project: project, model: model,
                paneChat: source, chatState: state, chatRegistry: ChatRegistry.shared,
                namespace: namespace, openRoadmapRef: nil, onOpenCrossSearchResult: nil)
                .environment(\.matrixSuggestionHostFixture, admission)))
            host.frame = NSRect(x: 0, y: 0, width: 1000, height: 700)
            window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }

        func close() {
            window.orderOut(nil)
            window.contentView = nil
            driver.pane = nil
            // Settle only this fixture's unsent seeds before releasing its
            // journal override; a hosting view may retain its chat past close.
            for entry in ChatRegistry.shared.allChats() where entry.project == project {
                entry.chat.pendingResend = nil
                entry.chat.abandonSuggestionOnManualDraftClear()
                entry.chat.stop()
            }
            ChatRegistry.shared.closeChatTab(namespace: namespace)
            ChatRegistry.shared.closeChatTab(namespace: otherNamespace)
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = nil
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: root)
        }

        func rows() -> [InteractionEventRecord] {
            InteractionEventJournal.flushForTesting()
            return ((try? Data(contentsOf: journal)) ?? Data()).split(separator: 10)
                .compactMap { try? JSONDecoder().decode(InteractionEventRecord.self, from: Data($0)) }
                .filter { $0.family == "suggestion" && $0.project_id == project }
        }

        func requests(_ provider: String) -> [String] {
            let raw = (try? Data(contentsOf: root.appendingPathComponent(provider + ".requests"))) ?? Data()
            return raw.split(separator: 10).compactMap {
                (try? JSONSerialization.jsonObject(with: Data($0)) as? [String: Any])?["text"] as? String
            }
        }
    }

    private func waitFor(_ label: String, _ condition: @escaping () -> Bool) async throws {
        for _ in 0..<150 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("Timed out: " + label)
        throw NSError(domain: "MatrixSuggestionHostTests", code: 1)
    }

    private func readyPreview(_ fixture: Fixture) async throws -> ChatPaneView {
        try await waitFor("mounted source proxy ready") {
            fixture.driver.pane != nil && fixture.source.connected && !fixture.source.loading
        }
        let pane = try XCTUnwrap(fixture.driver.pane)
        pane.beginAgentHandoff(to: "claude")
        try await waitFor("real preview callback") { pane.matrixBridgePreview?.phase == .ready }
        // The real rendered impression modifier owns this timing; do not
        // manually mint an impression in the fixture.
        try await Task.sleep(for: .milliseconds(500))
        let argv = try String(contentsOf: fixture.root.appendingPathComponent("preview.argv"), encoding: .utf8)
        XCTAssertEqual(argv.split(separator: "\n").map(String.init),
                       try XCTUnwrap(pane.matrixBridgePreview?.request).previewArguments)
        XCTAssertTrue(argv.hasPrefix("transition\npreview\n--json\n"))
        XCTAssertTrue(argv.contains("--from-provider\ncodex\n"))
        XCTAssertTrue(argv.contains("--to-provider\nclaude\n"))
        return pane
    }

    func testRealSealBindsDestinationSendAndNeverLaterSourceSend() async throws {
        try await verifyDestination(privacy: .standard, edited: false)
    }

    func testContinueSubmitsReadySnapshotToActualReviewCommand() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let pane = try await readyPreview(fixture)
        pane.continueWithMatrixBridge()
        // Flake fix (observed 3x under load 2026-10-14: a hard-coded 200ms
        // sleep raced the spawned `commandem transition review` subprocess's
        // own write of review.argv -- CommandemExec.captureRaw enqueues the
        // spawn on a background queue and only THEN calls Process.run(), so
        // under CPU contention the 200ms budget can elapse before the child
        // even starts, let alone writes its file; one run separately hit a
        // 5s XCTWaiter-class timeout, confirming this isn't a one-off).
        // REPRODUCED (2026-10-14, this change): with a 300ms delay injected
        // into the fixture's review branch (an artificial stand-in for the
        // scheduling delay a loaded machine already produces for real), the
        // original 200ms sleep failed deterministically --
        // "XCTAssertTrue failed - Continue must pass the ready snapshot
        // through the real seal guard" in 10.664s. Poll for the real file
        // instead of guessing a duration -- the same waitFor this file
        // already uses for every other async boundary (see e.g.
        // "destination request actually written" below) -- so the test is
        // synchronized to the actual event, not a clock.
        try await waitFor("Continue must pass the ready snapshot through the real seal guard") {
            FileManager.default.fileExists(atPath: fixture.root.appendingPathComponent("review.argv").path)
        }
        let invoked = FileManager.default.fileExists(atPath: fixture.root.appendingPathComponent("review.argv").path)
        XCTAssertTrue(invoked, "Continue must pass the ready snapshot through the real seal guard")
        if case .blocked(let message) = pane.matrixBridgePreview?.phase {
            XCTAssertNotEqual(message, "Select at least one context source, or choose Start clean.")
        }
    }

    func testRealSealEditedDestinationResolvesBothIdentitiesOnce() async throws {
        try await verifyDestination(privacy: .standard, edited: true)
    }

    func testRealSealIncognitoSuppressesCrossProviderAttribution() async throws {
        try await verifyDestination(privacy: .incognito, edited: false)
    }

    func testRealSealStrictSuppressesCrossProviderAttribution() async throws {
        try await verifyDestination(privacy: .strict, edited: false)
    }

    func testRealSealDoesNotBindTheSameProvidersOtherNamespace() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let pane = try await readyPreview(fixture)
        pane.continueWithMatrixBridge()
        try await waitFor("real seal changes provider") { fixture.state.chatAgent == "claude" }
        let other = ChatRegistry.shared.chat(project: fixture.project,
            key: fixture.otherNamespace, agent: "claude")
        XCTAssertNotEqual(other.registryPreferenceKey, fixture.namespace)
        other.setLastStartArgsForTesting(project: fixture.project)
        other.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8))
        other.send(fixture.payload)
        XCTAssertFalse(fixture.rows().contains { ["sent", "edited"].contains($0.stage) },
                       "a same-provider Send in another pane must not consume the reviewed seed")
    }

    private func verifyDestination(privacy: PrivacyMode, edited: Bool) async throws {
        let fixture = try Fixture(privacy: privacy)
        defer { fixture.close() }
        let pane = try await readyPreview(fixture)
        let exactPreview = try XCTUnwrap(pane.matrixBridgePreview?.rawPreview)
        pane.continueWithMatrixBridge()
        try await waitFor("real seal changes provider") { fixture.state.chatAgent == "claude" }
        let destination = try XCTUnwrap(ChatRegistry.shared.existingChat(
            project: fixture.project, key: fixture.namespace, agent: "claude"))
        XCTAssertFalse(fixture.source === destination)
        try await waitFor("host selects distinct destination") {
            destination.everStarted && destination.isRunning
                && destination.connected && !destination.loading
        }
        XCTAssertTrue(destination.lastStartCaller.contains("CommandemChatPane.swift"),
                      "the mounted host's production pane must have started the destination")
        XCTAssertEqual(destination.registryPreferenceKey, fixture.namespace)
        XCTAssertEqual(destination.registryAgent, "claude")
        XCTAssertEqual(fixture.driver.boundOwner, ObjectIdentifier(destination))
        print("MATRIX_HOST_BOUND_OWNER_MATCHES_DESTINATION", fixture.driver.boundOwner == ObjectIdentifier(destination),
              "MATRIX_STAGES_BEFORE_SEND", fixture.rows().filter { $0.suggestion_family == "matrix_context" }.map(\.stage))
        let reviewArguments = try String(contentsOf: fixture.root.appendingPathComponent("review.argv"), encoding: .utf8)
        XCTAssertEqual(reviewArguments, "transition\nreview\n--json\n--preview-file\n-\n--select\ncandidate:host\n")
        let previewInput = try String(contentsOf: fixture.root.appendingPathComponent("review.stdin"), encoding: .utf8)
        XCTAssertEqual(previewInput, exactPreview)
        XCTAssertTrue(previewInput.contains("PRIVATE_PREVIEW_CANARY"))
        XCTAssertEqual(pane.draft, fixture.payload, "the existing handoff must install the sealed draft")
        let text = edited ? "Owner note\n\n" + pane.draft : pane.draft
        destination.send(text)
        try await waitFor("destination request actually written") { fixture.requests("claude").count == 1 }
        XCTAssertEqual(fixture.requests("claude").first, text)
        for family in ["matrix_context", "transition"] where !privacy.usesEphemeralRetention {
            let rows = fixture.rows().filter { $0.suggestion_family == family }
            XCTAssertEqual(rows.filter { $0.stage == "inserted" }.count, 1)
            XCTAssertEqual(rows.filter { $0.stage == "sent" }.count, 1,
                           "destination Send must consume the real successful seal's seed")
            XCTAssertEqual(rows.filter { $0.stage == "edited" }.count, edited ? 1 : 0)
            XCTAssertEqual(Set(rows.compactMap(\.impression_id)).count, 1)
            XCTAssertTrue(rows.allSatisfy { $0.provider == "claude" })
        }
        try await waitFor("destination idle") { !destination.busy }
        let beforeUnrelated = fixture.rows().filter { $0.stage == "sent" }.count
        fixture.source.send("Unrelated source turn")
        try await waitFor("source request actually written") { fixture.requests("codex").count == 1 }
        XCTAssertEqual(fixture.rows().filter { $0.stage == "sent" }.count, beforeUnrelated,
                       "source must not retain destination attribution")
        destination.send("Later handwritten turn")
        try await waitFor("second destination request") { fixture.requests("claude").count == 2 }
        XCTAssertEqual(fixture.rows().filter { $0.stage == "sent" }.count, beforeUnrelated)
        if privacy.usesEphemeralRetention { XCTAssertTrue(fixture.rows().isEmpty) }
        let journal = (try? String(contentsOf: fixture.journal, encoding: .utf8)) ?? ""
        XCTAssertFalse(journal.contains(fixture.payload))
        XCTAssertFalse(journal.contains("PRIVATE_PREVIEW_CANARY"))
    }

    func testFailedSealDoesNotInsertOrSwitchProvider() async throws {
        let fixture = try Fixture(failSeal: true)
        defer { fixture.close() }
        let pane = try await readyPreview(fixture)
        pane.continueWithMatrixBridge()
        try await waitFor("failed real seal callback") {
            if case .blocked = pane.matrixBridgePreview?.phase { return true }
            return false
        }
        XCTAssertEqual(fixture.state.chatAgent, "codex")
        XCTAssertFalse(fixture.rows().contains { ["inserted", "sent"].contains($0.stage) })
        XCTAssertNil(ChatRegistry.shared.existingChat(project: fixture.project,
            key: fixture.namespace, agent: "claude"))
    }

    func testStartCleanAndCancelNeverInsertMatrixAttribution() async throws {
        for clean in [false, true] {
            let fixture = try Fixture()
            defer { fixture.close() }
            let pane = try await readyPreview(fixture)
            if clean { pane.startMatrixTransitionClean() }
            else { pane.cancelMatrixSuggestion() }
            try await waitFor("discarded preview") { pane.matrixBridgePreview == nil }
            XCTAssertEqual(fixture.state.chatAgent, clean ? "claude" : "codex")
            XCTAssertFalse(fixture.rows().contains { ["inserted", "sent"].contains($0.stage) })
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.root.appendingPathComponent("review.argv").path))
        }
    }
}
