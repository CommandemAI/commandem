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
    private func row(_ index: Int) -> [String: Any] {
        ["event": "message", "role": index.isMultiple(of: 2) ? "user" : "assistant",
         "text": "RESTORED-ROW-\(index) " + String(repeating: "Owned saved paragraph.\n", count: 3),
         "historical": true, "source_id": "restored-source-\(index)", "record_revision": "revision-\(index)"]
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
        for preset in ChatStylePreset.allCases {
            print("PAGING_LOOK_PRESET " + preset.name)
            // Keep going after a failure so one run names EVERY look that breaks.
            do { try await runPagingScenario(preset: preset) } catch {
                print("PAGING_LOOK_FAILED " + preset.name)
            }
        }
    }

    private func runPagingScenario(preset: ChatStylePreset?) async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("restored-pane-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let suite = "commandem.restored-pane." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active, journal = InteractionEventJournal.pathOverride
        let names = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_APPKIT_CHAT", "COMMANDEM_CHAT_LIST"]
        let previousEnv = Dictionary(uniqueKeysWithValues: names.map { ($0, ProcessInfo.processInfo.environment[$0]) })
        TestPrefsOverride.active = defaults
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
        replay += (40..<80).map(row)
        replay += [["event": "history_page", "provider": "codex", "history_page": metadata([], session: sid, more: true)], ["event": "ready"]]
        let replayData = try replay.map { try JSONSerialization.data(withJSONObject: $0) }.reduce(into: Data()) { $0.append($1); $0.append(10) }
        try replayData.write(to: root.appendingPathComponent("replay"))
        try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": metadata((0..<40).map(row), session: sid, more: false)]).write(to: root.appendingPathComponent("older.json"))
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
            XCTAssertEqual(chat.messages.count, 40)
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
                        if appKit { return (text.delegate as? AppKitTranscriptView.Coordinator)?.messages.count == 40 }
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
                        NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: readerScroll)
                        readerScroll.contentView.scroll(to: .zero); readerScroll.reflectScrolledClipView(readerScroll.contentView)
                        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: readerScroll)
                        print("HISTORY_READER_AFTER_EDGE " + viewport.passiveNativeBoundaryForTesting())
                        try await wait("actual older source endpoint and row installation") {
                            FileManager.default.fileExists(atPath: root.appendingPathComponent("page.argv").path)
                                && self.descendants(value).compactMap { $0 as? NSTextView }.contains { $0.string.contains("RESTORED-ROW-0 ") }
                        }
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
