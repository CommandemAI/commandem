import Darwin
import Foundation
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LiveChatRelaunchRuntimeTests: XCTestCase {
    @MainActor private struct Fixture {
        let root: URL
        let directory: URL
        let defaults: UserDefaults
        let model: CommandemModel
        let cli: URL
        let project: String
        let keys: [String]
        func observed(_ index: Int, live: Bool = true, midTurn: Bool = false, sid: String? = nil) -> LiveChatRelaunchPlan.Observed {
            let quit = Date(timeIntervalSince1970: 1_800_000_000)
            return .init(project: project, namespace: keys[index], agent: "codex", account: "default",
                sessionID: sid ?? "owned-relaunch-\(index)", live: live, midTurn: midTurn, privacy: "standard",
                lastTurnAt: quit.addingTimeInterval(-3600), quitAt: quit)
        }
        func seed(_ tabs: [LiveChatRelaunchPlan.Observed]) {
            XCTAssertTrue(LiveChatRelaunchFile.write(tabs, directory: directory))
        }
        func calls(_ file: String = "calls") -> [[String: Any]] {
            guard let bytes = try? Data(contentsOf: root.appendingPathComponent(file)) else { return [] }
            return bytes.split(separator: 10).compactMap { (try? JSONSerialization.jsonObject(with: Data($0))) as? [String: Any] }
        }
        func recovery() -> LiveChatRelaunchRecovery {
            let value = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: directory))
            value.prepare(); return value
        }
    }
    private func wait(_ condition: () -> Bool) async -> Bool {
        let end = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            if condition() { return true }
            try? await Task.sleep(for: .milliseconds(10))
        } while ProcessInfo.processInfo.systemUptime < end
        return condition()
    }
    private func fixture(agent: String = "codex", sessionEvent: Bool = true, tabs: Int = 3, _ body: @MainActor (Fixture) async throws -> Void) async throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_LIVE_RELAUNCH_TEST"] == "1" else {
            throw XCTSkip("Dedicated private relaunch process fixture only")
        }
        guard TestPrefsOverride.active == nil, ChatRegistry.shared.allChats().isEmpty else {
            XCTFail("INSTRUMENT_INVALID: dedicated owned native process required"); return
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("live-relaunch-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let suite = "live-relaunch-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let oldDefaults = TestPrefsOverride.active, oldJournal = InteractionEventJournal.pathOverride
        let oldRecovery = LiveChatRelaunchRecovery.active
        let env: [String: String?] = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"].map { ($0, getenv($0).map { String(cString: $0) }) })
        for name in env.keys { setenv(name, root.path, 1) }
        TestPrefsOverride.active = defaults; ChatTabStore.resetForTesting()
        ChatRegistry.shared.resetStartupHistoryForTesting()
        InteractionEventJournal.pathOverride = root.appendingPathComponent("journal")
        InteractionEventJournal.resetForTesting()
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        defaults.set(false, forKey: RelaunchResumePrefs.key) // fixtures spend no turn unless a test turns it on
        RelaunchResumePrefs.undoSecondsForTesting = 0
        defaults.set("guarded", forKey: "commandem.chatAutonomy")
        defaults.set(false, forKey: "commandem.dualPaneDefault")
        ChatAutoContinuePrefs.setDefaultOn(false)
        let project = "owned-relaunch-" + UUID().uuidString
        for _ in 1..<max(1, tabs) { ChatTabStore.addTab(to: project) }
        let keys = (0..<max(1, tabs)).map { ChatRegistry.chatTabKey(paneKey: project, tab: $0) }
        for (i, key) in keys.enumerated() {
            ChatAgentPrefs.setAgent(agent, for: key)
            ChatLiveSessionPrefs.set("owned-relaunch-\(i)", for: project, agent: agent, preferenceKey: key)
            let state = ChatRegistry.shared.viewState(project: project, key: key)
            state.chatAgent = agent; state.chatMode = "default"
            state.chatPick = .providerResume(agent, "owned-relaunch-\(i)")
        }
        ChatTabStore.select(0, in: project)
        defaults.set(project, forKey: "commandem.lastSelection")
        let cli = root.appendingPathComponent("commandem")
        var receiver = #"""
        #!/usr/bin/python3
        import os, sys, json, select, time
        os.umask(0o077)
        root = os.path.dirname(os.path.realpath(__file__))
        args = sys.argv[1:]
        verb = args[0]
        flag = '--session' if verb == 'sessions' else '--resume'
        if flag not in args: sys.exit(91)
        sid = args[args.index(flag)+1]
        if sid not in ['owned-relaunch-%d' % i for i in range(OWNED_TABS)]: sys.exit(92)
        if verb == 'sessions':
            if os.path.exists(root+'/refuse-history'): sys.exit(94)
            rows = [{'event':'message','role':'user','text':'Owned task','historical':True,'source_id':sid+'-user','record_revision':'owned-1'},
                    {'event':'message','role':'assistant','text':'Working on the owned task.','historical':True,'source_id':sid+'-assistant','record_revision':'owned-2'}]
            page = {'schema_version':1,'provider':'codex','account':'default','session':sid,'representation':'response_item','source_current':True,'rows':rows,
                    'has_more':False,'body_preview_limited':False,'accounting':{'lookup_unbounded':True,'lookup_microseconds':0,'source_bytes':1,'metadata_bytes':1,'witness_bytes':1,'discovery_bytes':1,'decoded_records':2}}
            print(json.dumps({'schema_version':1,'history_page':page}),flush=True)
            sys.exit(0)
        if verb != 'chat': sys.exit(93)
        with open(root+'/calls','a') as f: f.write(json.dumps({'pid':os.getpid(),'argv':args,'sid':sid})+'\n')
        if sid == 'owned-relaunch-1' and os.path.exists(root+'/fail-admiral'):
            sys.exit(95)
        print(json.dumps({'event':'hello','provider':'codex','resumed':sid,'account':'default','incognito':False}),flush=True)
        print(json.dumps({'event':'session','session_id':sid}),flush=True)
        if os.path.exists(root+'/hold-ready'):
            end = time.monotonic()+8
            while os.path.exists(root+'/hold-ready') and time.monotonic()<end: time.sleep(0.01)
        print(json.dumps({'event':'ready'}),flush=True)
        # Oppose repeated ready and repeated resume calls without another turn.
        print(json.dumps({'event':'ready'}),flush=True)
        deadline = time.monotonic()+10
        while time.monotonic()<deadline:
            if select.select([sys.stdin],[],[],0.1)[0]:
                line = sys.stdin.readline()
                if not line: break
                with open(root+'/turns','a') as f: f.write(json.dumps({'sid':sid,'line':line})+'\n')
                if os.path.exists(root+'/late-session'):
                    late = open(root+'/late-session').read().strip() or sid
                    print(json.dumps({'event':'session','session_id':late}),flush=True)
                end = time.monotonic()+8
                while os.path.exists(root+'/hold-result') and time.monotonic()<end: time.sleep(0.01)
                print(json.dumps({'event':'result'}),flush=True)
        """#
        receiver = receiver.replacingOccurrences(of: "OWNED_TABS", with: String(keys.count))
        receiver = receiver.replacingOccurrences(of: "'provider':'codex'", with: "'provider':'" + agent + "'")
        if agent == "claude" { receiver = receiver.replacingOccurrences(of: "response_item", with: "claude_jsonl") }
        if !sessionEvent {
            receiver = receiver.replacingOccurrences(of: "print(json.dumps({'event':'session','session_id':sid}),flush=True)", with: "# Claude has no session before first input")
        }
        try receiver.write(to: cli, atomically: false, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false)
        model.commandemPath = cli.path
        let snapshot = try JSONSerialization.data(withJSONObject: ["event":"snapshot", "stale":false, "projects":[["name":project,"working_dir":root.path]]])
        CommandemStream(model: model, diagnosticsSink: { _ in }).handle(line: snapshot)
        let f = Fixture(root: root, directory: root.appendingPathComponent("relaunch"), defaults: defaults,
            model: model, cli: cli, project: project, keys: keys)
        defer { restore() }
        do { try await body(f) } catch { await cleanup(f); throw error }
        await cleanup(f)
        func restore() {
            LiveChatRelaunchRecovery.active = oldRecovery
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = oldJournal
            ChatTabStore.resetForTesting(); TestPrefsOverride.active = oldDefaults; RelaunchResumePrefs.undoSecondsForTesting = nil
            defaults.removePersistentDomain(forName: suite)
            for (name, value) in env { if let value { setenv(name, value, 1) } else { unsetenv(name) } }
        }
        print("LIVE_RELAUNCH_FIXTURE " + root.path)
    }
    private func cleanup(_ f: Fixture) async {
        ChatRegistry.shared.stopAll()
        for _ in 0..<200 {
            if f.calls().allSatisfy({ row in
                guard let pid = row["pid"] as? Int32 else { return false }
                return Darwin.kill(pid, 0) != 0 && errno == ESRCH
            }) { break }
            try? await Task.sleep(for: .milliseconds(10))
        }
        for row in f.calls() {
            if let pid = row["pid"] as? Int32 { XCTAssertTrue(Darwin.kill(pid, 0) != 0 && errno == ESRCH) }
        }
        for _ in 0..<200 {
            if !ChatRegistry.shared.startupHistoryIsLoadingForTesting { break }
            try? await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertFalse(ChatRegistry.shared.startupHistoryIsLoadingForTesting)
    }

    private func claudeMidTurnWithoutSession(_ f: Fixture, lateSession: String) throws {
        ChatAutoContinuePrefs.setArmed(true, for: f.project)
        f.defaults.set(true, forKey: RelaunchResumePrefs.key)
        var tab = f.observed(0, midTurn: true)
        tab = .init(project: tab.project, namespace: tab.namespace, agent: "claude",
            account: tab.account, sessionID: tab.sessionID, live: true, midTurn: true, privacy: "standard")
        f.seed([tab])
        try lateSession.write(to: f.root.appendingPathComponent("late-session"), atomically: false, encoding: .utf8)
    }

    /// Claude is silent until its first stdin, so an exact `--resume` hello with no session yet must
    /// still deliver the continuation (the old guard left every interrupted Claude chat stuck).
    func testClaudeExactResumeWithoutSessionSendsContinuationAndVerifiesInit() async throws {
        try await fixture(agent: "claude", sessionEvent: false) { f in
            try claudeMidTurnWithoutSession(f, lateSession: "")
            let recovery = f.recovery()
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            let sent = await wait { f.calls("turns").count == 1 }
            XCTAssertTrue(sent, "exact --resume hello is the admission for Claude; the continuation must be sent")
            XCTAssertEqual(f.calls().count, 1)
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "claude"))
            let confirmed = await wait { chat.sessionID == "owned-relaunch-0" }
            XCTAssertTrue(confirmed, "init after the first input confirms the recorded session")
            XCTAssertTrue(chat.isRunning)
        }
    }

    func testClaudeInitReportingDifferentSessionStopsWithNotice() async throws {
        try await fixture(agent: "claude", sessionEvent: false) { f in
            try claudeMidTurnWithoutSession(f, lateSession: "owned-relaunch-1")
            let recovery = f.recovery()
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "claude"))
            let stopped = await wait { !chat.isRunning && (chat.notice ?? "").contains("different session") }
            XCTAssertTrue(stopped, "a differing init id must stop the chat with a visible notice; notice=\(chat.notice ?? "nil")")
            XCTAssertTrue(chat.interruptedNotice)
            XCTAssertNotEqual(chat.sessionID, "owned-relaunch-1", "the wrong session must never be adopted")
        }
    }

    func testWindowCloseDuringRecoveryWaitPreservesItsRecord() async throws {
        try await fixture { f in
            ChatAutoContinuePrefs.setArmed(true, for: f.project)
            f.defaults.set(true, forKey: RelaunchResumePrefs.key)
            f.seed([f.observed(0, midTurn: true)])
            XCTAssertTrue(FileManager.default.createFile(atPath: f.root.appendingPathComponent("hold-ready").path, contents: Data()))
            let recovery = f.recovery()
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            let started = await wait {
                ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex")?.sessionID == "owned-relaunch-0"
            }
            XCTAssertTrue(started)
            ChatRegistry.shared.stopAllForWindowClose()
            await recovery.waitForCompletion()
            await withCheckedContinuation { continuation in recovery.finishQuit { continuation.resume() } }
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory)?.first?.sessionID, "owned-relaunch-0")
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory)?.first?.midTurn, false,
                "deliberate window closure must not authorize a future continuation")
            try FileManager.default.removeItem(at: f.root.appendingPathComponent("hold-ready"))
            ChatRegistry.shared.resetStartupHistoryForTesting() // fresh-process startup history admission
            let next = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: f.directory),
                trace: { print("OWNED_WINDOW_NEXT " + $0) })
            next.prepare()
            LiveChatRelaunchRecovery.active = next
            next.resume(model: f.model)
            await next.waitForCompletion()
            XCTAssertEqual(f.calls().count, 2)
            XCTAssertTrue(f.calls("turns").isEmpty, "the armed next launch must reattach without sending after deliberate close")
        }
    }

    func testAccountChangeRefusesWithANoticeAndContinueOnTheNewAccount() async throws {
        try await fixture { f in
            AgentAccountPrefs.set("B", agent: "codex", for: f.project, preferenceKey: f.keys[0])
            f.seed([f.observed(0)]) // journaled on "default"
            var events: [String] = []
            let recovery = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: f.directory), trace: { events.append($0) })
            recovery.resume(model: f.model); await recovery.waitForCompletion()
            XCTAssertTrue(f.calls().isEmpty, "an account change must not start a child on the old account")
            XCTAssertTrue(events.contains { $0.contains("reason=account_changed") }, "\(events)")
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex"))
            XCTAssertTrue(chat.interruptedNotice, "the tab shows a notice")
            XCTAssertNotNil(chat.relaunchReopenAction, "with a Continue that starts on the new account")
        }
    }

    func testRealAgentChangeStillSkipsWithAVisibleNoticeAndKeepsTheRecord() async throws {
        try await fixture { f in
            f.seed([f.observed(0)])
            ChatRegistry.shared.viewState(project: f.project, key: f.keys[0]).chatAgent = "claude"
            var events: [String] = []
            let recovery = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: f.directory), trace: { events.append($0) })
            recovery.resume(model: f.model); await recovery.waitForCompletion()
            XCTAssertTrue(f.calls().isEmpty)
            XCTAssertTrue(events.contains { $0.contains("reason=agent_changed") }, "\(events)")
            let chat = ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex")
                ?? ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "claude")
            XCTAssertTrue(chat?.interruptedNotice == true, "a skipped tab must show a notice")
        }
    }

    func testMissingExactSessionCardRetiresTheRecordAfterOneLaunch() async throws {
        try await fixture { f in
            let missing = LiveChatRelaunchPlan.Observed(project: f.project, namespace: f.keys[0], agent: "codex",
                account: "default", sessionID: nil, live: true, midTurn: true, privacy: "standard")
            f.seed([missing])
            let first = f.recovery()
            first.resume(model: f.model)
            await first.waitForCompletion()
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex"))
            XCTAssertTrue(chat.interruptedNotice)
            await withCheckedContinuation { continuation in first.finishQuit { continuation.resume() } }
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory), [])
            chat.interruptedNotice = false; chat.notice = nil
            let second = f.recovery()
            second.resume(model: f.model)
            await second.waitForCompletion()
            XCTAssertFalse(chat.interruptedNotice, "a fresh recovery must not repeat the same missing-session card")
            XCTAssertTrue(f.calls().isEmpty)
        }
    }

    func testRefusedRecordsRetireAfterTheirSingleLaunchAllowance() async throws {
        for reason in ["quota", "duplicate", "history"] {
            try await fixture { f in
                var saved = f.observed(0)
                if reason == "quota" { saved.quotaBlocked = true }
                f.seed(reason == "duplicate" ? [saved, saved] : [saved])
                if reason == "history" {
                    XCTAssertTrue(FileManager.default.createFile(atPath: f.root.appendingPathComponent("refuse-history").path, contents: Data()))
                }
                var events: [String] = []
                let recovery = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: f.directory), trace: { events.append($0) })
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                await withCheckedContinuation { continuation in recovery.finishQuit { continuation.resume() } }
                XCTAssertTrue(f.calls().isEmpty, reason)
                let expectedReason = switch reason {
                case "history": "saved_history_scope_refused"
                case "duplicate": "reason=ambiguous_identity"
                default: "policy_or_ambiguous_identity_refused"
                }
                XCTAssertTrue(events.contains { $0.contains(expectedReason) }, "\(reason): \(events)")
                XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory), [], reason + " must not pin the frame across launches")
            }
        }
    }

    func testLastWindowClosePreservesRecoveryButExplicitStopDiscardsIt() async throws {
        try await fixture { f in
            let recovery = f.recovery()
            LiveChatRelaunchRecovery.active = recovery
            let chat = ChatRegistry.shared.chat(project: f.project, key: f.keys[0], agent: "codex")
            chat.start(commandemPath: f.cli.path, project: f.project, mode: "default", resume: "owned-relaunch-0",
                agent: "codex", allowResumeContinuation: false, requireExactResume: true)
            let ready = await wait { chat.canAcceptNamedAnnounce }
            XCTAssertTrue(ready)
            ChatRegistry.shared.stopAllForWindowClose()
            await withCheckedContinuation { continuation in recovery.finishQuit { continuation.resume() } }
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory)?.first?.sessionID, "owned-relaunch-0")
            chat.stop()
            await withCheckedContinuation { continuation in recovery.finishQuit { continuation.resume() } }
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory), [], "explicit Stop must still discard the saved record")
        }
    }
    func testSessionSelectionMismatchIsExplainedWithoutStarting() async throws {
        try await fixture { f in
            f.seed([f.observed(0)])
            ChatRegistry.shared.viewState(project: f.project, key: f.keys[0]).chatPick = .providerResume("codex", "owned-relaunch-1")
            var events: [String] = []
            let recovery = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(directory: f.directory), trace: { events.append($0) })
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertTrue(f.calls().isEmpty)
            XCTAssertTrue(events.contains { $0.contains("saved_session_selection_mismatch") })
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex"))
            XCTAssertTrue(chat.interruptedNotice)
        }
    }

    func testStoredOpenTabsResumeExactSessionsOnceAndClosedRemainUnstarted() async throws {
        try await fixture { f in
            let calibration = await HistoryPageCapture.read(executable: f.cli.path,
                arguments: ["sessions", "--session", "owned-relaunch-0"])
            XCTAssertTrue(calibration.ok, "INSTRUMENT_INVALID: real fake CLI page must exit zero")
            let page = try HistoryPageWire.decode(calibration.output, exitCode: try XCTUnwrap(calibration.exitCode),
                expected: .init(account: "default", session: "owned-relaunch-0", representation: "response_item", before: "", provider: "codex"))
            guard case .page(let value) = page else { XCTFail("INSTRUMENT_INVALID: real page decoder must admit healthy page"); return }
            XCTAssertEqual(value.typedRows.count, 2)
            f.seed([f.observed(0), f.observed(1, live: false), f.observed(2)])
            ChatTabStore.closeTab(2, in: f.project)
            let recovery = f.recovery()
            let began = ProcessInfo.processInfo.systemUptime
            recovery.resume(model: f.model)
            print("LIVE_RELAUNCH_DISPATCH_SECONDS \(ProcessInfo.processInfo.systemUptime-began)")
            await recovery.waitForCompletion()
            // 2026-12-09: the idle open tab (index 1) is replayed too; only the closed tab stays unstarted.
            XCTAssertEqual(f.calls().count, 2, "live and idle open tabs both reattach; the closed one does not")
            XCTAssertEqual(Set(f.calls().compactMap { $0["sid"] as? String }), ["owned-relaunch-0", "owned-relaunch-1"])
            for call in f.calls() { if let argv = call["argv"] as? [String] { XCTAssertFalse(argv.contains("@latest")) } }
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertEqual(f.calls().count, 2, "repeat launch selection must not repeat a start")
            XCTAssertTrue(f.calls("turns").isEmpty, "restart mode Off reattaches without spending a turn")
        }
    }
    func testFailedRelaunchReopensEveryDrainedTabAfterTheLaunchJournalWasConsumed() async throws {
        try await fixture(tabs: 6) { f in
            let secondary = ChatRegistry.storageKey(for: f.project, secondary: true)
            XCTAssertTrue(ChatTabStore.move(5, from: f.project, to: secondary, before: nil))
            ChatTabStore.reloadForTesting()
            XCTAssertEqual(ChatTabStore.currentOwner(of: f.keys[5]), secondary)

            f.seed(f.keys.indices.map { f.observed($0) })
            var trace: [String] = []
            let journal = LiveChatRelaunchJournal(directory: f.directory, issue: { trace.append($0) })
            let recovery = LiveChatRelaunchRecovery(journal: journal, trace: { trace.append($0) })
            recovery.prepare()
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertEqual(f.calls().count, f.keys.count, "The first launch must consume and restore the full frame")
            guard f.calls().count == f.keys.count else { return }

            await withCheckedContinuation { continuation in
                ChatRegistry.shared.stopAllForQuit(boundSeconds: 2, forRelaunch: true) {
                    continuation.resume()
                }
            }
            recovery.recoverAfterFailedRelaunch()
            recovery.recoverAfterFailedRelaunch()
            await recovery.waitForCompletion()

            let sessions = f.calls().compactMap { $0["sid"] as? String }
            let starts = Dictionary(grouping: sessions, by: { $0 }).mapValues(\.count)
            XCTAssertEqual(starts, Dictionary(uniqueKeysWithValues: f.keys.indices.map {
                ("owned-relaunch-\($0)", 2)
            }), "A failed helper must reopen each drained tab from this quit frame.\n" + trace.joined(separator: "\n"))
            XCTAssertTrue(f.calls("turns").isEmpty, "Reattaching idle chats must not send new turns")
        }
    }

    func testRelaunchThenQuitPreservesActiveTabsAndBootstrapsAdmiralFirst() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            LiveChatRelaunchRecovery.active = f.recovery()
            for index in 0..<2 {
                let chat = ChatRegistry.shared.chat(project: f.project, key: f.keys[index], agent: "codex")
                chat.start(commandemPath: f.cli.path, project: f.project, mode: "default",
                           resume: "owned-relaunch-\(index)", agent: "codex",
                           allowResumeContinuation: false, requireExactResume: true)
                let ready = await wait { chat.canAcceptNamedAnnounce }
                XCTAssertTrue(ready)
                chat.rememberRelaunchActivity(Date().addingTimeInterval(-3600))
            }
            // The Relaunch button drains the registry, then AppKit calls the
            // ordinary quit delegate against that same (now empty) registry.
            await withCheckedContinuation { done in
                ChatRegistry.shared.stopAllForQuit(boundSeconds: 0, forRelaunch: true) { done.resume() }
            }
            await withCheckedContinuation { done in
                ChatRegistry.shared.stopAllForQuit(boundSeconds: 0) { done.resume() }
            }

            // XCTest keeps the registry singleton alive across the simulated
            // app boundary. The real successor starts with a fresh history preload.
            ChatRegistry.shared.resetStartupHistoryForTesting()
            let reader = LiveChatRelaunchJournal(directory: f.directory)
            let saved = await reader.take()
            XCTAssertEqual(saved?.count, 2, "The AppKit quit callback must preserve the first drain's journal")
            var trace: [String] = []
            let recovery = LiveChatRelaunchRecovery(
                journal: LiveChatRelaunchJournal(directory: f.directory), trace: { trace.append($0) })
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertEqual(Array(f.calls().compactMap { $0["sid"] as? String }.dropFirst(2)),
                           ["owned-relaunch-1", "owned-relaunch-0"], trace.joined(separator: "\n"))
            let bootstrap = trace.firstIndex { $0.hasPrefix("ADMIRAL-BOOTSTRAP") && $0.contains("outcome=starting") }
            let otherRestore = trace.firstIndex {
                $0.hasPrefix("RELAUNCH-RESTORE step=start ") && $0.contains("session=\"owned-relaunch-0\"")
            }
            XCTAssertNotNil(bootstrap, "Bootstrap needs an explicit start trace")
            XCTAssertNotNil(otherRestore, "Expected a restore trace for the ordinary tab")
            if let bootstrap, let otherRestore { XCTAssertLessThan(bootstrap, otherRestore) }
        }
    }

    func testAdmiralStartsBeforeVisibleTabAfterTwoDaysIdle() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            var admiral = f.observed(1, live: false)
            admiral.lastTurnAt = admiral.quitAt?.addingTimeInterval(-2 * 24 * 3600)
            f.seed([f.observed(0), admiral])

            let recovery = f.recovery()
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()

            XCTAssertEqual(f.calls().compactMap { $0["sid"] as? String },
                           ["owned-relaunch-1", "owned-relaunch-0"])
        }
    }

    func testExitedAdmiralRestartsExactSessionWithoutRestartingOtherTabs() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            f.seed([f.observed(0), f.observed(1)])
            let recovery = f.recovery()
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()

            let first = try XCTUnwrap(f.calls().first)
            XCTAssertEqual(first["sid"] as? String, "owned-relaunch-1")
            let child = try XCTUnwrap(first["pid"] as? Int32)
            guard child > 1, first["sid"] as? String == "owned-relaunch-1" else {
                return XCTFail("Expected an owned fake Admiral process")
            }
            XCTAssertEqual(kill(child, SIGTERM), 0)
            let restarted = await wait { f.calls().count >= 3 }
            XCTAssertTrue(restarted)
            XCTAssertEqual(f.calls().compactMap { $0["sid"] as? String },
                           ["owned-relaunch-1", "owned-relaunch-0", "owned-relaunch-1"])
        }
    }

    func testAdmiralStartupFailureStillRestoresVisibleChatAndShowsReason() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            try Data().write(to: f.root.appendingPathComponent("fail-admiral"))
            f.seed([f.observed(0), f.observed(1)])
            let recovery = f.recovery()
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()

            XCTAssertTrue(f.calls().contains { $0["sid"] as? String == "owned-relaunch-0" })
            let admiral = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[1], agent: "codex"))
            XCTAssertTrue(admiral.notice?.hasPrefix("Admiral unavailable:") == true)
            recovery.cancelAutomaticRecovery()
        }
    }

    func testReadyAdmiralWakesOnceWithoutPriorInterruptedTurnOrOwnerInput() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            f.seed([f.observed(0), f.observed(1)])
            var trace: [String] = []
            let recovery = LiveChatRelaunchRecovery(
                journal: LiveChatRelaunchJournal(directory: f.directory), trace: { trace.append($0) })
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertTrue(trace.contains { $0.hasPrefix("ADMIRAL-BOOTSTRAP") && $0.contains("outcome=ready") },
                          trace.joined(separator: "\n"))
            let sent = await wait { f.calls("turns").count == 1 }
            XCTAssertTrue(sent, "A ready Admiral needs a launch wake even without an interrupted turn")
            let turns = f.calls("turns")
            XCTAssertEqual(turns.compactMap { $0["sid"] as? String }, ["owned-relaunch-1"])
            XCTAssertTrue((turns.first?["line"] as? String)?.contains("Relaunch complete.") == true)
            let admiral = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[1], agent: "codex"))
            XCTAssertEqual(admiral.messages.filter { $0.role == "system" && $0.text.hasPrefix("Admiral online.") }.count, 1)
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertEqual(f.calls("turns").count, 1)
        }
    }

    func testInterruptedAdmiralContinuesOnceWithoutManualOfferWhenProbesAreOff() async throws {
        try await fixture(tabs: 2) { f in
            f.defaults.set(f.keys[1], forKey: AdmiralTab.namespaceKey)
            f.defaults.set(false, forKey: RelaunchResumePrefs.key)
            f.defaults.set(false, forKey: ProbePrefs.enabledKey)
            f.seed([f.observed(0, midTurn: true), f.observed(1, midTurn: true)])
            let recovery = f.recovery()
            LiveChatRelaunchRecovery.active = recovery
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()

            let admiral = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[1], agent: "codex"))
            let ordinary = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex"))
            XCTAssertNotEqual(admiral.relaunchResume, .manualOffer)
            XCTAssertEqual(ordinary.relaunchResume, .manualOffer)
            let sent = await wait { f.calls("turns").count == 1 }
            XCTAssertTrue(sent, "the Admiral must continue without a click")
            let turn = f.calls("turns").first?["line"] as? String ?? ""
            XCTAssertTrue(turn.contains("Relaunch complete."))
            XCTAssertTrue(turn.contains("Continue where you left off."))
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()
            XCTAssertEqual(f.calls("turns").compactMap { $0["sid"] as? String }, ["owned-relaunch-1"])
            XCTAssertFalse(admiral.scheduleRelaunchContinuation(session: "owned-relaunch-1", expectedGeneration: admiral.generation))
        }
    }

    func testInterruptedContinuationIsOnceAndOffReattachesWithAnOfferInstead() async throws {
        for enabled in [true, false] {
            try await fixture { f in
                f.defaults.set(enabled, forKey: RelaunchResumePrefs.key)
                f.seed([f.observed(1, midTurn: true)])
                let recovery = f.recovery()
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                XCTAssertEqual(f.calls().count, 1)
                let wanted = enabled ? 1 : 0
                if wanted == 1 { let gotTurn = await wait { f.calls("turns").count == 1 }; XCTAssertTrue(gotTurn) }
                XCTAssertEqual(f.calls("turns").count, wanted)
                let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[1], agent: "codex"))
                if enabled {
                    XCTAssertTrue((f.calls("turns").first?["line"] as? String)?.contains(CommandemChat.relaunchResumePrompt) == true)
                    XCTAssertFalse(chat.scheduleRelaunchContinuation(session: "owned-relaunch-1", expectedGeneration: chat.generation))
                } else {
                    XCTAssertEqual(chat.relaunchResume, .manualOffer, "setting off: a one-tap Continue, nothing sent")
                }
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                XCTAssertEqual(f.calls().count, 1)
                XCTAssertEqual(f.calls("turns").count, wanted)
            }
        }
    }
    // The cap is RelaunchStartPolicy.maxConcurrentReadiness: relaunch-order
    // raised it from two to four (a relaunch of ~20 tabs serialized into
    // 60-370 s tails behind slow resumes), so the fixture opens cap + 1 tabs.
    func testAtMostCapStartsWaitForReadinessWithoutHoldingMainActor() async throws {
        let cap = RelaunchStartPolicy.maxConcurrentReadiness
        try await fixture(tabs: cap + 1) { f in
            let gate = f.root.appendingPathComponent("hold-ready")
            XCTAssertTrue(FileManager.default.createFile(atPath: gate.path, contents: Data()))
            f.seed((0...cap).map { f.observed($0) })
            let recovery = f.recovery()
            let began = ProcessInfo.processInfo.systemUptime
            recovery.resume(model: f.model)
            let callSeconds = ProcessInfo.processInfo.systemUptime - began
            let firstBatch = await wait { f.calls().count == cap }
            XCTAssertTrue(firstBatch)
            let pulse = ProcessInfo.processInfo.systemUptime
            await Task.yield()
            let pulseSeconds = ProcessInfo.processInfo.systemUptime - pulse
            print("LIVE_RELAUNCH_RESPONSIVENESS call_seconds=\(callSeconds) main_actor_pulse_seconds=\(pulseSeconds)")
            XCTAssertLessThan(callSeconds, 0.25)
            XCTAssertLessThan(pulseSeconds, 0.25)
            try await Task.sleep(for: .milliseconds(100))
            XCTAssertEqual(f.calls().count, cap, "start \(cap + 1) must wait until one of the first \(cap) is ready")
            try FileManager.default.removeItem(at: gate)
            await recovery.waitForCompletion()
            XCTAssertEqual(f.calls().count, cap + 1)
            XCTAssertTrue(f.calls("turns").isEmpty)
        }
    }

    func testPrivacyStopKillAccountAndQuotaRefuseBeforeStarting() async throws {
        for kind in ["incognito", "strict", "stop", "kill", "account", "quota", "fresh"] {
            try await fixture { f in
                var tab = f.observed(0, midTurn: true)
                if kind == "quota" { tab.quotaBlocked = true }
                f.seed([tab])
                switch kind {
                case "incognito": PrivacyModePrefs.set(.incognito, project: f.project, paneKey: f.keys[0])
                case "strict": PrivacyModePrefs.set(.strict, project: f.project, paneKey: f.keys[0])
                case "stop": ChatRegistry.shared.chat(project: f.project, key: f.keys[0], agent: "codex").stop()
                case "kill": XCTAssertTrue(FileManager.default.createFile(atPath: KillSentinel.path, contents: Data()))
                case "account": AgentAccountPrefs.set("other", agent: "codex", for: f.project, preferenceKey: f.keys[0])
                case "fresh": ChatRegistry.shared.existingViewState(key: f.keys[0])?.chatPick = .fresh
                default: break
                }
                let recovery = f.recovery()
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                XCTAssertTrue(f.calls().isEmpty, kind + " must not start a child")
                XCTAssertTrue(f.calls("turns").isEmpty)
            }
        }
    }

    func testUnknownSessionAndRejectedHelloShowInterruptedWithoutLatestOrRetry() async throws {
        for kind in ["unknown", "hello-mismatch", "failed-history"] {
            try await fixture { f in
                let tab: LiveChatRelaunchPlan.Observed
                if kind == "unknown" {
                    tab = .init(project: f.project, namespace: f.keys[0], agent: "codex", account: "default",
                        sessionID: nil, live: true, midTurn: true, privacy: "standard")
                } else { tab = f.observed(0, midTurn: true) }
                if kind != "unknown" {
                    let source = try String(contentsOf: f.cli, encoding: .utf8)
                    let updated: String
                    if kind == "hello-mismatch" {
                        updated = source.replacingOccurrences(of: "'resumed':sid", with: "'resumed':'wrong-owned-session'")
                    } else {
                        updated = source.replacingOccurrences(of: "print(json.dumps({'schema_version':1,'history_page':page}),flush=True)", with: "print('{}',flush=True)")
                    }
                    XCTAssertNotEqual(updated, source)
                    try updated.write(to: f.cli, atomically: false, encoding: .utf8)
                    // The fixture changed its executable after the initial
                    // snapshot captured that identity. Retire that attempt;
                    // the actual recovery must inspect the final fake image.
                    await ChatRegistry.shared.waitForStartupHistoryBeforeAutomaticStart(model: f.model)
                    ChatRegistry.shared.stopAll()
                    ChatRegistry.shared.resetStartupHistoryForTesting()
                }
                f.seed([tab])
                let recovery = f.recovery()
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.keys[0], agent: "codex"))
                XCTAssertTrue(chat.interruptedNotice, kind + " must show the existing interrupted card")
                XCTAssertEqual(f.calls().count, kind == "hello-mismatch" ? 1 : 0)
                XCTAssertTrue(f.calls("turns").isEmpty)
                recovery.resume(model: f.model)
                await recovery.waitForCompletion()
                XCTAssertEqual(f.calls().count, kind == "hello-mismatch" ? 1 : 0)
            }
        }
    }

    func testActualLedgerBoundLiveObservationSurvivesQuitAndExplicitStopIsForgotten() async throws {
        for quit in [true, false] {
            try await fixture { f in
                f.defaults.set("never", forKey: "commandem.chatPauseOnQuit")
                let journal = LiveChatRelaunchJournal(directory: f.directory)
                let recovery = LiveChatRelaunchRecovery(journal: journal)
                recovery.prepare(); LiveChatRelaunchRecovery.active = recovery
                XCTAssertTrue(FileManager.default.createFile(atPath: f.root.appendingPathComponent("hold-result").path, contents: Data()))
                let chat = ChatRegistry.shared.chat(project: f.project, key: f.keys[0], agent: "codex")
                // Let the already scheduled passive page finish; then use the
                // actual owned fake child to establish live process evidence.
                await ChatRegistry.shared.waitForStartupHistoryBeforeAutomaticStart(model: f.model)
                chat.start(commandemPath: f.cli.path, project: f.project, mode: "default", resume: "owned-relaunch-0",
                    agent: "codex", allowResumeContinuation: false, requireExactResume: true)
                let ready = await wait { chat.canAcceptNamedAnnounce }
                XCTAssertTrue(ready)
                chat.send("Owned incomplete task", tierRouted: true)
                let received = await wait { f.calls("turns").count == 1 && chat.busy }
                XCTAssertTrue(received, "INSTRUMENT_INVALID: real fake receiver must witness the in-flight turn")
                if quit {
                    await withCheckedContinuation { continuation in
                        ChatRegistry.shared.stopAllForQuit(boundSeconds: 0) { continuation.resume() }
                    }
                    ChatRegistry.shared.stopAllForWindowClose() // AppKit cleanup after app quit must preserve quit intent
                    ChatRegistry.shared.stopAll() // termination's safety net must not erase the frozen frame
                } else {
                    chat.stop()
                    let closed = expectation(description: "explicit stop snapshot flush")
                    journal.finishForQuit { ok in XCTAssertTrue(ok); closed.fulfill() }
                    await fulfillment(of: [closed], timeout: 3)
                }
                let next = LiveChatRelaunchJournal(directory: f.directory)
                let nextFrame = await next.take()
                let frame = try XCTUnwrap(nextFrame)
                XCTAssertEqual(frame.count, quit ? 1 : 0)
                if quit {
                    XCTAssertEqual(frame.first?.sessionID, "owned-relaunch-0")
                    XCTAssertEqual(frame.first?.midTurn, true)
                    XCTAssertEqual(frame.first?.agent, "codex")
                    XCTAssertEqual(frame.first?.account, "default")
                    let consumedFrame = await LiveChatRelaunchJournal(directory: f.directory).take()
                    let consumed = try XCTUnwrap(consumedFrame)
                    XCTAssertEqual(consumed, frame, "reading alone must preserve unstarted recovery; continuation claims fence sending")
                }
            }
        }
    }
    private actor ReadGate {
        var entered = false
        var continuation: CheckedContinuation<Void, Never>?
        func take(_ directory: URL) async -> [LiveChatRelaunchPlan.Observed]? {
            entered = true
            await withCheckedContinuation { continuation = $0 }
            return LiveChatRelaunchFile.take(directory: directory)
        }
        func release() { continuation?.resume(); continuation = nil }
    }
    func testGlobalStopCancelsRecoveryWhileSnapshotReadIsPending() async throws {
        try await fixture { f in
            ChatRegistry.shared.stopAll() // no mounted controllers may exist yet
            f.seed([f.observed(0, midTurn: true)])
            let gate = ReadGate()
            let journal = LiveChatRelaunchJournal(directory: f.directory, reader: { await gate.take(f.directory) })
            let recovery = LiveChatRelaunchRecovery(journal: journal)
            LiveChatRelaunchRecovery.active = recovery
            recovery.prepare(); recovery.resume(model: f.model)
            for _ in 0..<100 {
                if await gate.entered { break }
                try await Task.sleep(for: .milliseconds(5))
            }
            let entered = await gate.entered
            XCTAssertTrue(entered)
            ChatRegistry.shared.stopAll()
            await gate.release()
            await recovery.waitForCompletion()
            XCTAssertTrue(f.calls().isEmpty)
            XCTAssertTrue(f.calls("turns").isEmpty)
            await withCheckedContinuation { continuation in recovery.finishQuit { continuation.resume() } }
            XCTAssertEqual(LiveChatRelaunchFile.take(directory: f.directory), [], "global Stop must discard pending, unstarted recovery too")
        }
    }

    func testQuitRecordsApprovalWaitAndNaturalCompletionWithoutInventingAnInterruptedTurn() async throws {
        for completed in [false, true] {
            try await fixture { f in
                let journal = LiveChatRelaunchJournal(directory: f.directory)
                let recovery = LiveChatRelaunchRecovery(journal: journal)
                LiveChatRelaunchRecovery.active = recovery; recovery.prepare()
                let gate = f.root.appendingPathComponent("hold-result")
                XCTAssertTrue(FileManager.default.createFile(atPath: gate.path, contents: Data()))
                await ChatRegistry.shared.waitForStartupHistoryBeforeAutomaticStart(model: f.model)
                let chat = ChatRegistry.shared.chat(project: f.project, key: f.keys[0], agent: "codex")
                chat.start(commandemPath: f.cli.path, project: f.project, mode: "default", resume: "owned-relaunch-0",
                    agent: "codex", allowResumeContinuation: false, requireExactResume: true)
                let ready = await wait { chat.canAcceptNamedAnnounce }
                XCTAssertTrue(ready)
                chat.send("Owned incomplete task", tierRouted: true)
                let received = await wait { chat.busy && f.calls("turns").count == 1 }
                XCTAssertTrue(received)
                if !completed { chat.pendingPlan = "Owned decision required" }
                f.defaults.set(completed ? "bounded" : "never", forKey: ChatLifecyclePrefs.pauseOnQuitKey)
                if completed {
                    Task {
                        try? await Task.sleep(for: .milliseconds(100))
                        try? FileManager.default.removeItem(at: gate)
                    }
                }
                await withCheckedContinuation { continuation in
                    ChatRegistry.shared.stopAllForQuit(boundSeconds: 2) { continuation.resume() }
                }
                let frameValue = await LiveChatRelaunchJournal(directory: f.directory).take()
                let frame = try XCTUnwrap(frameValue)
                XCTAssertEqual(frame.count, 1)
                XCTAssertEqual(frame.first?.midTurn, !completed)
                XCTAssertEqual(frame.first?.awaitingDecision, !completed)
                XCTAssertEqual(f.calls("turns").count, 1)
            }
        }
    }

    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }
    func testRestartSettingsTruthRendersInBothThemes() async throws {
        try await fixture { f in
            f.defaults.set("security", forKey: "commandem.settingsTab")
            let gestures = GestureBindingSettingsModel(supportDirectoryURL: f.root.appendingPathComponent("gestures"))
            let voices = SpeechVoiceCatalog(provider: { [] })
            for mode in ["all", "current", "off"] {
                f.defaults.set(mode, forKey: ChatAutoContinuePrefs.restartModeKey)
                for dark in [false, true] {
                    let rect = NSRect(x: -16000, y: -16000, width: 1100, height: 1500)
                    let window = OwnedWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
                    window.isReleasedWhenClosed = false
                    let host = NSHostingView(rootView: SettingsWindowView(model: f.model, gestureBindings: gestures, speechVoiceCatalog: voices)
                        .defaultAppStorage(f.defaults).preferredColorScheme(dark ? .dark : .light))
                    host.frame = NSRect(origin: .zero, size: rect.size)
                    window.contentView = host; window.orderFront(nil)
                    host.layoutSubtreeIfNeeded()
                    await Task.yield()
                    host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                    XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
                    XCTAssertTrue(NSScreen.screens.allSatisfy { !$0.frame.intersects(window.frame) })
                    let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                    host.cacheDisplay(in: host.bounds, to: bitmap)
                    let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                    XCTAssertGreaterThan(png.count, 5000, "INSTRUMENT_INVALID: Settings capture must not be flat")
                    try png.write(to: f.root.appendingPathComponent("restart-" + mode + (dark ? "-dark.png" : "-light.png")))
                    window.orderOut(nil); window.contentView = nil; window.close()
                }
            }
            XCTAssertTrue(f.calls().isEmpty, "Settings preview must not start a provider")
            print("LIVE_RELAUNCH_SETTINGS_CAPTURES " + f.root.path)
        }
    }

    func testVisibleNamespacesDoNotDependOnPassiveHistoryProviderSupport() async throws {
        try await fixture { f in
            ChatAgentPrefs.setAgent("gemini", for: f.keys[0])
            ChatRegistry.shared.existingViewState(key: f.keys[0])?.chatAgent = "gemini"
            XCTAssertTrue(ChatStartupHistory.visibleNamespaces(projects: [f.project]).contains(f.keys[0]))
            XCTAssertFalse(ChatStartupHistory.visible(projects: [f.project]).contains { $0.provider == "gemini" })
        }
    }

    func testUnarmedInterruptedChatsResumeByDefault() async throws {
        try await fixture { f in
            f.defaults.removeObject(forKey: RelaunchResumePrefs.key)
            XCTAssertTrue(RelaunchResumePrefs.enabled(f.defaults), "default is on")
            ChatAutoContinuePrefs.setArmed(false, for: f.project)
            f.seed([f.observed(1, midTurn: true)])
            let recovery = f.recovery()
            recovery.resume(model: f.model); await recovery.waitForCompletion()
            XCTAssertEqual(f.calls().count, 1)
            let sent = await wait { f.calls("turns").count == 1 }
            XCTAssertTrue(sent, "an interrupted turn resumes without arming")
        }
    }
    func testInterruptedCodexRelaunchUsesSelectedAccountSession() async throws {
        try await assertInterruptedCodexRelaunch(hasQualifiedRecord: true)
    }

    func testInterruptedCodexRelaunchDoesNotBorrowUnqualifiedSession() async throws {
        try await assertInterruptedCodexRelaunch(hasQualifiedRecord: false)
    }

    private func assertInterruptedCodexRelaunch(hasQualifiedRecord: Bool) async throws {
        try await fixture(tabs: 2) { f in
            let key = f.keys[0]
            let agent = "codex"
            let account = "fixture-named-account"
            AgentAccountPrefs.set(account, agent: agent, for: f.project, preferenceKey: key)
            ChatRegistry.shared.viewState(project: f.project, key: key).chatPick = .auto
            let accountKey = AgentAccountPrefs.sessionPreferenceKey(key, agent: agent, account: account)
            ChatLiveSessionPrefs.set("owned-relaunch-1", for: f.project, agent: agent, preferenceKey: key)
            if hasQualifiedRecord {
                ChatLiveSessionPrefs.set("owned-relaunch-0", for: f.project, agent: agent, preferenceKey: accountKey)
            }
            ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: key, agent: agent))

            // This is orphan recovery after a crash, with no planned journal.
            let recovery = f.recovery()
            recovery.resume(model: f.model)
            await recovery.waitForCompletion()

            let calls = f.calls()
            XCTAssertEqual(calls.compactMap { $0["sid"] as? String },
                           hasQualifiedRecord ? ["owned-relaunch-0"] : [],
                           "The restored tab must use only its selected account's saved conversation")
            if hasQualifiedRecord, let args = calls.first?["argv"] as? [String] {
                let index = try XCTUnwrap(args.firstIndex(of: "--account"))
                XCTAssertEqual(args.dropFirst(index + 1).first, account)
            }
        }
    }

    /// Flipped: the claim used to be keyed by session alone, so a session could be continued once in its whole
    /// life. Now each quit episode continues once; replaying the same episode is still refused.
    func testEachQuitEpisodeContinuesOnceAndReplayIsRefused() async throws {
        try await fixture { f in
            f.defaults.set(true, forKey: RelaunchResumePrefs.key)
            ChatAutoContinuePrefs.setArmed(true, for: f.project)
            XCTAssertTrue(FileManager.default.createFile(atPath: f.root.appendingPathComponent("hold-result").path, contents: Data()))
            @MainActor func launch(_ tab:LiveChatRelaunchPlan.Observed, expectTurns: Int) async throws {
                f.seed([tab])
                let recovery = f.recovery() // fresh journal and recovery on the SAME directory
                recovery.resume(model: f.model); await recovery.waitForCompletion()
                if expectTurns > f.calls("turns").count { _ = await wait { f.calls("turns").count >= expectTurns } }
                try await Task.sleep(for: .milliseconds(300))
                XCTAssertEqual(f.calls("turns").count, expectTurns)
                ChatRegistry.shared.stopAll()
                ChatRegistry.shared.resetStartupHistoryForTesting()
            }
            let first = f.observed(1, midTurn: true)
            try await launch(first, expectTurns: 1)
            try await launch(first, expectTurns: 1) // same episode replayed
            var later = first
            later.quitAt = first.quitAt?.addingTimeInterval(7200)
            try await launch(later, expectTurns: 2) // a new interruption of the same session
        }
    }

}
