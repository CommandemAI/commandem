import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Untreated regression through the mounted production composer callback.
/// There is no copied recall selector and no replacement history algorithm.
@MainActor
final class ComposerRecallMountedTests: XCTestCase {
    @MainActor private final class Driver {
        var pane: ChatPaneView?
        var busyObservation: Bool?
        var busyObservationCount = 0
        func observedBusy(_ value: Bool) {
            busyObservation = value
            busyObservationCount += 1
        }
    }
    /// Test-owned outer view: the computed body observes the actual model,
    /// rather than freezing chat.busy in a rootView built once by the fixture.
    @MainActor private struct BusyWitnessHost: View {
        let chat: CommandemChat
        let driver: Driver
        let content: AnyView
        var body: some View {
            let busy = chat.busy
            content
                .onAppear { driver.observedBusy(busy) }
                .onChange(of: busy) { driver.observedBusy($0) }
        }
    }
    @MainActor private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    @MainActor private final class Fixture {
        let project = "synthetic-recall-" + UUID().uuidString
        let session = "synthetic-session-" + UUID().uuidString
        let root: URL
        let executable: URL
        let journal: URL
        let namespace: String
        let suite = "commandem-recall-" + UUID().uuidString
        let defaults: UserDefaults
        let priorDefaults: UserDefaults?
        let priorJournal: URL?
        let environment: [String: String?]
        let model: CommandemModel
        let state: ProjectViewState
        let chat: CommandemChat
        let driver = Driver()
        let host: NSHostingView<AnyView>
        let window: NSWindow
        let newestText: String
        let agent: String
        let matrixUserCount: Int?

        init(includeUserInTail: Bool = false, gatePage: Bool = false,
             matrixCase: [String: Any]? = nil) throws {
            agent = matrixCase?["provider"] as? String ?? "codex"
            guard matrixCase == nil || ChatAgentPrefs.builtIn.contains(agent) else {
                throw NSError(domain: "ComposerRecallFixture", code: 3,
                    userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: unsupported provider must not register a mounted fixture"])
            }
            matrixUserCount = (matrixCase?["expected_newest_first"] as? [String])?.count
            guard !ChatTrace.enabled else {
                throw NSError(domain: "ComposerRecallFixture", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: trace must be isolated"])
            }
            root = FileManager.default.temporaryDirectory.appendingPathComponent(project, isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            executable = root.appendingPathComponent("fake-commandem")
            journal = root.appendingPathComponent("interaction.jsonl")
            namespace = ChatRegistry.chatTabKey(paneKey: ChatRegistry.storageKey(for: project, secondary: true), tab: 1)
            let repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
                .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            let corpusData = try Data(contentsOf: repository.appendingPathComponent("contract/fixtures/composer_recall/v1.json"))
            let corpus = try XCTUnwrap(JSONSerialization.jsonObject(with: corpusData) as? [String: Any])
            let starvation = try XCTUnwrap(corpus["codex_starvation"] as? [String: Any])
            var initial = try XCTUnwrap(starvation["initial_rows"] as? [[String: Any]])
            let older = try XCTUnwrap(starvation["older_rows"] as? [[String: Any]])
            let cursor = try XCTUnwrap(starvation["initial_next_cursor"] as? String)
            XCTAssertEqual(initial.count, 40)
            XCTAssertEqual(older.count, 3)
            if let matrixCase {
                let rows = try XCTUnwrap(matrixCase["messages"] as? [[String: Any]])
                let newestID = try XCTUnwrap((matrixCase["expected_newest_first"] as? [String])?.first)
                newestText = try XCTUnwrap(rows.first { ($0["id"] as? String) == newestID }?["text"] as? String)
                initial = try ComposerRecallMountedTests.matrixWireRows(rows, agent: agent)
            } else {
                newestText = try XCTUnwrap(starvation["expected_newest_text"] as? String)
                if includeUserInTail { initial[initial.count - 1] = try XCTUnwrap(older.last) }
            }
            func encoded(_ value: Any) throws -> String {
                String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self)
            }
            let accounting: [String: Any] = ["lookup_unbounded": true, "lookup_microseconds": 0,
                "source_bytes": 100, "metadata_bytes": 0, "witness_bytes": 1,
                "discovery_bytes": 1, "decoded_records": 40]
            var metadata: [String: Any] = ["schema_version": 1, "provider": "codex", "account": "default",
                "session": session, "representation": "response_item", "source_current": true,
                "rows": [], "has_more": true, "next_cursor": cursor,
                "body_preview_limited": false, "limits": [], "accounting": accounting]
            if matrixCase != nil {
                metadata["has_more"] = false
                metadata.removeValue(forKey: "next_cursor")
            }
            var replay = [try encoded(["event": "hello", "provider": agent, "account": "default",
                                      "project": project, "resumed": session, "incognito": false]),
                          try encoded(["event": "session", "session_id": session])]
            replay += try initial.map(encoded)
            if agent == "codex" { replay.append(try encoded(["event": "history_page", "history_page": metadata])) }
            replay.append(try encoded(["event": "ready"]))
            try (replay.joined(separator: "\n") + "\n").write(to: root.appendingPathComponent("replay.ndjson"),
                                                            atomically: true, encoding: .utf8)
            metadata["rows"] = older
            metadata["has_more"] = false
            metadata.removeValue(forKey: "next_cursor")
            try encoded(["schema_version": 1, "history_page": metadata])
                .write(to: root.appendingPathComponent("older.json"), atomically: true, encoding: .utf8)
            func quoted(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
            if gatePage {
                let gate = root.appendingPathComponent("page.gate")
                guard mkfifo(gate.path, 0o600) == 0 else {
                    throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
                }
            }
            let script = """
            #!/bin/sh
            umask 077
            fixture=\(quoted(root.path))
            case "$1" in
              chat)
                printf '%s\\n' "$$" > "$fixture/chat.pid"
                witness="$fixture/chat.teardown"
                on_signal() {
                  printf 'signal=%s\\n' "$1" >> "$witness"
                  exit 0
                }
                on_exit() {
                  printf 'exit_status=%s\\n' "$1" >> "$witness"
                  if printf '%s\\n' closed > "$fixture/chat.closed"; then
                    printf 'receipt=written\\n' >> "$witness"
                  else
                    printf 'receipt=write_failed status=%s\\n' "$?" >> "$witness"
                  fi
                }
                trap 'on_exit "$?"' EXIT
                trap 'on_signal TERM' TERM
                trap 'on_signal INT' INT
                trap 'on_signal HUP' HUP
                printf 'traps=armed\\n' >> "$witness"
                /bin/cat "$fixture/replay.ndjson"
                while IFS= read -r line; do
                  case "$line" in
                    *'Synthetic owned live sent input'*) printf '%s\\n' live_input_shape_accepted >> "$fixture/stdin.receipts" ;;
                    *) printf '%s\\n' other_input_shape >> "$fixture/stdin.receipts" ;;
                  esac
                  printf '%s\\n' '{"event":"result"}' '{"event":"ready"}'
                done
                ;;
              sessions)
                case " $* " in
                  *" --page "*)
                    printf '%s\\n' "$$" >> "$fixture/page.pids"
                    trap 'printf "%s\\n" "$$" >> "$fixture/page.closed"' EXIT
                    trap 'exit 0' TERM INT HUP
                    shape=1
                    [ "$#" -eq 16 ] || shape=0
                    [ "$1" = sessions ] && [ "$2" = --view ] && [ "$3" = --page ] && [ "$4" = --json ] || shape=0
                    [ "$5" = --agent ] && [ "$6" = codex ] && [ "$7" = --account ] && [ "$8" = default ] || shape=0
                    [ "$9" = --session ] && [ "${10}" = \(quoted(session)) ] || shape=0
                    [ "${11}" = --limit ] && [ "${12}" = 120 ] && [ "${13}" = --before ] && [ "${14}" = \(quoted(cursor)) ] || shape=0
                    [ "${15}" = -- ] && [ "${16}" = \(quoted(project)) ] || shape=0
                    printf 'exact_shape=%s\\n' "$shape" >> "$fixture/page.argument-shapes"
                    [ "$shape" = 1 ] || exit 64
                    printf '%s\\n' page >> "$fixture/page.requests"
                    if [ -p "$fixture/page.gate" ]; then IFS= read -r release < "$fixture/page.gate" || exit 65; fi
                    /bin/cat "$fixture/older.json"
                    ;;
                  *) printf '%s\\n' '{"sessions":[]}' ;;
                esac
                ;;
              *) printf '%s\\n' '{}' ;;
            esac
            """
            try script.write(to: executable, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            priorDefaults = TestPrefsOverride.active
            priorJournal = InteractionEventJournal.pathOverride
            environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map {
                ($0, getenv($0).map { String(cString: $0) })
            })
            InteractionEventJournal.flushForTesting()
            TestPrefsOverride.active = defaults
            InteractionEventJournal.pathOverride = journal
            for name in environment.keys { setenv(name, root.path, 1) }
            defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            defaults.set(false, forKey: "commandem.chatSmartReplies")
            ChatAutoContinuePrefs.setDefaultOn(false)
            ChatAutoContinuePrefs.setArmed(false, for: project)
            defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
            ChatAgentPrefs.setAgent(agent, for: namespace)
            AgentAccountPrefs.set("default", agent: agent, for: project, preferenceKey: namespace)
            ChatPickPrefs.setPick(.providerResume(agent, session), for: namespace, agent: agent)
            PrivacyModePrefs.set(.standard, project: project, paneKey: namespace)
            model = CommandemModel()
            model.commandemPath = executable.path
            state = ChatRegistry.shared.viewState(project: project, key: namespace)
            state.chatAgent = agent
            state.chatPick = .providerResume(agent, session)
            chat = ChatRegistry.shared.chat(project: project, key: namespace, agent: agent)
            let driver = driver
            let admission = MatrixSuggestionHostFixture(directory: root, executable: executable) { driver.pane = $0 }
            _ = NSApplication.shared
            let content = AnyView(ChatTabHost(project: project, model: model, paneChat: chat,
                chatState: state, chatRegistry: ChatRegistry.shared, namespace: namespace,
                openRoadmapRef: nil, onOpenCrossSearchResult: nil)
                .environment(\.matrixSuggestionHostFixture, admission)
                .defaultAppStorage(defaults))
            host = NSHostingView(rootView: AnyView(BusyWitnessHost(chat: chat, driver: driver, content: content)))
            host.frame = NSRect(x: 0, y: 0, width: 1000, height: 700)
            window = OffscreenWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
            XCTAssertFalse(window.canBecomeKey)
            XCTAssertFalse(window.canBecomeMain)
            XCTAssertLessThan(window.frame.maxX, 0)
            XCTAssertLessThan(window.frame.maxY, 0)
        }

        var stdinReceiptCount: Int {
            ((try? String(contentsOf: root.appendingPathComponent("stdin.receipts"), encoding: .utf8)) ?? "")
                .split(separator: "\n").count
        }

        var liveInputReceiptCount: Int {
            ((try? String(contentsOf: root.appendingPathComponent("stdin.receipts"), encoding: .utf8)) ?? "")
                .split(separator: "\n").filter { $0 == "live_input_shape_accepted" }.count
        }

        var pageRequestCount: Int {
            ((try? String(contentsOf: root.appendingPathComponent("page.requests"), encoding: .utf8)) ?? "")
                .split(separator: "\n").count
        }
        var pageArgumentShapesValid: Bool {
            let lines = ((try? String(contentsOf: root.appendingPathComponent("page.argument-shapes"), encoding: .utf8)) ?? "")
                .split(separator: "\n")
            return !lines.isEmpty && lines.allSatisfy { $0 == "exact_shape=1" }
        }
        var pageIsClosed: Bool {
            let started = ((try? String(contentsOf: root.appendingPathComponent("page.pids"), encoding: .utf8)) ?? "")
                .split(separator: "\n").compactMap { Int32($0) }
            return !started.isEmpty && started.allSatisfy { kill($0, 0) == -1 && errno == ESRCH }
        }
        var pageCloseReceiptCount: Int {
            ((try? String(contentsOf: root.appendingPathComponent("page.closed"), encoding: .utf8)) ?? "")
                .split(separator: "\n").count
        }
        /// Only this fixture's FIFO. O_RDWR avoids SIGPIPE if cancellation has
        /// already retired its reader; it never touches a foreign descriptor.
        @discardableResult func releasePage() -> Bool {
            let path = root.appendingPathComponent("page.gate").path
            guard FileManager.default.fileExists(atPath: path) else { return false }
            let fd = open(path, O_RDWR | O_NONBLOCK)
            guard fd >= 0 else { return false }
            defer { Darwin.close(fd) }
            return "release\n".withCString { write(fd, $0, 8) == 8 }
        }

        func close() {
            _ = releasePage()
            let pageDeadline = Date().addingTimeInterval(ComposerRecallMountedTests.waitBound)
            while pageRequestCount > 0 && !pageIsClosed && Date() < pageDeadline {
                RunLoop.current.run(until: min(pageDeadline, Date().addingTimeInterval(0.01)))
            }
            if pageRequestCount > 0 {
                print("COMPOSER_RECALL_PAGE_CLEANUP requests=\(pageRequestCount) exactShapes=\(pageArgumentShapesValid) closeReceipts=\(pageCloseReceiptCount) allOwnedGone=\(pageIsClosed)")
                XCTAssertTrue(pageArgumentShapesValid, "INSTRUMENT_INVALID: page argv must match the exact bound scope and limit120")
                XCTAssertTrue(pageIsClosed, "INSTRUMENT_INVALID: exact owned page children must close before isolation is restored")
            }
            let ownedPID = chat.processIdentifierForTesting
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            driver.pane = nil
            chat.stop()
            ChatRegistry.shared.closeChatTab(namespace: namespace)
            if let ownedPID {
                let closed = root.appendingPathComponent("chat.closed")
                let deadline = Date().addingTimeInterval(ComposerRecallMountedTests.waitBound)
                func gone() -> Bool { kill(ownedPID, 0) == -1 && errno == ESRCH }
                while !(gone() && FileManager.default.fileExists(atPath: closed.path)), Date() < deadline {
                    RunLoop.current.run(until: min(deadline, Date().addingTimeInterval(0.01)))
                }
                let receipt = (try? String(contentsOf: closed, encoding: .utf8)) == "closed\n"
                let witness = (try? String(contentsOf: root.appendingPathComponent("chat.teardown"), encoding: .utf8))?
                    .split(separator: "\n").joined(separator: ",") ?? "missing"
                print("COMPOSER_RECALL_CLEANUP ownedPID=\(ownedPID) closedReceipt=\(receipt) pidGone=\(gone()) witness=\(witness)")
                XCTAssertTrue(receipt, "INSTRUMENT_INVALID: exact owned fake peer must write its close receipt")
                XCTAssertTrue(gone(), "INSTRUMENT_INVALID: exact owned fake peer must be gone before restoring isolation")
            }
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            TestPrefsOverride.active = priorDefaults
            for (key, value) in environment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            defaults.removePersistentDomain(forName: suite)
            // Preserve owned fake-process receipts for cohort closure review.
            // The native runner owns this fixture's private TMP root.
        }
    }

    private func editor(_ view: NSView) -> ComposerTextView? {
        if let value = view as? ComposerTextView { return value }
        return view.subviews.lazy.compactMap(editor).first
    }

    /// Upper bound for every wait in this class. Waits return the moment their
    /// state is reached, so a generous bound costs nothing when the machine is
    /// quiet and keeps a loaded machine (peer spawn, run-loop starvation) from
    /// turning a slow-but-correct run into a failure. It is a hang guard, not a
    /// timing assumption. COMPOSER_RECALL_TEST_WAIT_SECONDS overrides it.
    static let waitBound: TimeInterval = {
        ProcessInfo.processInfo.environment["COMPOSER_RECALL_TEST_WAIT_SECONDS"].flatMap(TimeInterval.init) ?? 45
    }()

    /// On timeout the failure names the call site (line) and the measured wait,
    /// so a loaded-machine miss is distinguishable from a logic failure.
    ///
    /// Sleep does not publish a recall. Up, Down, and Escape defer the hook
    /// onto a MainActor task, and the native field copies the draft only in
    /// updateNSView. These hosts sit offscreen and cannot become key, so a
    /// loaded machine skips their layout: historyIndex moves while field.string
    /// stays on the stash for the whole bound. Yield runs the deferred hook,
    /// then layout applies the binding. The run-loop slice still waits on
    /// owned child processes. A met condition returns before any of that.
    private func until(_ condition: @MainActor () -> Bool, file: StaticString = #filePath, line: UInt = #line) async throws -> Bool {
        let start = ProcessInfo.processInfo.systemUptime
        let deadline = start + Self.waitBound
        while !condition(), ProcessInfo.processInfo.systemUptime < deadline {
            await Task.yield()
            pumpOffscreenHosts()
            if condition() { break }
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        let met = condition()
        if !met {
            let waited = ProcessInfo.processInfo.systemUptime - start
            XCTFail("WAIT_TIMEOUT line=\(line) waited=\(String(format: "%.2f", waited))s bound=\(Self.waitBound)s offscreen=\(offscreenHostCount)", file: file, line: line)
        }
        return met
    }

    /// Fixture windows only. A production window can become key; forcing
    /// layout on every window would disturb other suites that share this process.
    private func pumpOffscreenHosts() {
        for case let window as OffscreenWindow in NSApp.windows {
            window.contentView?.layoutSubtreeIfNeeded()
        }
    }

    private var offscreenHostCount: Int {
        NSApp.windows.reduce(0) { $0 + ($1 is OffscreenWindow ? 1 : 0) }
    }

    private func recallWitness(_ fixture: Fixture, _ field: ComposerTextView) -> String {
        let index = fixture.driver.pane.map { $0.historyIndex.map(String.init) ?? "nil" } ?? "no-pane"
        return "field=\(field.string) index=\(index) recalling=\(field.isRecalling)"
    }

    private func admittedEditor(_ fixture: Fixture) async throws -> ComposerTextView {
        let ready = try await until {
            fixture.host.layoutSubtreeIfNeeded()
            let inputsAdmitted = fixture.matrixUserCount.map { expected in
                fixture.chat.messages.filter { $0.role == "user" }.count == expected
            } ?? (fixture.chat.savedHistory != nil)
            return fixture.driver.pane != nil && inputsAdmitted
                && !fixture.chat.loading && !fixture.chat.busy && self.editor(fixture.host) != nil
        }
        guard ready else { throw NSError(domain: "ComposerRecallFixture", code: 2,
            userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: mounted typed replay was not admitted"]) }
        return try XCTUnwrap(editor(fixture.host))
    }

    @discardableResult private func up(_ field: ComposerTextView) throws -> Bool {
        field.setSelectedRange(NSRange(location: 0, length: 0))
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        let consumed = coordinator.textView(field, doCommandBy: #selector(NSResponder.moveUp(_:)))
        XCTAssertTrue(consumed, "Actual mounted Up selector must be consumed")
        return consumed
    }

    func testMountedRepeatedUpCoalescesPendingOlderRead() async throws {
        let fixture = try Fixture(gatePage: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        try up(field)
        let admitted = try await until { fixture.pageRequestCount == 1 && fixture.driver.pane?.historyRecallRequest != nil }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: first actual page read must reach its private gate"); return }
        XCTAssertTrue(fixture.pageArgumentShapesValid)
        let originalRecall = try XCTUnwrap(field.onRecall)
        var secondCallbackCount = 0
        field.onRecall = { secondCallbackCount += 1; originalRecall() }
        try up(field)
        let secondDelivered = try await until { secondCallbackCount == 1 }
        guard secondDelivered else { XCTFail("INSTRUMENT_INVALID: second native selector did not invoke its original production callback"); return }
        let remainedPending = fixture.driver.pane?.historyRecallRequest != nil
        XCTAssertTrue(fixture.releasePage(), "Own admitted gate must be released")
        let recalled = try await until { field.string == fixture.newestText }
        let closed = try await until { fixture.pageIsClosed }
        print("COMPOSER_RECALL_EDGE repeatedUp requests=\(fixture.pageRequestCount) pendingAfterSecond=\(remainedPending) recalled=\(recalled) pageClosed=\(closed)")
        XCTAssertTrue(remainedPending, "Repeated Up must coalesce with its pending read, not cancel the only recall")
        XCTAssertEqual(fixture.pageRequestCount, 1)
        XCTAssertTrue(recalled, "One pending read must eventually satisfy repeated Up")
        XCTAssertTrue(closed)
    }

    func testMountedEditedCompletionRetainsCachedOlderInputsForNextUp() async throws {
        let fixture = try Fixture(includeUserInTail: true, gatePage: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        try up(field)
        guard try await until({ field.string == fixture.newestText }) else {
            XCTFail("INSTRUMENT_INVALID: initial in-tail selection was not admitted"); return
        }
        try up(field)
        let admitted = try await until { fixture.pageRequestCount == 1 && fixture.driver.pane?.historyRecallRequest != nil }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: older read must reach its private gate"); return }
        XCTAssertTrue(fixture.pageArgumentShapesValid)
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        let edit = "Synthetic pending native edit"
        field.insertText(edit, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
        XCTAssertTrue(coordinator.hasPendingNativeSync, "Native edit must still occupy the450ms debounce window")
        XCTAssertFalse(fixture.driver.pane!.draft.utf8.elementsEqual(edit.utf8))
        XCTAssertTrue(fixture.releasePage())
        let completed = try await until { fixture.pageIsClosed && fixture.driver.pane?.historyRecallRequest == nil }
        guard completed else { XCTFail("INSTRUMENT_INVALID: owned page read must close and finish its publication decision"); return }
        XCTAssertEqual(field.string, edit, "The completion must retain unpublished native typing")
        XCTAssertTrue(fixture.driver.pane!.draft.utf8.elementsEqual(edit.utf8))
        XCTAssertEqual(fixture.chat.composerRecallEntries().count, 3, "Older inputs must actually reach the production cache")
        try up(field)
        let closestCached = try await until { field.string == "Synthetic recalled input 2" }
        print("COMPOSER_RECALL_EDGE cachedUnshown requests=\(fixture.pageRequestCount) cached=\(fixture.chat.composerRecallEntries().count) closestRecalled=\(closestCached)")
        XCTAssertTrue(closestCached, "Next Up must use the closest cached older input whose previous publication was safely refused")
        XCTAssertEqual(fixture.pageRequestCount, 1, "Already-cached inputs must not require another EOF read")
    }

    func testMountedUpRecallsInputOutsideFortyActivityReplayRows() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let ready = try await until {
            fixture.host.layoutSubtreeIfNeeded()
            return fixture.driver.pane != nil && fixture.chat.savedHistory != nil
                && !fixture.chat.loading && !fixture.chat.busy && self.editor(fixture.host) != nil
        }
        guard ready else {
            XCTFail("INSTRUMENT_INVALID: typed40 replay, ready and actual mounted composer were not admitted")
            return
        }
        XCTAssertEqual(fixture.chat.messages.count, 40)
        XCTAssertTrue(fixture.chat.messages.allSatisfy { $0.role == "history_activity" })
        XCTAssertEqual(fixture.chat.savedHistory?.metadata.hasMore, true)
        XCTAssertEqual(fixture.chat.permissionCommandemPath, fixture.executable.path)
        let field = try XCTUnwrap(editor(fixture.host))
        XCTAssertEqual(field.string, "")
        XCTAssertNotNil(field.onRecall)
        field.setSelectedRange(NSRange(location: 0, length: 0))
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        let consumed = coordinator.textView(field, doCommandBy: #selector(NSResponder.moveUp(_:)))
        XCTAssertTrue(consumed, "The actual mounted native selector must be delivered")
        let recalled = try await until { field.string == fixture.newestText }
        let requested = FileManager.default.fileExists(atPath: fixture.root.appendingPathComponent("page.requests").path)
        print("COMPOSER_RECALL fixture=typed40_admitted selectorConsumed=\(consumed) olderRequest=\(requested) recalled=\(recalled)")
        XCTAssertTrue(recalled,
                      "Up must retrieve the newest user input behind an activity-only initial replay; transcript activity is not the input history")
    }

    func testMountedUpRecallsUserAlreadyInsideReplayWithoutPageRead() async throws {
        let fixture = try Fixture(includeUserInTail: true)
        defer { fixture.close() }
        let ready = try await until {
            fixture.host.layoutSubtreeIfNeeded()
            return fixture.driver.pane != nil && fixture.chat.savedHistory != nil
                && !fixture.chat.loading && !fixture.chat.busy && self.editor(fixture.host) != nil
        }
        guard ready else {
            XCTFail("INSTRUMENT_INVALID: in-tail user opposite must admit replay, ready and mounted composer")
            return
        }
        XCTAssertEqual(fixture.chat.messages.count, 40)
        XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.count, 1)
        let field = try XCTUnwrap(editor(fixture.host))
        XCTAssertEqual(field.string, "")
        field.setSelectedRange(NSRange(location: 0, length: 0))
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        let consumed = coordinator.textView(field, doCommandBy: #selector(NSResponder.moveUp(_:)))
        XCTAssertTrue(consumed)
        let recalled = try await until { field.string == fixture.newestText }
        let requested = FileManager.default.fileExists(atPath: fixture.root.appendingPathComponent("page.requests").path)
        print("COMPOSER_RECALL fixture=in_tail_user selectorConsumed=\(consumed) olderRequest=\(requested) recalled=\(recalled)")
        XCTAssertTrue(recalled, "An already-replayed user input must remain recallable")
        XCTAssertFalse(requested, "Existing recall must not fetch an older page unnecessarily")
    }

    /// Only Codex's paged historical stream owns source identities. Other
    /// adapters use the documented neutral thinking/message envelopes.
    private static func matrixWireRows(_ rows: [[String: Any]], agent: String) throws -> [[String: Any]] {
        try rows.map { row in
            let role = try XCTUnwrap(row["role"] as? String)
            let historical = (row["historical"] as? Bool) == true
            var wire: [String: Any] = ["text": try XCTUnwrap(row["text"] as? String), "historical": historical]
            if role == "history_activity" {
                let kind = try XCTUnwrap(row["history_activity_kind"] as? String)
                guard kind == "thinking" else {
                    throw NSError(domain: "ComposerRecallFixture", code: 4,
                        userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: unsupported corpus activity mapping"])
                }
                if agent == "codex" {
                    wire["event"] = "history_activity"
                    wire["role"] = "assistant"
                    wire["history_activity_kind"] = kind
                    wire["history_partial"] = true
                } else { wire["event"] = "thinking" }
            } else { wire["event"] = "message"; wire["role"] = role }
            if agent == "codex", historical {
                wire["source_id"] = try XCTUnwrap(row["id"] as? String)
                wire["record_revision"] = "r1"
            }
            return wire
        }
    }

    private func assertNeutralUnmountedCase(_ item: [String: Any]) async throws {
        let agent = try XCTUnwrap(item["provider"] as? String)
        let caseID = try XCTUnwrap(item["id"] as? String)
        let rows = try XCTUnwrap(item["messages"] as? [[String: Any]])
        let newestIDs = try XCTUnwrap(item["expected_newest_first"] as? [String])
        let expected = try newestIDs.reversed().map { id in
            try XCTUnwrap(rows.first { ($0["id"] as? String) == id }?["text"] as? String)
        }
        let namespace = "synthetic-neutral-" + UUID().uuidString
        let session = "synthetic-neutral-session-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(namespace, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: namespace))
        let priorDefaults = TestPrefsOverride.active
        let priorJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        let chat = CommandemChat()
        defer {
            chat.stop()
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: namespace)
        }
        ChatAutoContinuePrefs.setDefaultOn(false)
        ChatAutoContinuePrefs.setArmed(false, for: namespace)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        chat.registryProject = namespace
        chat.registryPreferenceKey = namespace
        chat.registryAgent = agent
        // A nil executable and no registry registration guarantee this generic
        // decoder sample cannot spawn or claim a provider picker/UI route.
        chat.setLastStartArgsForTesting(commandemPath: nil, project: namespace, agent: agent)
        chat.testPrepareForStart(resume: session, fork: false, project: namespace)
        chat.testSetSessionID(session)
        chat.handle(try JSONSerialization.data(withJSONObject: ["event": "hello", "provider": agent,
            "account": "default", "project": namespace, "resumed": session, "incognito": false]))
        for wire in try Self.matrixWireRows(rows, agent: agent) {
            chat.handle(try JSONSerialization.data(withJSONObject: wire))
        }
        chat.handle(Data("{\"event\":\"ready\"}".utf8))
        let admitted = try await until {
            chat.messages.filter { $0.role == "user" }.count == expected.count && !chat.loading && !chat.busy
        }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: unmounted neutral inputs not admitted: \(caseID)"); return }
        let users = chat.messages.filter { $0.role == "user" }
        let entries = chat.composerRecallEntries()
        XCTAssertEqual(users.map(\.text), expected, caseID)
        XCTAssertEqual(entries.map(\.text), expected, caseID)
        XCTAssertEqual(entries.map(\.id), users.map { $0.id.uuidString }, caseID)
        XCTAssertEqual(Set(entries.map(\.id)).count, expected.count, caseID)
        XCTAssertTrue(chat.messages.allSatisfy { $0.sourceID.isEmpty })
        XCTAssertNil(chat.processIdentifierForTesting)
        print("COMPOSER_RECALL_MATRIX_NEUTRAL case=\(caseID) handlerAgent=\(agent) mounted=false providerRegistered=false inputs=\(expected.count) evidence=neutral_shape_only")
    }

    func testMountedAgentIngestionMatrixTraversesAllInputsAndRestoresStash() async throws {
        let repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let corpus = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf:
            repository.appendingPathComponent("contract/fixtures/composer_recall/v1.json"))) as? [String: Any])
        let cases = try XCTUnwrap(corpus["cases"] as? [[String: Any]])
        for item in cases {
            let agent = try XCTUnwrap(item["provider"] as? String)
            guard ChatAgentPrefs.builtIn.contains(agent) else {
                try await assertNeutralUnmountedCase(item)
                continue
            }
            // One selected agent/session/hello/replay from construction, with
            // no under-host identity mutation and no cross-case runtime reuse.
            let fixture = try Fixture(matrixCase: item)
            defer { fixture.close() }
            let field = try await admittedEditor(fixture)
            let originalOwnedPID = try XCTUnwrap(fixture.chat.processIdentifierForTesting)
            let caseID = try XCTUnwrap(item["id"] as? String)
            let rows = try XCTUnwrap(item["messages"] as? [[String: Any]])
            let newestIDs = try XCTUnwrap(item["expected_newest_first"] as? [String])
            let expected = try newestIDs.map { id in
                try XCTUnwrap(rows.first { ($0["id"] as? String) == id }?["text"] as? String)
            }
            XCTAssertEqual(fixture.state.chatAgent, agent)
            XCTAssertEqual(fixture.chat.registryAgent, agent)
            XCTAssertEqual(fixture.chat.sessionID, fixture.session)
            XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.map(\.text), Array(expected.reversed()), caseID)
            print("COMPOSER_RECALL_MATRIX_ADMISSION case=\(caseID) wireCount=\(rows.count) committedMessageCount=\(fixture.chat.messages.count) userCount=\(expected.count)")
            let stash = "Synthetic stashed draft " + caseID
            field.insertText(stash, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
            XCTAssertTrue(ComposerFlushRegistry.flushIfMounted(fixture.namespace))
            for (offset, text) in expected.enumerated() {
                try up(field)
                let targetIndex = expected.count - 1 - offset
                let recalled = try await until { field.string == text && fixture.driver.pane?.historyIndex == targetIndex }
                XCTAssertTrue(recalled, "Newest-first actual mounted recall: \(caseID) \(recallWitness(fixture, field))")
            }
            let entries = try XCTUnwrap(fixture.driver.pane?.historyEntries)
            XCTAssertEqual(entries.count, expected.count, caseID)
            XCTAssertEqual(entries.map(\.text), Array(expected.reversed()), caseID)
            XCTAssertEqual(Set(entries.map(\.id)).count, expected.count, "Equal text must not collapse distinct input identities: \(caseID)")
            if agent == "codex" {
                let expectedHistoricalIDs = rows.filter {
                    ($0["role"] as? String) == "user" && ($0["historical"] as? Bool) == true
                }.compactMap { $0["id"] as? String }
                XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" && $0.historical }.map(\.sourceID), expectedHistoricalIDs)
            } else { XCTAssertTrue(fixture.chat.messages.allSatisfy { $0.sourceID.isEmpty }) }
            XCTAssertEqual(fixture.driver.pane?.historyIndex, 0, caseID)
            for (offset, text) in expected.dropLast().reversed().enumerated() {
                XCTAssertTrue(try selector(field, #selector(NSResponder.moveDown(_:))))
                let recalled = try await until { field.string == text && fixture.driver.pane?.historyIndex == offset + 1 }
                XCTAssertTrue(recalled, "\(caseID) \(recallWitness(fixture, field))")
            }
            XCTAssertTrue(try selector(field, #selector(NSResponder.moveDown(_:))))
            let restored = try await until { field.string == stash && fixture.driver.pane?.historyIndex == nil }
            XCTAssertTrue(restored, "Down restores exact stash: \(caseID) \(recallWitness(fixture, field))")
            try up(field)
            guard try await until({ fixture.driver.pane?.historyIndex != nil }) else {
                XCTFail("INSTRUMENT_INVALID: second cycle not admitted: \(caseID)"); return
            }
            XCTAssertTrue(try selector(field, #selector(NSResponder.cancelOperation(_:))))
            let escapeRestored = try await until { field.string == stash && fixture.driver.pane?.historyIndex == nil }
            XCTAssertTrue(escapeRestored, "Escape restores exact stash: \(caseID) \(recallWitness(fixture, field))")
            XCTAssertEqual(fixture.chat.processIdentifierForTesting, originalOwnedPID, "One matrix case must never restart its owned peer")
            XCTAssertEqual(fixture.pageRequestCount, 0)
            print("COMPOSER_RECALL_MATRIX case=\(caseID) handlerAgent=\(agent) mounted=true sameOwnedPID=\(fixture.chat.processIdentifierForTesting == originalOwnedPID) inputs=\(expected.count) requests=\(fixture.pageRequestCount)")
        }
    }

    @discardableResult private func selector(_ field: ComposerTextView, _ action: Selector) throws -> Bool {
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        return coordinator.textView(field, doCommandBy: action)
    }

    func testMountedSecondLineUpRetainsCaretNavigation() async throws {
        let fixture = try Fixture(includeUserInTail: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        let draft = "Synthetic first line\nSynthetic second line"
        field.insertText(draft, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted(fixture.namespace))
        field.setSelectedRange(NSRange(location: (draft as NSString).length, length: 0))
        XCTAssertFalse(try selector(field, #selector(NSResponder.moveUp(_:))), "Second-line Up belongs to native caret movement")
        XCTAssertTrue(field.string.utf8.elementsEqual(draft.utf8))
        XCTAssertNil(fixture.driver.pane?.historyIndex)
        XCTAssertEqual(fixture.pageRequestCount, 0)
    }

    func testMountedBusyUpRecallsInTailWithoutWritingOrRewinding() async throws {
        try await assertBusyRecall(includeUserInTail: true)
        let repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let corpus = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf:
            repository.appendingPathComponent("contract/fixtures/composer_recall/v1.json"))) as? [String: Any])
        let cases = try XCTUnwrap(corpus["cases"] as? [[String: Any]])
        let claude = try XCTUnwrap(cases.first { ($0["provider"] as? String) == "claude" })
        try await assertBusyRecall(matrixCase: claude, sendFollowup: true)
    }

    func testMountedBusyUpRecallsOlderInputWithoutWritingOrRewinding() async throws {
        try await assertBusyRecall()
    }

    private func assertBusyRecall(includeUserInTail: Bool = false,
                                  matrixCase: [String: Any]? = nil,
                                  sendFollowup: Bool = false) async throws {
        let fixture = try Fixture(includeUserInTail: includeUserInTail, matrixCase: matrixCase)
        defer { fixture.chat.busy = false; fixture.close() }
        let field = try await admittedEditor(fixture)
        let originalPID = try XCTUnwrap(fixture.chat.processIdentifierForTesting)
        let originalUserCount = fixture.chat.messages.filter { $0.role == "user" }.count
        XCTAssertEqual(field.string, "", "Owner reproduction requires an empty composer")
        XCTAssertEqual(fixture.stdinReceiptCount, 0)
        if sendFollowup {
            XCTAssertEqual(fixture.agent, "claude")
            XCTAssertTrue(try XCTUnwrap(fixture.driver.pane).canEditWithRewind,
                          "INSTRUMENT_INVALID: Claude control must support rewind before the busy guard")
            XCTAssertNotNil(fixture.chat.composerRecallEntries().last?.rewindBeforeIndex,
                            "INSTRUMENT_INVALID: unpaged input must carry the actual rewind ordinal whose busy use is unsafe")
        }
        let idleObserved = try await until { fixture.driver.busyObservation == false }
        guard idleObserved else {
            XCTFail("INSTRUMENT_INVALID: outer mounted SwiftUI witness did not observe idle"); return
        }
        let idleObservationCount = fixture.driver.busyObservationCount
        fixture.chat.busy = true
        // This witness records the actual mounted SwiftUI transition only.
        // It does not claim pixels, accessibility visibility or keyDown proof.
        let busyObserved = try await until {
            fixture.host.layoutSubtreeIfNeeded()
            return fixture.driver.busyObservation == true
                && fixture.driver.busyObservationCount > idleObservationCount
        }
        guard busyObserved else {
            XCTFail("INSTRUMENT_INVALID: outer mounted SwiftUI witness did not observe the busy transition"); return
        }
        print("COMPOSER_RECALL_BUSY_ADMISSION agent=\(fixture.agent) mountedBusyTransitionObserved=true observationCount=\(fixture.driver.busyObservationCount) emptyComposer=\(field.string.isEmpty)")
        try up(field) // actual native delegate dispatch; not physical keyboard proof
        let recalled = try await until { field.string == fixture.newestText }
        print("COMPOSER_RECALL_BUSY agent=\(fixture.agent) initialUsers=\(originalUserCount) selectorDispatched=true recalled=\(recalled) busy=\(fixture.chat.busy) pageRequests=\(fixture.pageRequestCount) stdinReads=\(fixture.stdinReceiptCount)")
        XCTAssertTrue(recalled, "Empty-composer Up must recall prior input while the agent is working")
        XCTAssertTrue(fixture.chat.busy, "Recall is a local read, never a provider completion")
        XCTAssertEqual(fixture.chat.processIdentifierForTesting, originalPID)
        XCTAssertEqual(fixture.stdinReceiptCount, 0, "Up alone must not write any provider instruction")
        XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.count, originalUserCount,
                       "Recalling does not append a sent user turn")
        guard recalled else { return } // semantic RED must not cascade into a fabricated send
        XCTAssertNil(fixture.driver.pane?.rewindBeforeIndex, "Busy recall must never arm edit-and-rewind")
        let expectedPageReads = originalUserCount == 0 ? 1 : 0
        XCTAssertEqual(fixture.pageRequestCount, expectedPageReads)
        if expectedPageReads == 1 { XCTAssertTrue(fixture.pageArgumentShapesValid) }
        guard try await until({ field.isRecalling }) else {
            XCTFail("INSTRUMENT_INVALID: recalled native field did not receive cycling state"); return
        }
        XCTAssertTrue(try selector(field, #selector(NSResponder.moveDown(_:))))
        let restored = try await until { field.string == "" && fixture.driver.pane?.historyIndex == nil }
        XCTAssertTrue(restored, "Down must restore the owner's exact empty stash while busy")
        XCTAssertTrue(fixture.chat.busy)
        XCTAssertEqual(fixture.stdinReceiptCount, 0)
        XCTAssertEqual(fixture.chat.processIdentifierForTesting, originalPID)
        XCTAssertNil(fixture.driver.pane?.rewindBeforeIndex)
        guard sendFollowup, restored else { return }

        // The unpaged Claude ordinal is the opposed unsafe-rewind control.
        // An intentional follow-up must go to the same owned fake stdin,
        // never stop/rewind the working process. No real provider is involved.
        try up(field)
        guard try await until({ field.string == fixture.newestText }) else {
            XCTFail("Intentional new follow-up needs the recalled input"); return
        }
        guard fixture.driver.pane?.rewindBeforeIndex == nil else {
            XCTFail("Busy recalled text armed a rewind instead of a new follow-up"); return
        }
        let send = try XCTUnwrap(field.onSend)
        send()
        let queued = try XCTUnwrap(fixture.chat.messages.last { $0.role == "user" })
        XCTAssertEqual(queued.text, fixture.newestText)
        XCTAssertTrue(queued.queued, "A follow-up to the working provider must enter the normal queued send path")
        let written = try await until { fixture.stdinReceiptCount == 1 }
        XCTAssertTrue(written, "Intentional follow-up must reach only the existing owned fake stdin")
        XCTAssertEqual(fixture.chat.processIdentifierForTesting, originalPID)
        XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.count, originalUserCount + 1)
        XCTAssertNil(fixture.driver.pane?.rewindBeforeIndex)
        print("COMPOSER_RECALL_BUSY_FOLLOWUP agent=claude queuedNewTurn=\(queued.queued) ownedStdinRead=\(written) sameOwnedPID=\(fixture.chat.processIdentifierForTesting == originalPID) noRewind=true")
    }

    func testMountedPendingNativeEditSurvivesPageCompletion() async throws {
        try await pendingEdit(composedBase: "Synthetic base draft", nativeEdit: "Synthetic newly typed draft")
    }

    func testMountedCanonicallyEquivalentNativeBytesSurvivePageCompletion() async throws {
        let base = "Synthetic caf\u{00e9}"
        let edit = "Synthetic cafe\u{0301}"
        XCTAssertEqual(base, edit, "The opposed treatment must be canonically equal in Swift")
        XCTAssertFalse(base.utf8.elementsEqual(edit.utf8), "Its bytes must still discriminate the edit fence")
        try await pendingEdit(composedBase: base, nativeEdit: edit)
    }

    private func pendingEdit(composedBase: String, nativeEdit: String) async throws {
        let fixture = try Fixture(gatePage: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        field.insertText(composedBase, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted(fixture.namespace))
        try up(field)
        let admitted = try await until { fixture.pageRequestCount == 1 && fixture.driver.pane?.historyRecallRequest != nil }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: pending edit gate not admitted"); return }
        let coordinator = try XCTUnwrap(field.delegate as? ComposerField.Coordinator)
        let treatmentTime = ProcessInfo.processInfo.systemUptime
        field.insertText(nativeEdit, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
        XCTAssertTrue(coordinator.hasPendingNativeSync)
        XCTAssertFalse(fixture.driver.pane!.draft.utf8.elementsEqual(nativeEdit.utf8), "Binding must still contain pre-debounce bytes")
        XCTAssertTrue(fixture.releasePage())
        let releasedWithinDebounce = ProcessInfo.processInfo.systemUptime - treatmentTime < 0.450
        XCTAssertTrue(releasedWithinDebounce, "INSTRUMENT_INVALID: gate must release inside the actual450ms debounce")
        let completed = try await until {
            fixture.pageIsClosed && fixture.driver.pane?.historyRecallRequest == nil
                && fixture.driver.pane?.historyRecallTask == nil && fixture.chat.composerRecallEntries().count == 3
        }
        guard completed else { XCTFail("INSTRUMENT_INVALID: edit check requires an actual completed publication decision"); return }
        XCTAssertTrue(field.string.utf8.elementsEqual(nativeEdit.utf8), "Completion must never overwrite new native bytes")
        XCTAssertTrue(fixture.driver.pane!.draft.utf8.elementsEqual(nativeEdit.utf8))
        XCTAssertEqual(fixture.pageRequestCount, 1)
        XCTAssertTrue(fixture.pageArgumentShapesValid)
        print("COMPOSER_RECALL_DRAFT releasedWithinDebounce=\(releasedWithinDebounce) pageGone=\(fixture.pageIsClosed) nativeBytesPreserved=\(field.string.utf8.elementsEqual(nativeEdit.utf8))")
    }

    func testMountedDownIntentionallyCancelsPendingRecall() async throws {
        try await cancelPending(#selector(NSResponder.moveDown(_:)))
    }

    func testMountedEscapeIntentionallyCancelsPendingRecall() async throws {
        try await cancelPending(#selector(NSResponder.cancelOperation(_:)))
    }

    private func cancelPending(_ action: Selector) async throws {
        let fixture = try Fixture(gatePage: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        let stash = "Synthetic stash before cancellation"
        field.insertText(stash, replacementRange: NSRange(location: 0, length: field.string.utf16.count))
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted(fixture.namespace))
        try up(field)
        let admitted = try await until { fixture.pageRequestCount == 1 && fixture.driver.pane?.historyRecallRequest != nil && field.isRecalling }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: cancellation requires admitted pending native recall"); return }
        let original = action == #selector(NSResponder.moveDown(_:))
            ? try XCTUnwrap(field.onRecallForward) : try XCTUnwrap(field.onRecallCancel)
        var delivered = 0
        let wrapper = { delivered += 1; original() }
        if action == #selector(NSResponder.moveDown(_:)) { field.onRecallForward = wrapper }
        else { field.onRecallCancel = wrapper }
        XCTAssertTrue(try selector(field, action))
        guard try await until({ delivered == 1 && fixture.driver.pane?.historyRecallRequest == nil }) else {
            XCTFail("INSTRUMENT_INVALID: cancellation callback was not delivered"); return
        }
        _ = fixture.releasePage()
        let pageGone = try await until { fixture.pageIsClosed }
        XCTAssertTrue(pageGone)
        XCTAssertTrue(field.string.utf8.elementsEqual(stash.utf8))
        XCTAssertNil(fixture.driver.pane?.historyIndex)
        XCTAssertEqual(fixture.pageRequestCount, 1)
        XCTAssertTrue(fixture.pageArgumentShapesValid)
    }

    func testMountedRecalledInputCapturesOnlyItsOwnedComposer() async throws {
        let fixture = try Fixture(includeUserInTail: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        try up(field)
        guard try await until({ field.string == fixture.newestText }) else {
            XCTFail("INSTRUMENT_INVALID: synthetic recalled input not visible for owned capture"); return
        }
        field.layoutSubtreeIfNeeded()
        let bounds = field.bounds
        guard bounds.width > 0, bounds.height > 0, bounds.width <= 2000, bounds.height <= 2000,
              let bitmap = field.bitmapImageRepForCachingDisplay(in: bounds) else {
            XCTFail("INSTRUMENT_INVALID: own mounted composer has no bounded capture surface"); return
        }
        field.cacheDisplay(in: bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        let path = fixture.root.appendingPathComponent("synthetic-recalled-composer.png")
        try png.write(to: path, options: [.atomic])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        let attachment = XCTAttachment(contentsOfFile: path)
        attachment.name = "synthetic-recalled-composer"
        attachment.lifetime = .keepAlways
        add(attachment)
        print("COMPOSER_RECALL_CAPTURE ownViewOnly=true synthetic=true path=\(path.path) pixels=\(bitmap.pixelsWide)x\(bitmap.pixelsHigh) bytes=\(png.count)")
    }

    func testMountedActualSendWritesOwnedPipeAndBecomesNewestRecall() async throws {
        let fixture = try Fixture(includeUserInTail: true)
        defer { fixture.close() }
        let field = try await admittedEditor(fixture)
        let priorPID = try XCTUnwrap(fixture.chat.processIdentifierForTesting)
        let initialUsers = fixture.chat.messages.filter { $0.role == "user" }
        XCTAssertEqual(initialUsers.count, 1)
        let liveText = "Synthetic owned live sent input"
        // Existing route-completion seam skips classifier/restart work; the
        // actual production send still appends, serializes and writes stdin.
        fixture.chat.send(liveText, tierRouted: true)
        let sent = try await until {
            fixture.liveInputReceiptCount == 1 && !fixture.chat.busy
                && fixture.chat.messages.last(where: { $0.role == "user" })?.text == liveText
        }
        guard sent else { XCTFail("INSTRUMENT_INVALID: actual send must append the user and reach the exact owned stdin reader"); return }
        let actualUser = try XCTUnwrap(fixture.chat.messages.last { $0.role == "user" })
        XCTAssertFalse(actualUser.historical)
        XCTAssertFalse(initialUsers.map(\.id).contains(actualUser.id))
        XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.count, 2)
        XCTAssertEqual(fixture.chat.processIdentifierForTesting, priorPID, "The live-send proof must not restart a provider")
        try up(field)
        let recalled = try await until { field.string == liveText && fixture.driver.pane?.historyIndex == 1 }
        XCTAssertTrue(recalled, "A user sent through actual stdin must immediately become newest composer input")
        XCTAssertEqual(fixture.driver.pane?.historyEntries.last?.id, actualUser.id.uuidString)
        XCTAssertEqual(fixture.pageRequestCount, 0)
        print("COMPOSER_RECALL_LIVE_SENT actualUserAppend=true ownedStdinRead=\(fixture.liveInputReceiptCount == 1) sameOwnedPID=\(fixture.chat.processIdentifierForTesting == priorPID) recalled=\(recalled) evidence=canonical_actual_codex_send_no_vendor")
    }
}
