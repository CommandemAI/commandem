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
@MainActor
final class ChatTabRootTransferTests: XCTestCase {
    override func setUp() {
        super.setUp()
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatTabStore.resetForTesting()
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

        let persistedBefore = UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey)
        let namespacesBefore = [
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A"),
            ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: "B"),
            ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "B"),
        ]
        let ownersBefore = [ChatRegistry.basePaneKey("A"), ChatRegistry.basePaneKey("B")]

        // A same-pane root "move" is refused.
        XCTAssertFalse(ChatTabStore.moveRoot(from: "A", to: "A", before: nil))

        XCTAssertEqual(UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey),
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
        UserDefaults.standard.set(json, forKey: ChatTabStore.defaultsKey)
        ChatTabStore.reloadForTesting()

        let a = ChatTabStore.state(for: "A")
        XCTAssertNil(a.rootMoved)
        XCTAssertEqual(a.ids, [0, 1])
    }

    func testANeverMovedPaneDoesNotGrowARootMovedKey() {
        ChatTabStore.addTab(to: "A")   // A: [0, 1], never moved
        let raw = UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey) ?? ""
        XCTAssertFalse(raw.contains("rootMoved"),
                       "the persisted shape stays byte-compatible for the common case")
    }
}
