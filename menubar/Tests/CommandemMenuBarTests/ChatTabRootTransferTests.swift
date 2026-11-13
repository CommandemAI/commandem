import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission 667 task 4: moving a pane's ORIGINAL tab 0 between panes. Tab 0 is
/// different from tab N because its namespace IS the pane key
/// (`chatTabKey(pane, 0) == pane`), so once it leaves, that namespace lives in
/// the destination pane and the source pane must never re-synthesize an id-0
/// tab that would collide with the moved conversation. These pure controls pin
/// the policy defined in docs/design-pane-tab-transfer.md ("Task 4"): the
/// namespace travels unchanged, the source pane is marked `rootMoved` and
/// backfilled (promote next, else a fresh new-namespace conversation), nothing
/// is orphaned or silently inherited, and a refused move changes nothing.
///
/// Several of these FAIL without the source change: `moveRoot` would not exist,
/// `normalized` would resurrect a colliding id 0, and `closing` would allow
/// emptying a vacated pane.
// ISOLATION: ChatTabStore.defaultsKey and ChatTabFallbackPrefs.key have no
// injectable `defaults` parameter -- routed through TestPrefsOverride into a
// per-test isolated suite instead of racing other `swift test` processes on
// the real, shared defaults domain.
@MainActor
final class ChatTabRootTransferTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-tab-root-transfer-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatTabStore.resetForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    // MARK: namespace travels, ownership transfers

    func testMovingRootTabPreservesItsNamespaceAndTransfersOwnership() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))

        // The destination lists a fresh local id whose namespace resolves to
        // tab 0's ORIGINAL namespace -- the bare pane key "A".
        let b = ChatTabStore.state(for: "B")
        guard let newID = b.ids.last else { return XCTFail("destination gained no tab") }
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: newID, inPane: "B"), "A")
        XCTAssertEqual(b.selected, newID, "a cross-pane move selects the arriving tab")

        // The root namespace "A" is now OWNED by pane B.
        XCTAssertEqual(ChatRegistry.basePaneKey("A"), "B")
    }

    // MARK: vacated-pane backfill -- promote existing next tab

    func testVacatedPanePromotesExistingNextTabWithoutRekey() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        let tab1NS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertEqual(tab1NS, "A\u{1}tab:1")

        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))

        let a = ChatTabStore.state(for: "A")
        XCTAssertFalse(a.ids.contains(0), "the moved root tab is not resurrected in the source pane")
        XCTAssertEqual(a.ids.first, 1, "the existing next tab becomes the first display slot")
        XCTAssertEqual(a.rootMoved, true)
        XCTAssertEqual(a.selected, 1, "selection falls to the promoted first tab")
        // Promotion is DISPLAY only: tab 1 keeps its OWN namespace, never
        // rekeyed into the root namespace.
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A"), tab1NS)
    }

    // MARK: vacated-pane backfill -- fresh conversation when none remain

    // MARK: Mission 715 -- the reacting pane must tell "a sibling was
    // promoted" from "a stand-in was synthesized"; both read as one tab +
    // rootMoved in the persisted state, so the store records which.

    func testRootMoveWithSiblingsIsNotRecordedAsBackfill() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        XCTAssertFalse(ChatTabStore.rootWasBackfilled("A"),
                       "a promoted sibling is what the user had; the pane keeps showing Chat")
    }

    func testRootMoveOfSoleTabIsRecordedAsBackfill() {
        XCTAssertFalse(ChatTabStore.rootWasBackfilled("A"), "nothing moved yet")
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        XCTAssertTrue(ChatTabStore.rootWasBackfilled("A"),
                      "the fresh stand-in is not what the user asked to see; the pane falls to Roadmap")
        XCTAssertFalse(ChatTabStore.rootWasBackfilled("B"), "the destination is never marked")
    }

    func testBackfillMarkerIsTransient() {
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        XCTAssertTrue(ChatTabStore.rootWasBackfilled("A"))
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: "A").rootMoved, true, "the durable flag survives a reload")
        XCTAssertTrue(ChatTabStore.rootWasBackfilled("A"),
                      "the in-memory marker is untouched by a reload within one process")
        ChatTabStore.resetForTesting()
        XCTAssertFalse(ChatTabStore.rootWasBackfilled("A"), "reset clears it like the rest of the model")
    }

    func testMovingTheBackfillAgainKeepsAFreshNonRootConversation() throws {
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        let first = try XCTUnwrap(ChatTabStore.state(for: "A").ids.first)
        let movedNamespace = ChatTabStore.resolvedNamespace(forLocalID: first, inPane: "A")

        XCTAssertTrue(ChatTabStore.move(first, from: "A", to: "B", before: nil))
        let source = ChatTabStore.state(for: "A")
        XCTAssertEqual(source.ids, [first + 1], "a second departure must not empty the pane")
        XCTAssertEqual(source.selected, first + 1)
        XCTAssertEqual(source.next, first + 2, "a moved namespace must never be reissued")
        XCTAssertEqual(source.rootMoved, true)
        XCTAssertFalse(source.ids.contains(0))
        XCTAssertEqual(ChatTabStore.currentOwner(of: movedNamespace), "B")
    }

    func testEachLastTabDepartureEmitsADistinctBackfillWithoutMarkingTheDestination() throws {
        XCTAssertNil(ChatTabStore.lastBackfillID(for: "A"))
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        for expected in 1...3 {
            XCTAssertEqual(ChatTabStore.lastBackfillID(for: "A"), expected)
            XCTAssertEqual(ChatTabStore.state(for: "A").ids, [expected])
            XCTAssertNil(ChatTabStore.lastBackfillID(for: "B"))
            if expected < 3 {
                XCTAssertTrue(ChatTabStore.move(expected, from: "A", to: "B", before: nil))
            }
        }
        XCTAssertEqual(ChatTabStore.state(for: "A").next, 4)
    }

    func testSiblingPromotionEmitsNoBackfillUntilTheLastSiblingLeaves() {
        ChatTabStore.addTab(to: "A")
        ChatTabStore.addTab(to: "A")
        let remainingNamespace = ChatTabStore.resolvedNamespace(forLocalID: 2, inPane: "A")
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        XCTAssertNil(ChatTabStore.lastBackfillID(for: "A"))
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [2])
        XCTAssertEqual(ChatTabStore.state(for: "A").selected, 2)
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 2, inPane: "A"), remainingNamespace)
        XCTAssertNil(ChatTabStore.lastBackfillID(for: "A"))
        XCTAssertTrue(ChatTabStore.move(2, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.lastBackfillID(for: "A"), 3)
    }

    func testRefusalsAndReordersDoNotEmitAnotherBackfill() {
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        ChatTabStore.addTab(to: "A")
        XCTAssertFalse(ChatTabStore.move(1, from: "A", to: "A", before: nil))
        XCTAssertFalse(ChatTabStore.move(99, from: "A", to: "B", before: nil))
        XCTAssertFalse(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        ChatTabStore.reorder(2, in: "A", before: 1)
        XCTAssertEqual(ChatTabStore.lastBackfillID(for: "A"), 1)
        XCTAssertNil(ChatTabStore.lastBackfillID(for: "B"))
    }

    func testBackfillWitnessIsTransientAndReloadDoesNotEmitADeparture() {
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        let raw = defaults.string(forKey: ChatTabStore.defaultsKey) ?? ""
        XCTAssertFalse(raw.contains("lastBackfill"))
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.lastBackfillID(for: "A"), 1)
        ChatTabStore.resetForTesting()
        XCTAssertNil(ChatTabStore.lastBackfillID(for: "A"))
    }

    /// Mount the production detail view, not a copy of its fallback logic.
    /// Deliver the actual store move while it is showing Chat. The soak gate
    /// prevents every provider start; this fictional fixture uses no live CLI.
    func testMountedPaneFallsToRoadmapOnTheSecondDepartureButNotOnMount() async throws {
        try await verifyMountedFallback(.roadmap)
    }

    func testMountedPaneStaysOnChatWhenFallbackIsDisabled() async throws {
        try await verifyMountedFallback(.chat)
    }

    private func verifyMountedFallback(_ mode: ChatTabFallbackPrefs.Mode) async throws {
        let priorFallback = defaults.object(forKey: ChatTabFallbackPrefs.key)
        defaults.set(mode.rawValue, forKey: ChatTabFallbackPrefs.key)
        defer {
            if let priorFallback { defaults.set(priorFallback, forKey: ChatTabFallbackPrefs.key) }
            else { defaults.removeObject(forKey: ChatTabFallbackPrefs.key) }
        }
        let priorSoak = ProcessInfo.processInfo.environment["COMMANDEM_SOAK"]
        setenv("COMMANDEM_SOAK", "1", 1)
        defer {
            if let priorSoak { setenv("COMMANDEM_SOAK", priorSoak, 1) }
            else { unsetenv("COMMANDEM_SOAK") }
        }
        let _ = NSApplication.shared
        let name = "Tab fallback fixture " + UUID().uuidString
        let companion = ChatRegistry.storageKey(for: name, secondary: true)
        XCTAssertTrue(ChatTabStore.moveRoot(from: name, to: companion, before: nil))
        let first = try XCTUnwrap(ChatTabStore.state(for: name).ids.first)
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: first, inPane: name)
        let project = CommandemProject(name: name, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let model = CommandemModel()
        model.commandemPath = "/usr/bin/true"
        let state = ProjectViewState(project: name)
        state.tab = .chat
        let host = NSHostingView(rootView: ProjectDetailView(project: project, model: model,
            chat: CommandemChat(), state: state, chatRegistry: ChatRegistry.shared,
            previewLocalCommentCount: 0).frame(width: 900, height: 700))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 900, height: 700),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer {
            window.orderOut(nil)
            window.contentView = nil
            ChatRegistry.shared.closeChatTab(namespace: namespace)
            for id in first...(first + 3) {
                ChatRegistry.shared.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: name, tab: id))
            }
            defaults.removeObject(forKey: "commandem.tab.\(name)")
        }
        try await Task.sleep(for: .milliseconds(250))
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(state.tab, .chat, "mounting a historical backfill must not yank the pane away")

        XCTAssertTrue(ChatTabStore.move(first, from: name, to: companion, before: nil))
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [first + 1])
        XCTAssertEqual(ChatTabStore.lastBackfillID(for: name), first + 1)
        // Allow a real SwiftUI render even in the Chat opposite: an immediate
        // pre-render assertion would trivially pass before the observer runs.
        try await Task.sleep(for: .milliseconds(250))
        for _ in 0..<20 where state.tab != mode.tab {
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertEqual(state.tab, mode.tab, "the mounted pane must honor the current fallback choice")
        try await Task.sleep(for: .milliseconds(100))
        host.layoutSubtreeIfNeeded()
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_FALLBACK_CAPTURE"] {
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            try png.write(to: URL(fileURLWithPath: path + "-" + mode.rawValue + ".png"),
                          options: .withoutOverwriting)
        }

        // Deliberately return to Chat and give the pane a real sibling.
        // Removing one of the two tabs is the opposite treatment: it must
        // preserve Chat, even though an old backfill event is still present.
        state.tab = .chat
        // Changing Settings affects only the next action, never the current
        // pane. Flip away and back while mounted to make that distinction real.
        defaults.set(mode == .chat ? "roadmap" : "chat", forKey: ChatTabFallbackPrefs.key)
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(state.tab, .chat, "a preference write is not a last-tab departure")
        defaults.set(mode.rawValue, forKey: ChatTabFallbackPrefs.key)
        ChatTabStore.addTab(to: name)
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(state.tab, .chat)
        XCTAssertTrue(ChatTabStore.move(first + 1, from: name, to: companion, before: nil))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [first + 2])
        XCTAssertEqual(state.tab, .chat, "a surviving sibling must remain visible")
        XCTAssertEqual(ChatTabStore.lastBackfillID(for: name), first + 1)

        XCTAssertTrue(ChatTabStore.move(first + 2, from: name, to: companion, before: nil))
        try await Task.sleep(for: .milliseconds(250))
        for _ in 0..<20 where state.tab != mode.tab {
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertEqual(state.tab, mode.tab, "a later last-sibling departure must honor the preference")
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [first + 3])

        // ProjectDetailView is reused across project switches in production.
        // A different project's historical event is not another departure.
        let restoredName = name + " restored"
        let restoredCompanion = ChatRegistry.storageKey(for: restoredName, secondary: true)
        XCTAssertTrue(ChatTabStore.moveRoot(from: restoredName, to: restoredCompanion, before: nil))
        let restoredProject = CommandemProject(name: restoredName, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let restoredState = ProjectViewState(project: restoredName)
        restoredState.tab = .chat
        defer {
            ChatRegistry.shared.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: restoredName, tab: 1))
            defaults.removeObject(forKey: "commandem.tab.\(restoredName)")
        }
        host.rootView = ProjectDetailView(project: restoredProject, model: model,
            chat: CommandemChat(), state: restoredState, chatRegistry: ChatRegistry.shared,
            previewLocalCommentCount: 0).frame(width: 900, height: 700)
        try await Task.sleep(for: .milliseconds(250))
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(restoredState.tab, .chat, "switching projects must not replay an old departure")
    }


    func testVacatedSingleTabPaneGetsAFreshFirstConversationNotTheRootNamespace() {
        // A has only tab 0.
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))

        let a = ChatTabStore.state(for: "A")
        XCTAssertFalse(a.ids.isEmpty, "a pane always keeps at least one tab")
        XCTAssertFalse(a.ids.contains(0))
        XCTAssertEqual(a.rootMoved, true)

        guard let freshID = a.ids.first else { return XCTFail("no fresh tab") }
        let freshNS = ChatTabStore.resolvedNamespace(forLocalID: freshID, inPane: "A")
        XCTAssertNotEqual(freshNS, "A",
                          "the fresh first tab must NOT inherit the moved root namespace")
        XCTAssertEqual(freshNS, "A\u{1}tab:\(freshID)")
        XCTAssertEqual(a.selected, freshID)
    }

    // MARK: the strongest behavioral RED -- normalized never resurrects a moved root

    func testNormalizedNeverResurrectsAMovedRootTab() {
        // A rootMoved pane decoded with ids=[1] must stay [1], not become [0,1]
        // (which would collide with the moved conversation).
        let moved = ChatTabState(ids: [1], selected: 1, next: 2, rootMoved: true)
        XCTAssertEqual(moved.normalized.ids, [1])
        XCTAssertFalse(moved.normalized.ids.contains(0))

        // A NORMAL pane still gets tab 0 restored -- unchanged behavior.
        let normal = ChatTabState(ids: [1], selected: 1, next: 2)
        XCTAssertEqual(normal.normalized.ids, [0, 1])
    }

    func testNormalizedSynthesizesAFreshTabForACorruptEmptyRootMovedPane() {
        let corrupt = ChatTabState(ids: [], selected: 0, next: 5, rootMoved: true)
        let fixed = corrupt.normalized
        XCTAssertEqual(fixed.ids.count, 1)
        XCTAssertFalse(fixed.ids.contains(0))
        XCTAssertEqual(fixed.selected, fixed.ids.first)
    }

    // MARK: persistence -- the moved root survives a simulated app restart

    func testMovedRootSurvivesASimulatedReload() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))
        ChatTabStore.reloadForTesting()

        XCTAssertEqual(ChatRegistry.basePaneKey("A"), "B", "ownership rebuilds from externalRefs")
        let b = ChatTabStore.state(for: "B")
        guard let movedID = b.ids.last else { return XCTFail("no moved tab after reload") }
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: movedID, inPane: "B"), "A")

        let a = ChatTabStore.state(for: "A")
        XCTAssertEqual(a.rootMoved, true)
        XCTAssertFalse(a.ids.contains(0), "a reload must not resurrect the moved root tab")
    }

    // MARK: a vacated pane is never emptied

    func testRootMovedPaneNeverClosesToEmpty() {
        let single = ChatTabState(ids: [1], selected: 1, next: 2, rootMoved: true)
        XCTAssertEqual(single.closing(1), single, "the last tab of a vacated pane cannot be closed")

        let two = ChatTabState(ids: [1, 2], selected: 1, next: 3, rootMoved: true)
        let closed = two.closing(1)
        XCTAssertEqual(closed.ids, [2], "a non-last tab of a vacated pane still closes")
    }

    // MARK: the negative control -- a refused root move changes nothing

    func testRefusedRootMoveLeavesEveryNamespaceByteIdentical() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        ChatTabStore.addTab(to: "B")   // B: [0, 1]

        let persistedBefore = defaults.string(forKey: ChatTabStore.defaultsKey)
        let namespacesBefore = [
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "B"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "B"),
        ]
        let ownersBefore = [ChatRegistry.basePaneKey("A"), ChatRegistry.basePaneKey("B")]

        // A same-pane root "move" is refused.
        XCTAssertFalse(ChatTabStore.moveRoot(from: "A", to: "A", before: nil))

        XCTAssertEqual(defaults.string(forKey: ChatTabStore.defaultsKey),
                       persistedBefore, "a refused move writes nothing")
        let namespacesAfter = [
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "B"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "B"),
        ]
        XCTAssertEqual(namespacesAfter, namespacesBefore, "every namespace is byte-identical")
        XCTAssertEqual([ChatRegistry.basePaneKey("A"), ChatRegistry.basePaneKey("B")], ownersBefore)
    }

    func testMoveRootOnAnAlreadyVacatedPaneIsRefused() {
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))  // A now has no id 0
        XCTAssertFalse(ChatTabStore.moveRoot(from: "A", to: "B", before: nil),
                       "a pane whose root already left has no id 0 to move")
    }

    // MARK: re-moving an already-moved root uses the plain move path

    func testAMovedRootTabCanBeMovedAgainWithThePlainMovePath() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1]
        XCTAssertTrue(ChatTabStore.moveRoot(from: "A", to: "B", before: nil))

        let b = ChatTabStore.state(for: "B")
        guard let movedID = b.ids.last else { return XCTFail("no moved tab") }
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: movedID, inPane: "B"), "A")

        // Move the conversation BACK with the ordinary move (sourceID != 0).
        XCTAssertTrue(ChatTabStore.move(movedID, from: "B", to: "A", before: nil))
        let a = ChatTabStore.state(for: "A")
        guard let backID = a.ids.last else { return XCTFail("no tab back in A") }
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: backID, inPane: "A"), "A",
                       "the root namespace travels again with no special casing")
        XCTAssertEqual(ChatRegistry.basePaneKey("A"), "A", "root namespace owned by A again")
    }

    // MARK: the UI-facing gate stays closed

    func testPlainMoveStillRefusesTabZero() {
        ChatTabStore.addTab(to: "A")
        XCTAssertFalse(ChatTabStore.move(0, from: "A", to: "B", before: nil),
                       "the drag-UI path never moves the original first tab")
    }

    // MARK: decode and encode compatibility

    func testOldJSONWithoutRootMovedDecodesAsANormalPane() {
        let json = #"{"A":{"ids":[0,1],"selected":0,"next":2}}"#
        defaults.set(json, forKey: ChatTabStore.defaultsKey)
        ChatTabStore.reloadForTesting()

        let a = ChatTabStore.state(for: "A")
        XCTAssertNil(a.rootMoved)
        XCTAssertEqual(a.ids, [0, 1])
    }

    func testANeverMovedPaneDoesNotGrowARootMovedKey() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1], never moved
        let raw = defaults.string(forKey: ChatTabStore.defaultsKey) ?? ""
        XCTAssertFalse(raw.contains("rootMoved"),
                       "the persisted shape stays byte-compatible for the common case")
    }
}
