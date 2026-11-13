import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class RestoredHistoryAppKitPagingTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func wait(_ reason: String, _ test: () -> Bool) async throws {
        let end = Date().addingTimeInterval(5)
        repeat { if test() { return }; try await Task.sleep(nanoseconds: 10_000_000) } while Date() < end
        XCTFail("INSTRUMENT_INVALID: " + reason)
        throw NSError(domain: "RestoredHistoryFixture", code: 1)
    }
    private func descendants(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(descendants) }
    private func posture(_ window: NSWindow) throws {
        guard !window.isKeyWindow, !window.isMainWindow,
              !NSScreen.screens.contains(where: { $0.frame.intersects(window.frame) }) else {
            throw NSError(domain: "RestoredHistoryFixturePosture", code: 1)
        }
    }
    private func observe(_ test: () -> Bool) async throws -> Bool {
        let end = Date().addingTimeInterval(5)
        repeat { if test() { return true }; try await Task.sleep(nanoseconds: 10_000_000) } while Date() < end
        return test()
    }
    /// What a restored session holds beyond plain turns. `notes`: an agent note every eighth row.
    /// `activity`: after row 5 of each forty, a saved turn of two long readable reasoning records and
    /// twenty-four command and output pairs (one fold of "N reasoning steps", one of "N saved steps"). One
    /// turn per forty keeps a whole page inside one reading window (40 rows at 204 plus 2,048 is 10,208).
    /// A live "thinking" row cannot be in this fixture: a historical replay event that is not a source-bound
    /// message or history_activity record rejects saved history outright (CommandemChat, "Observe replay
    /// ownership"), so a reading document never holds a thinking timeline, only saved reasoning.
    struct Content { var notes = false; var activity = false; var expand = false }

    private func row(_ index: Int, _ content: Content = .init()) -> [String: Any] {
        var text = "RESTORED-ROW-\(index) " + String(repeating: "Owned saved paragraph.\n", count: 3)
        var role = index.isMultiple(of: 2) ? "user" : "assistant"
        if content.notes, index % 8 == 3 {
            role = "user"
            text = ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] RESTORED-ROW-\(index) Handoff: the reader is merged."
                + " See `HistoryReadingWindow.swift:58` for the budget.\n\n(To reply to @coord-lane only: commandem announce --to @coord-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        }
        return ["event": "message", "role": role, "text": text,
         "historical": true, "source_id": "restored-source-\(index)", "record_revision": "revision-\(index)"]
    }

    private func activity(_ index: Int) -> [[String: Any]] {
        func record(_ kind: String, _ k: Int, _ extra: [String: Any]) -> [String: Any] {
            var value: [String: Any] = ["event": "history_activity", "role": "assistant", "historical": true,
                "history_partial": true, "history_activity_kind": kind,
                "source_id": "restored-source-\(index)-activity-\(k)", "record_revision": "revision-\(index)-\(k)"]
            for (key, v) in extra { value[key] = v }
            return value
        }
        let thought = (0..<30).map { "Step \($0): " + String(repeating: "weighing the next step against the plan ", count: 4) }.joined(separator: "\n")
        var out = [record("thinking", 0, ["text": thought]), record("thinking", 1, ["text": thought])]
        for pair in 0..<24 {
            out.append(record("tool_call", 2 + 2 * pair, ["tool": "exec_command", "tool_id": "call-\(index)-\(pair)",
                "tool_input": "go test ./pkg\(pair)/... -run " + String(repeating: "TestCase", count: 14), "text": ""]))
            out.append(record("tool_output", 3 + 2 * pair, ["tool_id": "call-\(index)-\(pair)",
                "text": "{\"exit_code\":0,\"output\":\"ok  commandem/pkg\(pair) 0.4s\"}"]))
        }
        return out
    }

    private func rows(_ range: Range<Int>, _ content: Content) -> [[String: Any]] {
        range.flatMap { index -> [[String: Any]] in
            [row(index, content)] + (content.activity && index % 40 == 5 ? activity(index) : [])
        }
    }
    private func metadata(_ rows: [[String: Any]], session: String, more: Bool) -> [String: Any] {
        var value: [String: Any] = ["schema_version": 1, "provider": "codex", "account": "default", "session": session,
            "representation": "response_item", "source_current": true, "rows": rows, "has_more": more,
            "body_preview_limited": false, "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0,
                "source_bytes": 1, "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": rows.count]]
        if more { value["next_cursor"] = "fixture-older-40" }
        return value
    }
    func testActualAppKitPaneCanLeaveRecentReplayAndReadOlderSourceRows() async throws {
        try await runPagingScenario(preset: nil)
    }

    /// The chat look added a document attribute (BandDecoration) that the saved
    /// reader's body seal did not know, so under the chat look the reader could
    /// never install a source projection and older pages were never requested.
    /// Every look preset must keep restored-history paging attached.
    func testOlderHistoryPagingWorksUnderEveryLookPreset() async throws {
        var failed: [String] = []
        // Every look pages plain rows, rows with note cards, and rows with a saved turn (folded saved
        // reasoning and saved steps). The paged document used to hold user and assistant rows only, so no
        // note card and no saved-step decoration was ever in it (re-audit 2026-11-13). A thinking Timeline
        // cannot be in a reading document: a historical replay event that is not a source-bound message or
        // a history_activity record rejects saved history outright, so restored reasoning is always the
        // saved-reasoning fold, which the saved turn here holds.
        for preset in ChatStylePreset.allCases {
            for content in [Content(), Content(notes: true), Content(activity: true)] {
                print("PAGING_LOOK_PRESET \(preset.name) notes=\(content.notes) activity=\(content.activity)")
                // Keep going after a failure so one run names EVERY look that breaks, then fail on all of them.
                do { try await runPagingScenario(preset: preset, content: content) }
                catch { failed.append("\(preset.name) notes=\(content.notes) activity=\(content.activity): \(error)") }
            }
        }
        XCTAssertEqual(failed, [], "paging broke under a look")
    }

    /// A restored note is a card with an avatar. Red before the fix: the avatar was a plain NSTextAttachment,
    /// which the history seal refuses, so the saved reader never trusted its own document and never paged.
    func testOlderHistoryPagingWorksWithNotesInRestoredHistory() async throws {
        try await runPagingScenario(preset: .conversation, content: .init(notes: true))
    }

    /// The control for the expansion test below: the same restored content, folded. If this fails the fixture
    /// is at fault, not the expansion.
    func testOlderHistoryPagingWorksWithSavedActivityFolded() async throws {
        try await runPagingScenario(preset: .conversation, content: .init(activity: true))
    }

    /// Saved steps and saved reasoning expanded IN the reading document. Red before the fix: one expansion
    /// printed several thousand characters, the body passed 12,000 (HistoryReadingWindow.maximumPaintedCost),
    /// the seal refused it and the reader stopped paging.
    func testOlderHistoryPagingSurvivesInlineExpansionInTheReader() async throws {
        try await runPagingScenario(preset: .conversation, content: .init(activity: true, expand: true))
    }

    /// Notes AND a saved turn in the same forty-row page: about 11,600 of the reader's 12,000 budget. The
    /// earlier lane saw the older page requested and not installed, silently, and dropped this scenario.
    /// It is back, and it prints the selector's own numbers when it fails (HistoryReadingWindow.Diagnostics).
    func testOlderHistoryPagingWorksWithNotesAndSavedActivityTogether() async throws {
        try await runPagingScenario(preset: .conversation, content: .init(notes: true, activity: true))
    }

    /// The shipped look and the legacy look, each over restored notes and over restored saved activity
    /// (expanded in place where the look expands in place). The four harness-only note and thinking variants
    /// were dropped from this matrix when the owner chose (2026-11-13): no build reaches them without a
    /// debug environment variable.
    ///
    /// Notes and saved activity run as SEPARATE scenarios on purpose. Together in one forty-row page they
    /// cost about 11,600 of the reader's 12,000 budget, and with that page the reader requested the older
    /// page but did not install it after one edge hit, under the legacy look as well as the shipped one
    /// (HISTORY_READER_ROWS stayed 40...79). That is a property of the reading window's budget, not of
    /// either look, and is recorded as an open finding rather than encoded here as a pass.
    func testOlderHistoryPagingWorksUnderEveryNoteAndThinkVariant() async throws {
        defer { HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped }
        var failed: [String] = []
        for (note, think) in [(NoteLookVariant.shipped, ThinkLookVariant.shipped), (.today, .today)] {
            HarnessLookSwitch.note = note; HarnessLookSwitch.think = think
            for content in [Content(notes: true), Content(activity: true, expand: think == .shipped)] {
                print("PAGING_VARIANT \(note) \(think) notes=\(content.notes) activity=\(content.activity)")
                do { try await runPagingScenario(preset: .conversation, content: content) }
                catch { failed.append("\(note) \(think) notes=\(content.notes): \(error)") }
            }
        }
        XCTAssertEqual(failed, [], "paging broke under a note or thinking look")
    }

    /// Every distinct run link in the reading document.
    private func runLinks(_ text: NSTextView) -> [(url: URL, at: Int)] {
        guard let storage = text.textStorage else { return [] }
        var seen = Set<UUID>(), out: [(URL, Int)] = []
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrun",
                  seen.insert(hit.id).inserted else { return }
            out.append((url, range.location))
        }
        return out
    }

    private func runPagingScenario(preset: ChatStylePreset?, content: Content = .init()) async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("restored-pane-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let suite = "commandem.restored-pane." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active, journal = InteractionEventJournal.pathOverride
        let names = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_APPKIT_CHAT", "COMMANDEM_CHAT_LIST"]
        let previousEnv = Dictionary(uniqueKeysWithValues: names.map { ($0, ProcessInfo.processInfo.environment[$0]) })
        TestPrefsOverride.active = defaults
        HistoryReadingWindow.lastDiagnostics = .init(); ChatHistoryPaging.lastRefusalForDiagnostics = ""
        ChatHistoryPaging.statusTrailForDiagnostics = []
        preset?.apply(to: defaults)
        for name in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] { setenv(name, root.path, 1) }
        setenv("COMMANDEM_CHAT_LIST", "0", 1)
        InteractionEventJournal.pathOverride = root.appendingPathComponent("journal.jsonl")
        defer {
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = journal
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            for (key, value) in previousEnv { if let value { setenv(key, value, 1) } else { unsetenv(key) } }
            print("RESTORED_PANE_RETAINED " + root.path)
        }
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        let project = "restored-fixture-" + UUID().uuidString, sid = "owned-restored-session"
        let fake = root.appendingPathComponent("commandem")
        var replay: [[String: Any]] = [["event": "hello", "provider": "codex", "project": project, "account": "default", "resumed": sid], ["event": "session", "session_id": sid]]
        let recent = rows(40..<80, content)
        replay += recent
        replay += [["event": "history_page", "provider": "codex", "history_page": metadata([], session: sid, more: true)], ["event": "ready"]]
        let replayData = try replay.map { try JSONSerialization.data(withJSONObject: $0) }.reduce(into: Data()) { $0.append($1); $0.append(10) }
        try replayData.write(to: root.appendingPathComponent("replay"))
        try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": metadata(rows(0..<40, content), session: sid, more: false)]).write(to: root.appendingPathComponent("older.json"))
        let script = #"""
        #!/bin/sh
        set -eu
        umask 077
        dir=${0%/*}
        if [ "$1" = chat ]; then
          printf '%s\n' "$@" > "$dir/chat.argv"
          printf '%s\n' "$$" > "$dir/chat.pid"
          trap 'rc=$?; printf "%s\n" "$rc" > "$dir/chat.exit"' EXIT
          trap 'exit 0' TERM HUP INT
          /bin/cat "$dir/replay"
          while IFS= read -r line; do :; done
        elif [ "$1" = sessions ]; then
          page=0
          for arg in "$@"; do if [ "$arg" = --page ]; then page=1; fi; done
          if [ "$page" = 1 ]; then printf '%s\n' "$@" > "$dir/page.argv"; /bin/cat "$dir/older.json"; else printf '{}\n'; fi
        else printf '{}\n'; fi
        """#
        try script.write(to: fake, atomically: false, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fake.path)
        let chat = CommandemChat(); chat.registryProject = project; chat.registryPreferenceKey = project; chat.registryAgent = "codex"
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false)
        model.commandemPath = fake.path
        chat.start(commandemPath: fake.path, project: project, mode: "default", resume: sid, model: "default", effort: "default", agent: "codex", account: "default", workbench: false)
        chat.controlKey = CommandemChat.controlKey(project: project, resume: sid, mode: "default", agent: "codex", autonomy: "")
            + "|main|account:default|privacy:" + PrivacyMode.standard.rawValue
        var host: NSHostingView<AnyView>?, window: Window?
        func unmount() { host?.rootView = AnyView(EmptyView()); window?.orderOut(nil); window?.contentView = nil; window?.close(); host = nil; window = nil }
        var failure: Error?
        do {
            try await wait("typed recent replay admission") { chat.savedHistory != nil && chat.connected && !chat.loading }
            XCTAssertEqual(chat.messages.count, recent.count)
            for appKit in [false, true] {
                setenv("COMMANDEM_APPKIT_CHAT", appKit ? "1" : "0", 1)
                let value = NSHostingView(rootView: AnyView(ChatPaneView(project: project, model: model, chat: chat,
                    mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"), chatAgent: .constant("codex"),
                    chatWorkbench: .constant(false), pick: .constant(.providerResume("codex", sid)), reloadNonce: .constant(0), findRequest: .constant(0)).defaultAppStorage(defaults)))
                host = value; value.frame = NSRect(x: 0, y: 0, width: 800, height: 640)
                let own = Window(contentRect: NSRect(x: -12000, y: -12000, width: 800, height: 640), styleMask: [.borderless], backing: .buffered, defer: false)
                window = own; own.isReleasedWhenClosed = false; own.contentView = value
                try posture(own); own.setIsVisible(true); value.layoutSubtreeIfNeeded(); try posture(own)
                try await wait("pane actual native mount") { self.descendants(value).contains { $0 is NSTextView } }
                // Yield for the selected actual native update, rather than
                // sleeping a guessed fixed mount interval. Preserve verdict if
                // this bounded readiness observation never arrives.
                let readyEnd = Date().addingTimeInterval(3)
                while Date() < readyEnd {
                    let ready = descendants(value).compactMap { $0 as? NSTextView }.contains { text in
                        if appKit { return (text.delegate as? AppKitTranscriptView.Coordinator)?.messages.count == recent.count }
                        return (text.delegate as? TranscriptDocView.Coordinator)?.historyViewport != nil
                    }
                    if ready { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                // Read-only source/executable admission probe. It owns a
                // different navigation object and never changes pane/chat state.
                let probeOwner = ChatHistoryOwnerBox()
                let sourceAdmitted = probeOwner.present(chat: chat, project: project)
                let probe = ChatHistoryPresentation(currentOwner: { probeOwner.owner() }, validateExecutable: { probeOwner.executableIsCurrent() })
                probe.configure(chat: chat, project: project)
                let nativeOwner = descendants(value).compactMap { ($0 as? NSTextView)?.delegate as? TranscriptDocView.Coordinator }.first
                let facts: [String: Any] = ["appKitRequested": appKit, "appKitSelected": AppKitTranscriptView.enabled,
                    "listSelected": ChatListView.enabled, "sourceRows": chat.savedHistory?.messages.count ?? -1,
                    "sourceAdmitted": sourceAdmitted, "probeAvailable": probe.isAvailable,
                    "sourceFailure": chat.savedHistoryFailure ?? "", "paneViewportAttached": nativeOwner?.historyViewport != nil,
                    "paneTokenAvailable": nativeOwner?.historyViewport?.currentToken != nil, "generation": chat.generation]
                let label = appKit ? "appkit" : "default"
                print("HISTORY_BINDING " + label + " " + String(decoding: try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]), as: UTF8.self))
                probe.deactivate(); probeOwner.deactivate()
                XCTAssertTrue(sourceAdmitted, "INSTRUMENT_INVALID: actual source binding must remain admitted")
                XCTAssertTrue(facts["probeAvailable"] as? Bool == true, "INSTRUMENT_INVALID: source and executable must qualify")
                if !appKit {
                    // Actual native source binding is the already calibrated
                    // healthy control. AX button visibility is not the oracle.
                    XCTAssertNotNil(nativeOwner?.historyViewport)
                    XCTAssertNotNil(nativeOwner?.historyViewport?.currentToken,
                        "INSTRUMENT_INVALID: default pane must admit its real native source viewport")
                } else {
                    let text = try XCTUnwrap(descendants(value).compactMap { $0 as? NSTextView }.first { $0.delegate is AppKitTranscriptView.Coordinator })
                    let scroll = try XCTUnwrap(text.enclosingScrollView)
                    let owner = try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator)
                    try posture(own)
                    NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
                    scroll.contentView.scroll(to: .zero); scroll.reflectScrolledClipView(scroll.contentView)
                    NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
                    let entered = try await observe {
                        self.descendants(value).compactMap { ($0 as? NSTextView)?.delegate as? TranscriptDocView.Coordinator }
                            .contains { $0.historyViewport?.currentToken != nil }
                    }
                    XCTAssertTrue(entered, "APPKIT_SOURCE_PAGER_DISCONNECTED: exhausted loaded top must enter bounded saved reading")
                    if entered {
                        let reading = try XCTUnwrap(descendants(value).compactMap { $0 as? TranscriptTextView }.first {
                            ($0.delegate as? TranscriptDocView.Coordinator)?.historyViewport?.currentToken != nil
                        })
                        let readerScroll = try XCTUnwrap(reading.enclosingScrollView)
                        let readingOwner = try XCTUnwrap(reading.delegate as? TranscriptDocView.Coordinator)
                        let viewport = try XCTUnwrap(readingOwner.historyViewport)
                        print("HISTORY_READER_BEFORE " + viewport.passiveNativeBoundaryForTesting())
                        let nativeReady = try await observe {
                            viewport.passiveNativeBoundaryForTesting().split(separator: " ").contains("trusted=true")
                        }
                        print("HISTORY_READER_READY " + viewport.passiveNativeBoundaryForTesting())
                        guard nativeReady else {
                            XCTFail("INSTRUMENT_INVALID: entered saved reader has not admitted its native installed frame")
                            throw NSError(domain: "RestoredHistoryReaderReadiness", code: 1)
                        }
                        if content.notes {
                            XCTAssertTrue(reading.string.contains("@coord-lane"), "INSTRUMENT_INVALID: the reading document must hold a note card")
                        }
                        if content.expand {
                            // Open every folded run IN the reading document, through the real link route.
                            let folded = runLinks(reading)
                            XCTAssertGreaterThanOrEqual(folded.count, 2, "INSTRUMENT_INVALID: the reading document must hold folded saved runs")
                            let before = reading.textStorage?.length ?? 0
                            for link in folded {
                                XCTAssertTrue(readingOwner.textView(reading, clickedOnLink: link.url, at: link.at))
                            }
                            let expanded = try await observe {
                                reading.string.contains("Saved steps") && reading.string.contains("Saved reasoning")
                            }
                            XCTAssertTrue(expanded, "INSTRUMENT_INVALID: the saved runs must expand in the reading document")
                            print("HISTORY_READER_EXPANDED utf16 \(before) -> \(reading.textStorage?.length ?? 0) "
                                + viewport.passiveNativeBoundaryForTesting() + " write=" + readingOwner.historyNativeWriteForTesting
                                + " seal=" + readingOwner.sourceProjectionInstallationPhaseForTesting)
                            let stillTrusted = try await observe {
                                viewport.passiveNativeBoundaryForTesting().split(separator: " ").contains("trusted=true")
                            }
                            XCTAssertTrue(stillTrusted, "EXPANSION_DETACHED_PAGING: " + readingOwner.sourceProjectionInstallationPhaseForTesting)
                            guard stillTrusted else { throw NSError(domain: "RestoredHistoryExpansion", code: 1) }
                        }
                        NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: readerScroll)
                        readerScroll.contentView.scroll(to: .zero); readerScroll.reflectScrolledClipView(readerScroll.contentView)
                        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: readerScroll)
                        print("HISTORY_READER_AFTER_EDGE " + viewport.passiveNativeBoundaryForTesting())
                        // The plain fixture's whole older page fits one reading window, so its oldest row
                        // arrives in one step. Richer content costs more than one window, so the proof there is
                        // the row adjacent to the old top (39 is never a note): it exists only in the older page.
                        let rich = content.notes || content.activity
                        let landmark = rich ? "RESTORED-ROW-39 " : "RESTORED-ROW-0 "
                        let paged = try await observe {
                            FileManager.default.fileExists(atPath: root.appendingPathComponent("page.argv").path)
                                && self.descendants(value).compactMap { $0 as? NSTextView }.contains { $0.string.contains(landmark) }
                        }
                        if !paged {
                            let numbers = self.descendants(value).compactMap { ($0 as? NSTextView)?.string }.joined(separator: "\n")
                                .components(separatedBy: "RESTORED-ROW-").dropFirst().compactMap { Int($0.prefix(while: { $0.isNumber })) }
                            print("HISTORY_READER_ROWS min=\(numbers.min() ?? -1) max=\(numbers.max() ?? -1) count=\(Set(numbers).count)")
                            print("HISTORY_READER_NOT_PAGED requested=\(FileManager.default.fileExists(atPath: root.appendingPathComponent("page.argv").path)) "
                                + viewport.passiveNativeBoundaryForTesting() + " write=" + readingOwner.historyNativeWriteForTesting
                                + " seal=" + readingOwner.sourceProjectionInstallationPhaseForTesting)
                            print("HISTORY_READER_SELECTOR refusal=[" + ChatHistoryPaging.lastRefusalForDiagnostics
                                + "] last=[" + HistoryReadingWindow.lastDiagnostics.summary + "]")
                            print("HISTORY_READER_TRAIL " + ChatHistoryPaging.statusTrailForDiagnostics.joined(separator: " | "))
                        } else {
                            print("HISTORY_READER_PAGED last=[" + HistoryReadingWindow.lastDiagnostics.summary + "]")
                        }
                        XCTAssertTrue(paged, "OLDER_HISTORY_NOT_PAGED: the reader must request the older page and install its rows ("
                            + readingOwner.sourceProjectionInstallationPhaseForTesting + "); refusal=["
                            + ChatHistoryPaging.lastRefusalForDiagnostics + "] selector=[" + HistoryReadingWindow.lastDiagnostics.summary
                            + "] trail=[" + ChatHistoryPaging.statusTrailForDiagnostics.suffix(10).joined(separator: " | ") + "]")
                        guard paged else { throw NSError(domain: "RestoredHistoryPaging", code: 1) }
                        NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: readerScroll)
                        let args = try String(contentsOf: root.appendingPathComponent("page.argv"), encoding: .utf8).split(separator: "\n").map(String.init)
                        XCTAssertTrue(args.contains("--page") && args.contains("--before") && args.contains("fixture-older-40") && args.contains(sid))
                        let latest = try XCTUnwrap(reading.chatHistoryContextMenuRoutes)
                        XCTAssertTrue(latest.snapshot().isCurrent && latest.snapshot().canGoToLatest)
                        latest.perform(.goToLatest)
                        try await wait("Latest must return to chosen AppKit renderer") {
                            self.descendants(value).contains { ($0 as? NSTextView)?.delegate is AppKitTranscriptView.Coordinator }
                        }
                    }
                    NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
                    _ = owner
                }
                unmount()
            }
        } catch { failure = error }
        unmount(); chat.stop()
        try await wait("owned fake chat closure") {
            guard let raw = try? String(contentsOf: root.appendingPathComponent("chat.pid"), encoding: .utf8), let pid = Int32(raw.trimmingCharacters(in: .newlines)),
                  FileManager.default.fileExists(atPath: root.appendingPathComponent("chat.exit").path) else { return false }
            errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH
        }
        if let failure { throw failure }
    }
}
