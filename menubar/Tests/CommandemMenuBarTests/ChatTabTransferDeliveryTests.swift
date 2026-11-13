import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission 667 task "Certify actual native drag, fresh ordinary/ephemeral
/// drafts and local IPC continuity with discriminating controls and full
/// gates." Prior Mission work certified the STORE layer (ChatTabTransferTests,
/// ChatTabRootTransferTests) and the composer-registry layer in isolation
/// (ComposerMirrorCoordinationTests, ChatTabSelectionRefusalTests) -- but no
/// existing test drives the REAL production move handler
/// (ProjectDetailView.handleTabMove / .moveTabToOtherPane, private methods)
/// against a REAL running provider process and a REAL native composer at the
/// same time, so nothing proves session id, draft text and the live process
/// all survive ONE actual move together.
///
/// What "actual native drag" means here, and what it does not (recorded
/// honestly, matching this design doc's own repeated disclosure across
/// Missions 714-717): a literal OS-level drag (mouseDown -> mouseDragged ->
/// mouseUp delivered as synthetic NSEvents) cannot complete a real
/// NSDraggingSession from this test process -- AppKit's drag tracking loop
/// polls `NSEvent.pressedMouseButtons`, which is real HID hardware state no
/// in-process `sendEvent`/`postEvent` can set (the exact limitation this
/// Mission's own verification log names repeatedly). So these controls drive
/// the move through `ProjectDetailView.chatTabMoveFixtureActions`, a
/// `#if DEBUG` seam added alongside this test (mirroring the already-accepted
/// `chatTabSelectionFixtureActions` / `ChatTabStrip.moveAvailableForTesting`
/// precedent): it calls the ACTUAL PRIVATE `handleTabMove`/`moveTabToOtherPane`
/// methods -- the same validated path a real drop or the pill's "Move to
/// Other Pane" accessibility action calls -- never a direct
/// `ChatTabStore.move`, which the design doc's own verification section
/// explicitly distinguishes from "the production adapter." Everything else
/// is real: a real spawned process (a local NDJSON fixture, no AI provider,
/// no network), a real native `ComposerTextView` inside a mounted
/// `ComposerField`, and real `ChatDraftPrefs`/`ChatTabStore` persistence.
@MainActor
final class ChatTabTransferDeliveryTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private static func findEditor(in view: NSView) -> ComposerTextView? {
        if let editor = view as? ComposerTextView { return editor }
        for child in view.subviews {
            if let editor = findEditor(in: child) { return editor }
        }
        return nil
    }

    /// A deterministic local executable: no claude/codex/gemini, no account,
    /// no network. Emits the minimal real wire shape (hello/session/ready)
    /// CommandemChat.handle(_:) parses, then blocks reading stdin forever so
    /// the process stays alive (a real pid, a real `isRunning == true`) until
    /// the test tears it down -- the "local executable fixture" bar the
    /// design doc's own verification section asks for ("prove object/PID/
    /// session... continuity without invoking an AI provider, account or
    /// network").
    private func writeIPCFixture(sessionID: String) throws -> URL {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("chat-tab-transfer-ipc-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let script = root.appendingPathComponent("fixture-chat")
        let body = """
        #!/bin/sh
        printf '{"event":"hello"}\\n'
        printf '{"event":"session","session_id":"\(sessionID)"}\\n'
        printf '{"event":"ready"}\\n'
        while IFS= read -r _line; do :; done
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        return script
    }

    private func waitUntil(timeout: TimeInterval = 5, _ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while !condition() {
            guard Date() < deadline else {
                throw NSError(domain: "ChatTabTransferDeliveryFixture", code: 1,
                    userInfo: [NSLocalizedDescriptionKey: "condition never became true within \(timeout)s"])
            }
            try await Task.sleep(for: .milliseconds(25))
        }
    }

    // ISOLATION: ChatTabStore's GLOBAL defaultsKey (and the per-pane
    // privacyMode/draft keys this file also scans by namespace substring)
    // have no injectable `defaults` parameter -- routed through
    // TestPrefsOverride into a per-test isolated suite.
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-tab-transfer-delivery-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    /// One mounted pane: a real running chat (ordinary tab) plus a real file
    /// tab, both moved to the companion pane via the actual
    /// `moveTabToOtherPane` handler. Certifies three things AT ONCE, which is
    /// exactly what no prior test did together: the namespace/session/process
    /// identity survive (IPC continuity), the in-flight native draft survives
    /// (composer handoff), and the file tab's project/path survive.
    func testProductionMoveToOtherPaneCarriesSessionProcessAndOrdinaryDraft() async throws {
        let pane = "tabxfer-ordinary-" + UUID().uuidString
        let companion = ChatRegistry.storageKey(for: pane, secondary: true)
        let registry = ChatRegistry.shared
        defer {
            for id in [0, 1, 2, 3] {
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: id))
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: companion, tab: id))
            }
            for key in defaults.dictionaryRepresentation().keys
                where ChatTabStore.key(key, belongsTo: pane) || ChatTabStore.key(key, belongsTo: companion) {
                defaults.removeObject(forKey: key)
            }
        }

        // tab 1: an ordinary chat. tab 2: a file. Re-select 1 so ChatPaneView
        // (not FilePaneView) is what actually mounts.
        ChatTabStore.addTab(to: pane)                                   // [0, 1], selected 1
        ChatTabStore.openFile(project: pane, path: "fixture.swift", in: pane) // [0, 1, 2], selected 2
        ChatTabStore.select(1, in: pane)
        let chatNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: pane)

        let sessionID = "fixture-sid-" + UUID().uuidString
        let fixture = try writeIPCFixture(sessionID: sessionID)
        defer { try? FileManager.default.removeItem(at: fixture.deletingLastPathComponent()) }

        let chat = registry.chat(project: pane, key: chatNamespace, agent: "claude")
        defer { chat.stop() }

        let model = CommandemModel()
        model.commandemPath = fixture.path
        let project = CommandemProject(name: pane, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let state = ProjectViewState(project: pane)
        state.tab = .chat
        let detail = ProjectDetailView(project: project, model: model, chat: CommandemChat(),
            state: state, chatRegistry: registry, previewLocalCommentCount: 0)
        let host = NSHostingView(rootView: detail.frame(width: 900, height: 700))
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 700),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }

        // Let the production auto-start task (350ms debounce) spawn the real
        // fixture process and let its hello/session/ready lines actually
        // reach CommandemChat.handle(_:) on main.
        host.layoutSubtreeIfNeeded()
        try await waitUntil(timeout: 5) { chat.isRunning && chat.sessionID == sessionID }
        let pidBefore = try XCTUnwrap(chat.processIdentifierForTesting)

        var editor: ComposerTextView?
        for _ in 0..<60 {
            host.layoutSubtreeIfNeeded()
            if let found = Self.findEditor(in: host) { editor = found; break }
            try await Task.sleep(for: .milliseconds(25))
        }
        let composer = try XCTUnwrap(editor, "the production ComposerField never mounted its native editor")

        let liveDraft = "fresh in-flight draft \(UUID().uuidString.prefix(8))"
        composer.insertText(liveDraft, replacementRange: NSRange(location: 0, length: composer.string.utf16.count))
        // Prove the debounce genuinely had not fired yet -- otherwise the
        // later equality below would be true for the wrong reason (elapsed
        // real time, not the synchronous flush the move handler performs).
        XCTAssertNotEqual(ChatDraftPrefs.draft(for: chatNamespace), liveDraft,
                          "fresh typing must precede the binding/persistence debounce")

        let before = ChatTabStore.state(for: pane)
        XCTAssertEqual(before.ids, [0, 1, 2])

        let actions = detail.chatTabMoveFixtureActions
        actions.moveToOtherPane(1)  // the chat tab
        actions.moveToOtherPane(2)  // the file tab

        let afterSource = ChatTabStore.state(for: pane)
        XCTAssertEqual(afterSource.ids, [0], "both moved tabs are gone from the source pane")
        let afterDest = ChatTabStore.state(for: companion)
        // The companion pane's own native tab 0 plus the two arrived tabs.
        XCTAssertEqual(afterDest.ids.count, 3, "both tabs arrived at the companion pane")

        // Namespace identity: the SAME conversation, now owned by the other pane.
        let arrivedChatID = try XCTUnwrap(afterDest.ids.first { id in
            ChatTabStore.resolvedNamespace(forLocalID: id, inPane: companion) == chatNamespace
        })
        XCTAssertEqual(ChatRegistry.basePaneKey(chatNamespace), companion)

        // Live IPC continuity: the SAME object, SAME pid, SAME session --
        // never stopped, never restarted, by this move.
        XCTAssertTrue(registry.existingChat(project: pane, key: chatNamespace) === chat,
                      "the move never closed/reopened the chat object")
        XCTAssertTrue(chat.isRunning)
        XCTAssertEqual(chat.processIdentifierForTesting, pidBefore, "the move never restarted the provider process")
        XCTAssertEqual(chat.sessionID, sessionID, "the move never re-resumed or re-spawned a session")

        // Composer handoff: the freshly typed, still-debouncing draft was
        // captured by the move's synchronous flush, not dropped.
        XCTAssertEqual(ChatDraftPrefs.draft(for: chatNamespace), liveDraft)

        // File tab: project/path travel, distinct from the chat's namespace.
        let arrivedFileID = try XCTUnwrap(afterDest.ids.first { afterDest.fileTab($0) != nil })
        let movedFile = afterDest.fileTab(arrivedFileID)
        XCTAssertEqual(movedFile?.project, pane)
        XCTAssertEqual(movedFile?.path, "fixture.swift")
        XCTAssertNil(ChatTabStore.state(for: pane).fileTab(arrivedFileID))

        ChatDraftPrefs.setDraft("", for: chatNamespace)
    }

    /// The discriminating control the design doc's verification section asks
    /// for: a deliberately broken path (skip the composer flush entirely --
    /// the exact historical bug class this Mission's "As built" section
    /// names: "a destination mounted before the source flushes... reads
    /// older text") must fail the SAME assertion the test above passes on.
    /// Proves the prior test's draft assertion is a genuine discriminator,
    /// not a vacuous pass.
    func testSkippingTheComposerFlushLosesTheFreshlyTypedDraft() async throws {
        let pane = "tabxfer-brokenflush-" + UUID().uuidString
        let companion = ChatRegistry.storageKey(for: pane, secondary: true)
        let registry = ChatRegistry.shared
        defer {
            ComposerFlushRegistry.skipFlushForTesting = false
            for id in [0, 1] {
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: id))
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: companion, tab: id))
            }
            for key in defaults.dictionaryRepresentation().keys
                where ChatTabStore.key(key, belongsTo: pane) || ChatTabStore.key(key, belongsTo: companion) {
                defaults.removeObject(forKey: key)
            }
        }

        ChatTabStore.addTab(to: pane)   // [0, 1], selected 1
        let chatNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: pane)
        let staleDraft = "stale committed draft"
        ChatDraftPrefs.setDraft(staleDraft, for: chatNamespace)

        let sessionID = "fixture-sid-" + UUID().uuidString
        let fixture = try writeIPCFixture(sessionID: sessionID)
        defer { try? FileManager.default.removeItem(at: fixture.deletingLastPathComponent()) }
        let chat = registry.chat(project: pane, key: chatNamespace, agent: "claude")
        defer { chat.stop() }

        let model = CommandemModel()
        model.commandemPath = fixture.path
        let project = CommandemProject(name: pane, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let state = ProjectViewState(project: pane)
        state.tab = .chat
        let detail = ProjectDetailView(project: project, model: model, chat: CommandemChat(),
            state: state, chatRegistry: registry, previewLocalCommentCount: 0)
        let host = NSHostingView(rootView: detail.frame(width: 900, height: 700))
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 700),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }

        host.layoutSubtreeIfNeeded()
        try await waitUntil(timeout: 5) { chat.isRunning && chat.sessionID == sessionID }

        var editor: ComposerTextView?
        for _ in 0..<60 {
            host.layoutSubtreeIfNeeded()
            if let found = Self.findEditor(in: host) { editor = found; break }
            try await Task.sleep(for: .milliseconds(25))
        }
        let composer = try XCTUnwrap(editor)
        let liveDraft = "a different, freshly typed, never-persisted draft"
        composer.insertText(liveDraft, replacementRange: NSRange(location: 0, length: composer.string.utf16.count))
        XCTAssertNotEqual(ChatDraftPrefs.draft(for: chatNamespace), liveDraft)

        // THE BREAK: the move proceeds without the native-editor flush ever
        // running -- simulating the exact historical bug class, not a
        // reimplementation of it.
        ComposerFlushRegistry.skipFlushForTesting = true
        detail.chatTabMoveFixtureActions.moveToOtherPane(1)

        XCTAssertEqual(ChatTabStore.state(for: companion).ids, [0, 1], "the move itself still succeeds")
        XCTAssertNotEqual(ChatDraftPrefs.draft(for: chatNamespace), liveDraft,
                          "without the flush, the freshly typed draft is LOST -- it never reached persistence")
        XCTAssertEqual(ChatDraftPrefs.draft(for: chatNamespace), staleDraft,
                       "the destination is left reading the stale, pre-typing draft")

        ChatDraftPrefs.setDraft("", for: chatNamespace)
    }

    /// Ephemeral (incognito) drafts must never touch defaults, yet the design
    /// doc requires them to "survive, consumed by the arriving composer."
    /// Before this Mission's fix, `ChatComposerViews.swift`'s
    /// `onFlushPersist` did nothing at all for an ephemeral chat -- the
    /// freshly typed text was captured by the first debounce layer (into the
    /// `draft` binding) but then simply discarded when the source pane's
    /// ChatPaneView tore down, because the arriving pane's own `onAppear`
    /// unconditionally resets an ephemeral `draft` to "" (nothing persisted
    /// to load). The fix routes it through `chat.pendingDraft` -- the SAME
    /// in-memory tee already used for the roadmap "work on it in chat"
    /// handoff, which survives because `chat` itself is the one object that
    /// does not change across the move. This proves the full round trip:
    /// typed in the source -> carried in memory -> consumed by a FRESH
    /// mount of the arriving pane's own real composer -- never touching disk.
    func testProductionMoveCarriesAnEphemeralDraftInMemoryWithoutPersistingIt() async throws {
        let pane = "tabxfer-ephemeral-" + UUID().uuidString
        let companion = ChatRegistry.storageKey(for: pane, secondary: true)
        let registry = ChatRegistry.shared
        defer {
            defaults.removeObject(forKey: "commandem.privacyMode.pane." + pane + "\u{1}tab:1")
            for id in [0, 1] {
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: id))
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: companion, tab: id))
            }
            for key in defaults.dictionaryRepresentation().keys
                where ChatTabStore.key(key, belongsTo: pane) || ChatTabStore.key(key, belongsTo: companion) {
                defaults.removeObject(forKey: key)
            }
        }

        ChatTabStore.addTab(to: pane)   // [0, 1], selected 1
        let chatNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: pane)
        // Incognito is scoped by PANE KEY in PrivacyModePrefs -- the exact
        // namespace this tab resolves to, matching what ChatPaneView's
        // .onAppear reads (`PrivacyModePrefs.effective(project:paneKey:)`
        // keyed on `chat.registryPreferenceKey`, i.e. this namespace).
        PrivacyModePrefs.set(.incognito, paneKey: chatNamespace)
        XCTAssertTrue(PrivacyModePrefs.effective(paneKey: chatNamespace).usesEphemeralRetention)

        let sessionID = "fixture-sid-" + UUID().uuidString
        let fixture = try writeIPCFixture(sessionID: sessionID)
        defer { try? FileManager.default.removeItem(at: fixture.deletingLastPathComponent()) }
        let chat = registry.chat(project: pane, key: chatNamespace, agent: "claude")
        defer { chat.stop() }

        let model = CommandemModel()
        model.commandemPath = fixture.path
        let project = CommandemProject(name: pane, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let state = ProjectViewState(project: pane)
        state.tab = .chat
        let detail = ProjectDetailView(project: project, model: model, chat: CommandemChat(),
            state: state, chatRegistry: registry, previewLocalCommentCount: 0)
        let host = NSHostingView(rootView: detail.frame(width: 900, height: 700))
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 700),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }

        host.layoutSubtreeIfNeeded()
        try await waitUntil(timeout: 5) { chat.isRunning && chat.sessionID == sessionID }

        var editor: ComposerTextView?
        for _ in 0..<60 {
            host.layoutSubtreeIfNeeded()
            if let found = Self.findEditor(in: host) { editor = found; break }
            try await Task.sleep(for: .milliseconds(25))
        }
        let composer = try XCTUnwrap(editor)
        let ephemeralDraft = "unsent incognito draft \(UUID().uuidString.prefix(8))"
        composer.insertText(ephemeralDraft, replacementRange: NSRange(location: 0, length: composer.string.utf16.count))
        XCTAssertTrue(ChatDraftPrefs.draft(for: chatNamespace).isEmpty,
                      "an ephemeral draft is never written to defaults, even mid-debounce")

        XCTAssertNil(chat.pendingDraft)
        detail.chatTabMoveFixtureActions.moveToOtherPane(1)

        XCTAssertEqual(ChatTabStore.state(for: companion).ids, [0, 1])
        XCTAssertTrue(ChatDraftPrefs.draft(for: chatNamespace).isEmpty,
                      "still never written to defaults after the move")
        XCTAssertEqual(chat.pendingDraft, ephemeralDraft,
                       "the in-memory handoff carried it -- chat itself never changed across the move")

        // Tear the SOURCE pane's host down cleanly before mounting the
        // destination -- its own background `.task`s (usage, privacy
        // preflight, ...) get a chance to cancel instead of being torn
        // down mid-await by a forced rootView replacement on the SAME
        // host, which one real run surfaced as an unrelated AsyncTesting
        // phase-transition crash (deinit racing an in-flight Task is a
        // real hazard of this harness technique, not of the production
        // move/handoff code this test actually certifies).
        window.orderOut(nil)
        window.contentView = nil
        try await Task.sleep(for: .milliseconds(150))

        // Mount the ARRIVING pane fresh, in its OWN window (secondaryChat:
        // true, the companion key), and let its own real
        // onAppear -> consumePendingDraft() pick the carried text back up
        // into its own real native editor.
        let arrivedID = try XCTUnwrap(ChatTabStore.state(for: companion).ids.last)
        let destState = ProjectViewState(project: pane, prefKey: companion)
        destState.tab = .chat
        let destDetail = ProjectDetailView(project: project, model: model, chat: CommandemChat(),
            state: destState, chatRegistry: registry, secondaryChat: true, previewLocalCommentCount: 0)
        let destHost = NSHostingView(rootView: destDetail.frame(width: 900, height: 700))
        let destWindow = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 700),
            styleMask: [.borderless], backing: .buffered, defer: false)
        destWindow.isReleasedWhenClosed = false
        destWindow.contentView = destHost
        destWindow.setIsVisible(true)
        defer { destWindow.orderOut(nil); destWindow.contentView = nil; destWindow.close() }

        var destEditor: ComposerTextView?
        for _ in 0..<120 {
            destHost.layoutSubtreeIfNeeded()
            if let found = Self.findEditor(in: destHost) { destEditor = found; break }
            try await Task.sleep(for: .milliseconds(25))
        }
        let composer2 = try XCTUnwrap(destEditor, "the arriving pane's composer never mounted")
        try await waitUntil(timeout: 5) {
            destHost.layoutSubtreeIfNeeded()
            return composer2.string == ephemeralDraft
        }
        XCTAssertEqual(composer2.string, ephemeralDraft,
                       "the arriving composer never consumed the carried ephemeral draft")
        XCTAssertNil(chat.pendingDraft, "consumePendingDraft() clears the tee once read")
        XCTAssertTrue(ChatDraftPrefs.draft(for: chatNamespace).isEmpty,
                      "consuming it in memory must still never touch defaults")
        _ = arrivedID
    }
}
