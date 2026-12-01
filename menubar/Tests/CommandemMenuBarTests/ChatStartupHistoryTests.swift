import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatStartupHistoryTests: XCTestCase {
    private struct Fixture {
        let root: URL
        let defaults: UserDefaults
        let model: CommandemModel
        let cli: URL
        let watchRoot: URL
        let project: String
    }
    private func wait(_ condition: () -> Bool) async -> Bool {
        let end = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            if condition() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        } while ProcessInfo.processInfo.systemUptime < end
        return condition()
    }
    private func fixture(_ body: @MainActor (Fixture) async throws -> Void) async throws {
        guard let optIn = ProcessInfo.processInfo.environment["COMMANDEM_STARTUP_HISTORY_TEST"] else {
            throw XCTSkip("Dedicated private startup-history native caller only")
        }
        guard optIn == "1" else { XCTFail("INSTRUMENT_INVALID: malformed startup-history opt-in"); return }
        guard TestPrefsOverride.active == nil, ChatRegistry.shared.allChats().isEmpty else {
            XCTFail("INSTRUMENT_INVALID: dedicated private native process required"); return
        }
        ChatRegistry.shared.resetStartupHistoryForTesting()
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("startup-history-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let suite = "commandem.startup-history." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active, journal = InteractionEventJournal.pathOverride
        let env = ProcessInfo.processInfo.environment
        let watchRoot = URL(fileURLWithPath: try XCTUnwrap(env["COMMANDEM_SUPPORT_DIR"]))
        let attributes = try FileManager.default.attributesOfItem(atPath: watchRoot.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              ThemeStore.supportDir.standardizedFileURL.path == watchRoot.standardizedFileURL.path else {
            XCTFail("INSTRUMENT_INVALID: caller-owned process-entry support directory required"); return
        }
        TestPrefsOverride.active = defaults; ChatTabStore.resetForTesting()
        InteractionEventJournal.pathOverride = root.appendingPathComponent("journal")
        setenv("COMMANDEM_HOME", root.path, 1)
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        defer {
            ChatRegistry.shared.stopAll(); ChatTabStore.resetForTesting()
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = journal
            TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite)
            for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] {
                if let value = env[key] { setenv(key, value, 1) } else { unsetenv(key) }
            }
            print("STARTUP_HISTORY_RETAINED " + root.path)
        }
        let project = "startup-owned-" + UUID().uuidString
        func metadata(_ sid: String, rows: [[String: Any]]) -> [String: Any] {
            ["schema_version": 1, "provider": "codex", "account": "default", "session": sid,
             "representation": "response_item", "source_current": true, "rows": rows,
             "has_more": true, "next_cursor": "owned-before-" + sid, "body_preview_limited": false,
             "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 40]]
        }
        for sid in ["owned-first", "owned-second"] {
            let rows: [[String: Any]] = (40..<80).map { index in
                ["event": "message", "role": index.isMultiple(of: 2) ? "user" : "assistant",
                 "text": "Owned saved row \(index)", "historical": true,
                 "source_id": "\(sid)-source-\(index)", "record_revision": "revision-\(index)"]
            }
            try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": metadata(sid, rows: rows)])
                .write(to: root.appendingPathComponent(sid + ".json"))
            var replay: [[String: Any]] = [["event": "hello", "provider": "codex", "project": project, "account": "default", "resumed": sid],
                                          ["event": "session", "session_id": sid]]
            replay += rows
            replay += [["event": "history_page", "history_page": metadata(sid, rows: [])], ["event": "ready"]]
            var bytes = Data()
            for event in replay { bytes.append(try JSONSerialization.data(withJSONObject: event)); bytes.append(10) }
            try bytes.write(to: root.appendingPathComponent(sid + ".replay"))
        }
        let cli = root.appendingPathComponent("commandem")
        try #"""
        #!/bin/sh
        set -eu
        umask 077
        dir=${0%/*}
        verb=$1
        printf '%s\n' BEGIN "$@" END >> "$dir/argv"
        sid=
        previous=
        for arg in "$@"; do
          if [ "$previous" = --session ] || [ "$previous" = --resume ]; then sid=$arg; fi
          previous=$arg
        done
        case "$sid" in owned-first|owned-second) ;; *) printf 'unexpected identity\n' >&2; exit 91;; esac
        if [ "$verb" = sessions ]; then
          if ! /bin/mkdir "$dir/local-active"; then printf 'OVERLAPPING_READERS\n' >> "$dir/refusals"; exit 93; fi
          trap '/bin/rmdir "$dir/local-active"' EXIT
          /bin/cat "$dir/$sid.json"
        elif [ "$verb" = chat ]; then
          printf '%s\n' "$$" > "$dir/chat.pid"
          trap 'rc=$?; printf "%s\n" "$rc" > "$dir/chat.exit"' EXIT
          trap 'exit 0' TERM HUP INT
          /bin/cat "$dir/$sid.replay"
          while IFS= read -r line; do printf 'TURN\n' >> "$dir/turns"; done
        else exit 92; fi
        """#.write(to: cli, atomically: false, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false)
        model.commandemPath = cli.path
        try await body(Fixture(root: root, defaults: defaults, model: model, cli: cli, watchRoot: watchRoot, project: project))
    }

    func testStartupSnapshotPrioritizesBothShownTabsAndBoundsOneAtATimeBackgroundPages() async throws {
        try await fixture { f in
            let args = ["sessions", "--view", "--page", "--json", "--agent", "codex", "--account", "default", "--session", "owned-first", "--limit", "40", "--", f.project]
            let captured = await HistoryPageCapture.read(executable: f.cli.path, arguments: args)
            XCTAssertTrue(captured.ok, "INSTRUMENT_INVALID: owned local page reader must close successfully")
            let decoded = try HistoryPageWire.decode(captured.output, exitCode: try XCTUnwrap(captured.exitCode),
                expected: .init(account: "default", session: "owned-first", representation: "response_item", before: "", provider: "codex"))
            guard case .page(let positive) = decoded else { XCTFail("INSTRUMENT_INVALID: fake page must be valid"); return }
            XCTAssertEqual(positive.typedRows.count, 40); XCTAssertTrue(positive.storePage.metadata.hasMore)
            let projects = (0..<100).map { $0 == 0 ? f.project : f.project + "-\($0)" }
            var retained: [(project: String, namespace: String)] = []
            @MainActor func addSavedTabs(project: String, pane: String) -> String {
                let first = ChatTabStore.addTab(to: pane).selected, second = ChatTabStore.addTab(to: pane).selected
                ChatTabStore.select(first, in: pane)
                for id in [first, second] {
                    let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane)
                    ChatAgentPrefs.setAgent("codex", for: namespace)
                    ChatLiveSessionPrefs.set(id == first ? "owned-first" : "owned-second", for: project, agent: "codex", preferenceKey: namespace)
                    retained.append((project, namespace))
                }
                return ChatTabStore.resolvedNamespace(forLocalID: first, inPane: pane)
            }
            var primary = ""
            for project in projects {
                let selected = addSavedTabs(project: project, pane: project)
                if project == f.project { primary = selected }
            }
            let secondaryPane = ChatRegistry.storageKey(for: projects[1], secondary: true)
            let secondary = addSavedTabs(project: projects[1], pane: secondaryPane)
            f.defaults.set(f.project, forKey: "commandem.lastSelection")
            f.defaults.set(PaneContent.project(projects[1]).encoded, forKey: "commandem.lastSecondary")
            let marked = ChatRegistry.chatStorageKey(key: primary, agent: "codex")
            ChatInterruptedPrefs.mark(for: marked)
            ChatTabStore.reloadForTesting()
            XCTAssertEqual(retained.count, 202)
            // Existing monitor only: private support + report-only/no sampling.
            XCTAssertEqual(ThemeStore.supportDir.standardizedFileURL.path, f.watchRoot.standardizedFileURL.path,
                "INSTRUMENT_INVALID: RenderWatch must never write owner support")
            guard ProcessInfo.processInfo.environment["COMMANDEM_HANG_RECOVER_SECONDS"] == "0",
                  ProcessInfo.processInfo.environment["COMMANDEM_HANG_NO_SAMPLE"] == "1",
                  ProcessInfo.processInfo.environment["COMMANDEM_RENDER_NO_NOTIFY"] == "1" else {
                XCTFail("INSTRUMENT_INVALID: report-only existing RenderWatch caller required"); return
            }
            guard RenderWatch.enabled else { XCTFail("INSTRUMENT_INVALID: existing RenderWatch must be enabled"); return }
            RenderWatch.start()
            #if DEBUG
            defer { RenderWatch.stopSamplerForTesting() }
            #endif
            let watchPath = f.watchRoot.appendingPathComponent("render_storms.log")
            let watchBefore = (try? String(contentsOf: watchPath, encoding: .utf8)) ?? ""
            let beganWall = Date()
            let began = ProcessInfo.processInfo.systemUptime
            let stream = CommandemStream(model: f.model, diagnosticsSink: { _ in })
            let snapshot: [String: Any] = ["event": "snapshot", "stale": false, "projects": projects.map { ["name": $0, "working_dir": f.root.path] }]
            stream.handle(line: try JSONSerialization.data(withJSONObject: snapshot))
            let dispatchMS = Int((ProcessInfo.processInfo.systemUptime - began) * 1000)
            let snapshotCount = f.model.projects.count
            @MainActor func restored(_ project: String, _ namespace: String) -> Bool {
                ChatRegistry.shared.existingChat(project: project, key: namespace, agent: "codex")?.savedHistory?.messages.count == 40
            }
            let visibleReady = await self.wait { restored(f.project, primary) && restored(projects[1], secondary) }
            let visibleMS = Int((ProcessInfo.processInfo.systemUptime - began) * 1000)
            var allBudgetReady = false
            if visibleReady {
                allBudgetReady = await self.wait { ChatRegistry.shared.allChats().filter { $0.chat.savedHistory != nil }.count == 6 }
            }
            let completionMS = Int((ProcessInfo.processInfo.systemUptime - began) * 1000)
            // A fixed observation tail allows the existing one-second sampler
            // to observe this bounded startup transaction; no readiness waiver.
            try await Task.sleep(nanoseconds: 2_100_000_000)
            // Freeze the measurement BEFORE any readiness failure is emitted:
            // XCTest assertion reporting can itself occupy the main thread.
            let endedWall = Date()
            let watchAfter = (try? String(contentsOf: watchPath, encoding: .utf8)) ?? ""
            let watchComplete = watchAfter.hasPrefix(watchBefore) && (watchAfter.isEmpty || watchAfter.hasSuffix("\n"))
            let appended = watchComplete ? String(watchAfter.dropFirst(watchBefore.count)) : ""
            let clock = ISO8601DateFormatter()
            // Existing watch stamps have whole-second resolution. The append
            // boundary excludes pre-window records; round date bounds explicitly.
            let lower = Date(timeIntervalSince1970: floor(beganWall.timeIntervalSince1970))
            let upper = Date(timeIntervalSince1970: ceil(endedWall.timeIntervalSince1970))
            let records = appended.split(separator: "\n").filter { line in
                guard let stamp = line.split(separator: " ", maxSplits: 1).first,
                      let date = clock.date(from: String(stamp)) else { return false }
                return date >= lower && date <= upper
            }
            let stallDetected = records.filter { $0.contains(" STALL detected ") }.count
            let hangDetected = records.filter { $0.contains(" HANG main unresponsive ") }.count
            let loaded = ChatRegistry.shared.allChats().filter { $0.chat.savedHistory != nil }
            print("STARTUP_HISTORY_MEASURE projects=100 retained=202 dispatch_ms=\(dispatchMS) visible_ready=\(visibleReady) visible_ms=\(visibleMS) budget_ready=\(allBudgetReady) budget_ms=\(completionMS) loaded=\(loaded.count)")
            print("STARTUP_HISTORY_WATCH valid=\(watchComplete) start=\(clock.string(from: beganWall)) end=\(clock.string(from: endedWall)) stall_detected=\(stallDetected) hang_detected=\(hangDetected)")
            XCTAssertEqual(snapshotCount, 100, "INSTRUMENT_INVALID: actual startup snapshot must be admitted")
            XCTAssertTrue(watchComplete, "INSTRUMENT_INVALID: watch window was rotated or partially captured")
            XCTAssertTrue(visibleReady, "STARTUP_RETAINED_HISTORY: both shown saved tabs must load without selection/provider start")
            if visibleReady { XCTAssertTrue(allBudgetReady, "Exactly two shown + four background first pages must complete") }
            if visibleReady {
                XCTAssertEqual(loaded.count, 6, "Global launch budget must not hydrate every retained tab")
                let raw = try String(contentsOf: f.root.appendingPathComponent("argv"), encoding: .utf8)
                let calls = raw.components(separatedBy: "BEGIN\n").dropFirst().map { $0.components(separatedBy: "END\n")[0].split(separator: "\n").map(String.init) }
                XCTAssertEqual(calls.count, 7, "One calibration plus two visible + four background pages")
                XCTAssertTrue(calls.allSatisfy { $0.first == "sessions" && $0.contains("--page") && !$0.contains("--before") })
                XCTAssertEqual(calls[1].last, f.project); XCTAssertEqual(calls[2].last, projects[1])
                for value in loaded {
                    XCTAssertEqual(value.chat.messages.count, 40); XCTAssertNil(value.chat.sessionID)
                    XCTAssertFalse(value.chat.everStarted); XCTAssertFalse(value.chat.isRunning); XCTAssertFalse(value.chat.connected)
                    XCTAssertFalse(value.chat.interruptedNotice, "A passive read is not a reconnected provider")
                    let owner = ChatHistoryOwnerBox()
                    XCTAssertTrue(owner.present(chat: value.chat, project: value.project))
                    let reader = ChatHistoryPresentation(currentOwner: { owner.owner() }, validateExecutable: { owner.executableIsCurrent() })
                    reader.configure(chat: value.chat, project: value.project)
                    XCTAssertTrue(reader.isAvailable, "Passive source must bind the actual reader without granting live permissions")
                    XCTAssertNil(value.chat.permissionCommandemPath)
                    reader.deactivate(); owner.deactivate()
                }
            }
            XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: marked))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("chat.pid").path))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("turns").path))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("refusals").path))
            XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: ChatTabStore.state(for: f.project).selected, inPane: f.project), primary)
            XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: ChatTabStore.state(for: secondaryPane).selected, inPane: secondaryPane), secondary)

        }
    }

    func testMarkedLaneStillAdmitsRealTypedReplayAndDoesNotAutomaticallyContinue() async throws {
        try await fixture { f in
            let chat = CommandemChat(); defer { chat.stop() }
            chat.registryProject = f.project; chat.registryPreferenceKey = f.project; chat.registryAgent = "codex"
            let key = try XCTUnwrap(chat.unsentStorageKey)
            var initialTrace: [String] = []
            chat.initialHistoryTraceForTesting = { initialTrace.append($0) }
            // Same real owned stand-in pattern as ChatProcessLedgerTests:
            // owner actually exits, exact birth-matching proxy remains alive,
            // actual production reconciler marks this precise lane.
            func sleeper() throws -> Process {
                let p = Process(); p.executableURL = URL(fileURLWithPath: "/bin/sleep"); p.arguments = ["30"]
                p.standardInput = FileHandle.nullDevice; p.standardOutput = FileHandle.nullDevice; p.standardError = FileHandle.nullDevice
                try p.run(); return p
            }
            let previousOwner = try sleeper(), previousProxy = try sleeper()
            defer {
                for p in [previousOwner, previousProxy] {
                    if p.isRunning { p.terminate() }
                    p.waitUntilExit()
                    ChatProcessLedger.remove(pid: p.processIdentifier)
                }
            }
            let ownerBirth = ChatProcessLedger.realLstart(previousOwner.processIdentifier)
            let proxyBirth = ChatProcessLedger.realLstart(previousProxy.processIdentifier)
            guard !ownerBirth.isEmpty, !proxyBirth.isEmpty else {
                XCTFail("INSTRUMENT_INVALID: owned previous owner/proxy birth identities required"); return
            }
            XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
            ChatProcessLedger.append(.init(pid: previousProxy.processIdentifier, lstart: proxyBirth,
                project: f.project, agent: "codex", ownerPid: previousOwner.processIdentifier,
                ownerLstart: ownerBirth, preferenceKey: f.project))
            previousOwner.terminate()
            let ownerClosed = await self.wait { !previousOwner.isRunning }
            guard ownerClosed else { XCTFail("INSTRUMENT_INVALID: stand-in previous owner must close before reconcile"); return }
            previousOwner.waitUntilExit()
            XCTAssertTrue(previousProxy.isRunning)
            let outcomes = ChatProcessLedger.reconcileOrphansFromPreviousLaunch()
            let outcome = try XCTUnwrap(outcomes.first { $0.entry.pid == previousProxy.processIdentifier })
            XCTAssertTrue(outcome.verifiedAliveBeforeSignal); XCTAssertTrue(outcome.signalSent)
            let orphanClosed = await self.wait { !previousProxy.isRunning }
            guard orphanClosed else { XCTFail("INSTRUMENT_INVALID: exact owned orphan must be reconciled before new replay"); return }
            previousProxy.waitUntilExit()
            XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: key))
            XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(key: f.project + "\u{1}tab:9", agent: "codex")))
            chat.start(commandemPath: f.cli.path, project: f.project, mode: "default", resume: "owned-first", agent: "codex")
            let ready = await self.wait { chat.connected && !chat.loading && chat.savedHistory != nil }
            XCTAssertTrue(ready, "INSTRUMENT_INVALID: real fake proxy must deliver typed replay and ready")
            XCTAssertEqual(chat.messages.count, 40); XCTAssertEqual(chat.savedHistory?.scope.session, "owned-first")
            XCTAssertTrue(chat.interruptedNotice); XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
            XCTAssertEqual(initialTrace.filter { $0.contains("HISTORY-INITIAL-METADATA") }.count, 1)
            XCTAssertEqual(initialTrace.filter { $0.contains("HISTORY-INITIAL-ADMITTED rows=40 conversations=40 has_more=true") }.count, 1)
            XCTAssertFalse(initialTrace.contains { $0.contains("Owned saved row") || $0.contains("owned-before-") })
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("turns").path))
            chat.stop()
            let closed = await self.wait {
                guard let text = try? String(contentsOf: f.root.appendingPathComponent("chat.pid"), encoding: .utf8),
                      let pid = Int32(text.trimmingCharacters(in: .newlines)),
                      FileManager.default.fileExists(atPath: f.root.appendingPathComponent("chat.exit").path) else { return false }
                errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH
            }
            XCTAssertTrue(closed, "INSTRUMENT_INVALID: exact owned fake proxy must close")
        }
    }
    func testShownPanePriorityMirrorsPinnedFollowingAndHiddenRestoreDecisions() async throws {
        try await fixture { f in
            let other = f.project + "-other"
            @MainActor func saved(_ project: String, _ pane: String) -> String {
                let id = ChatTabStore.addTab(to: pane).selected
                let ns = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane)
                ChatAgentPrefs.setAgent("codex", for: ns)
                ChatLiveSessionPrefs.set("owned-first", for: project, agent: "codex", preferenceKey: ns)
                return ns
            }
            let primary = saved(f.project, f.project)
            let followingPane = ChatRegistry.storageKey(for: f.project, secondary: true)
            let following = saved(f.project, followingPane)
            let pinnedPane = ChatRegistry.storageKey(for: other, secondary: true)
            let pinned = saved(other, pinnedPane)
            for _ in 0..<6 { _ = saved(other, other) }
            f.defaults.set(f.project, forKey: "commandem.lastSelection")
            f.defaults.set("project", forKey: "commandem.defaultSecondPane")
            ChatTabPrefs.setTab(ProjectDetailView.Tab.chat.rawValue, forKey: followingPane)
            f.defaults.set(PaneContent.project(f.project).encoded, forKey: "commandem.lastSecondary")
            let follow = ChatStartupHistory.plan(projects: [f.project, other])
            XCTAssertEqual(Array(follow.prefix(2)).map(\.namespace), [primary, following])
            XCTAssertEqual(follow.count, 6)
            f.defaults.set(PaneContent.project(other).encoded, forKey: "commandem.lastSecondary")
            let pin = ChatStartupHistory.plan(projects: [f.project, other])
            XCTAssertEqual(Array(pin.prefix(2)).map(\.namespace), [primary, pinned])
            f.defaults.set("", forKey: "commandem.lastSecondary")
            f.defaults.set(true, forKey: "commandem.roadmapCompanionHidden")
            XCTAssertEqual(ChatStartupHistory.plan(projects: [f.project, other]).count, 5,
                "A dismissed secondary has one priority slot + four bounded background pages")
        }
    }

    func testExactAccountMovedNamespaceAndFreshPrivateUnknownScopeExclusions() async throws {
        try await fixture { f in
            var namespaces: [String] = []
            for _ in 0..<5 {
                let id = ChatTabStore.addTab(to: f.project).selected
                let ns = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: f.project)
                ChatAgentPrefs.setAgent("codex", for: ns)
                ChatLiveSessionPrefs.set("owned-first", for: f.project, agent: "codex", preferenceKey: ns)
                namespaces.append(ns)
            }
            AgentAccountPrefs.set("work", agent: "codex", for: f.project, preferenceKey: namespaces[0])
            let slot = AgentAccountPrefs.sessionPreferenceKey(namespaces[0], agent: "codex", account: "work")
            ChatLiveSessionPrefs.set("owned-second", for: f.project, agent: "codex", preferenceKey: slot)
            ChatPickPrefs.setPick(.fresh, for: namespaces[1], agent: "codex")
            PrivacyModePrefs.set(.incognito, project: f.project, paneKey: namespaces[2])
            ChatLiveSessionPrefs.set("@latest", for: f.project, agent: "codex", preferenceKey: namespaces[3])
            let checked = ChatCheckScopePrefs.Context(project: f.project, namespace: namespaces[4], agent: "codex", account: "default")
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: String(repeating: "a", count: 24), sessionID: "owned-first", context: checked))
            let pane = ChatRegistry.storageKey(for: f.project, secondary: true)
            XCTAssertTrue(ChatTabStore.move(1, from: f.project, to: pane, before: nil))
            ChatTabStore.reloadForTesting()
            let plan = ChatStartupHistory.plan(projects: [f.project])
            XCTAssertEqual(plan.count, 1)
            let exact = try XCTUnwrap(plan.first)
            XCTAssertEqual(exact.namespace, namespaces[0]); XCTAssertEqual(exact.account, "work")
            XCTAssertEqual(exact.session, "owned-second"); XCTAssertTrue(ChatStartupHistory.isCurrent(exact))
        }
    }

    func testSelectedRealStartWinsAgainstAlreadyReadingPassivePageWithoutErasingOrStaleAdoption() async throws {
        try await fixture { f in
            let id = ChatTabStore.addTab(to: f.project).selected
            let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: f.project)
            ChatAgentPrefs.setAgent("codex", for: namespace)
            ChatLiveSessionPrefs.set("owned-first", for: f.project, agent: "codex", preferenceKey: namespace)
            f.defaults.set(f.project, forKey: "commandem.lastSelection")
            f.defaults.set("none", forKey: "commandem.defaultSecondPane")
            let gate = f.root.appendingPathComponent("initial-gate")
            XCTAssertEqual(mkfifo(gate.path, 0o600), 0)
            var fd: Int32 = -1
            func release() {
                if fd >= 0 {
                    _ = Data("release\n".utf8).withUnsafeBytes { Darwin.write(fd, $0.baseAddress!, $0.count) }
                    Darwin.close(fd); fd = -1
                }
            }
            defer { release() }
            let originalScript = try String(contentsOf: f.cli, encoding: .utf8)
            let gated = originalScript.replacingOccurrences(of: "if [ \"$verb\" = sessions ]; then\n", with:
                "if [ \"$verb\" = sessions ]; then\n  printf 'ready\\n' > \"$dir/gate-entered\"\n  IFS= read -r released < \"$dir/initial-gate\"\n")
            XCTAssertNotEqual(originalScript, gated)
            try gated.write(to: f.cli, atomically: false, encoding: .utf8)
            let late = f.root.appendingPathComponent("owned-first.json")
            let data = try String(contentsOf: late, encoding: .utf8).replacingOccurrences(of: "Owned saved row", with: "LATE PASSIVE ROW")
            try data.write(to: late, atomically: false, encoding: .utf8)
            let stream = CommandemStream(model: f.model, diagnosticsSink: { _ in })
            stream.handle(line: try JSONSerialization.data(withJSONObject: ["event": "snapshot", "stale": false,
                "projects": [["name": f.project, "working_dir": f.root.path]]]))
            let entered = await self.wait {
                if fd < 0 { fd = Darwin.open(gate.path, O_WRONLY | O_NONBLOCK | O_NOFOLLOW) }
                return fd >= 0 && FileManager.default.fileExists(atPath: f.root.appendingPathComponent("gate-entered").path)
            }
            guard entered else { XCTFail("INSTRUMENT_INVALID: actual passive receiver must reach its owned FIFO barrier"); return }
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: namespace, agent: "codex"))
            let before = chat.generation
            chat.start(commandemPath: f.cli.path, project: f.project, mode: "default", resume: "owned-first", agent: "codex")
            let ready = await self.wait { chat.connected && !chat.loading && chat.savedHistory != nil }
            XCTAssertTrue(ready, "INSTRUMENT_INVALID: selected real fake proxy must reach ready while passive is held")
            XCTAssertGreaterThan(chat.generation, before)
            XCTAssertEqual(chat.messages.count, 40)
            XCTAssertFalse(chat.messages.contains { $0.text.contains("LATE PASSIVE ROW") })
            release()
            let closed = await self.wait { !ChatRegistry.shared.startupHistoryIsLoadingForTesting }
            XCTAssertTrue(closed, "Actual startup task must complete after the passive child is released")
            XCTAssertTrue(ChatRegistry.shared.existingChat(project: f.project, key: namespace, agent: "codex") === chat)
            XCTAssertEqual(chat.savedHistory?.generation, chat.generation)
            XCTAssertEqual(chat.messages.count, 40)
            XCTAssertFalse(chat.messages.contains { $0.text.contains("LATE PASSIVE ROW") }, "Stale passive result must not overwrite live replay")
            chat.stop()
            let stopped = await self.wait { FileManager.default.fileExists(atPath: f.root.appendingPathComponent("chat.exit").path) }
            XCTAssertTrue(stopped)
        }
    }

    func testSingleSelectedHeavyFirstPagePublishes400Rows40ConversationsWithinSourceBound() async throws {
        try await fixture { f in
            guard HistoryPageWire.rowLimit >= 400 else {
                XCTFail("INSTRUMENT_INVALID: this separate stage requires adopted 400-raw-row wire bounds"); return
            }
            let id = ChatTabStore.addTab(to: f.project).selected
            let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: f.project)
            ChatAgentPrefs.setAgent("codex", for: namespace)
            ChatLiveSessionPrefs.set("owned-first", for: f.project, agent: "codex", preferenceKey: namespace)
            f.defaults.set(f.project, forKey: "commandem.lastSelection")
            f.defaults.set("none", forKey: "commandem.defaultSecondPane")
            var rows: [[String: Any]] = []
            for index in 0..<40 {
                rows.append(["event": "message", "role": index.isMultiple(of: 2) ? "user" : "assistant",
                    "text": String(repeating: "Owned heavy conversation. ", count: 250), "historical": true,
                    "source_id": "heavy-conversation-\(index)", "record_revision": "heavy-revision-\(index)"])
                for detail in 0..<9 {
                    rows.append(["event": "history_activity", "role": "assistant", "history_partial": true,
                        "history_activity_kind": "thinking", "text": String(repeating: "Owned heavy detail. ", count: 380),
                        "historical": true, "source_id": "heavy-detail-\(index)-\(detail)", "record_revision": "heavy-revision-\(index)-\(detail)"])
                }
            }
            let payloadBytes = try rows.reduce(0) { try $0 + JSONSerialization.data(withJSONObject: $1).count }
            XCTAssertEqual(rows.count, 400)
            XCTAssertGreaterThan(payloadBytes, 2 * 1024 * 1024)
            XCTAssertLessThan(payloadBytes, HistoryPageWire.normalizedPayloadLimit)
            let path = f.root.appendingPathComponent("owned-first.json")
            var envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: path)) as? [String: Any])
            var page = try XCTUnwrap(envelope["history_page"] as? [String: Any])
            page["rows"] = rows
            page["accounting"] = ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": payloadBytes,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 400]
            envelope["history_page"] = page
            let wire = try JSONSerialization.data(withJSONObject: envelope)
            XCTAssertLessThan(wire.count, HistoryPageCapture.stdoutLimit)
            try wire.write(to: path)
            guard RenderWatch.enabled,
                  ProcessInfo.processInfo.environment["COMMANDEM_HANG_RECOVER_SECONDS"] == "0",
                  ProcessInfo.processInfo.environment["COMMANDEM_HANG_NO_SAMPLE"] == "1",
                  ProcessInfo.processInfo.environment["COMMANDEM_RENDER_NO_NOTIFY"] == "1" else {
                XCTFail("INSTRUMENT_INVALID: existing private report-only RenderWatch must be enabled"); return
            }
            let watchPath = f.watchRoot.appendingPathComponent("render_storms.log")
            let before = (try? String(contentsOf: watchPath, encoding: .utf8)) ?? ""
            RenderWatch.start()
            #if DEBUG
            defer { RenderWatch.stopSamplerForTesting() }
            #endif
            let began = ProcessInfo.processInfo.systemUptime
            let stream = CommandemStream(model: f.model, diagnosticsSink: { _ in })
            stream.handle(line: try JSONSerialization.data(withJSONObject: ["event": "snapshot", "stale": false,
                "projects": [["name": f.project, "working_dir": f.root.path]]]))
            let ready = await self.wait {
                ChatRegistry.shared.existingChat(project: f.project, key: namespace, agent: "codex")?.savedHistory?.messages.count == 400
                    && !ChatRegistry.shared.startupHistoryIsLoadingForTesting
            }
            let elapsed = Int((ProcessInfo.processInfo.systemUptime - began) * 1000)
            try await Task.sleep(nanoseconds: 2_100_000_000)
            let after = (try? String(contentsOf: watchPath, encoding: .utf8)) ?? ""
            func count(_ text: String, _ marker: String) -> Int { text.components(separatedBy: "\n").filter { $0.contains(marker) }.count }
            print("STARTUP_HEAVY_MEASURE raw_rows=400 conversations=40 payload_bytes=\(payloadBytes) wire_bytes=\(wire.count) ready=\(ready) publication_ms=\(elapsed) stall_detected_delta=\(count(after, " STALL detected ") - count(before, " STALL detected ")) hang_detected_delta=\(count(after, " HANG main unresponsive ") - count(before, " HANG main unresponsive "))")
            XCTAssertTrue(ready, "HEAVY_FIRST_PAGE: all bounded raw rows must survive stage-zero publication")
            if ready {
                let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: namespace, agent: "codex"))
                XCTAssertEqual(chat.messages.count, 400)
                XCTAssertEqual(chat.messages.filter { ["user", "assistant"].contains($0.role) }.count, 40)
                XCTAssertEqual(chat.messages.filter { $0.role == "history_activity" }.count, 360)
                XCTAssertEqual(chat.savedHistory?.scope.session, "owned-first")
                XCTAssertFalse(chat.everStarted); XCTAssertFalse(chat.connected); XCTAssertNil(chat.sessionID)
                XCTAssertNil(chat.permissionCommandemPath)
            }
            let argv = try String(contentsOf: f.root.appendingPathComponent("argv"), encoding: .utf8)
            XCTAssertEqual(argv.components(separatedBy: "BEGIN\n").count - 1, 1)
            XCTAssertFalse(argv.contains("\nchat\n")); XCTAssertFalse(argv.contains("\n--before\n"))
        }
    }

}
