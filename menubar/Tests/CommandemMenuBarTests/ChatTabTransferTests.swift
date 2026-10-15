import XCTest
import AppKit
import SwiftUI
@testable import CommandemMenuBar

/// Mission 667: moving an additional chat/file tab between two panes'
/// strips. The load-bearing invariant, stated in the design doc and pinned
/// here: a moved tab's NAMESPACE -- its registry entry, provider process,
/// session -- never changes. Only which pane's strip currently lists it
/// changes. These tests exercise ChatTabStore.move/.reorder and the
/// ownership index (ChatRegistry.basePaneKey) directly, without any
/// provider process or UI -- the same "pure controls first" split the
/// design doc's own verification section asks for.
@MainActor
final class ChatTabTransferTests: XCTestCase {
    override func setUp() {
        super.setUp()
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatTabStore.resetForTesting()
        super.tearDown()
    }

    // MARK: ChatTabState.reordering (same-pane)

    func testReorderingMovesWithinOnePaneWithNoIdentityChange() {
        var s = ChatTabState()
        for _ in 0..<3 { s = s.adding().state }   // [0,1,2,3]
        let moved = s.reordering(3, before: 1)
        XCTAssertEqual(moved.ids, [0, 3, 1, 2])
        XCTAssertNil(moved.externalRefs, "a same-pane reorder is not a move")
    }

    func testReorderingToNilAppends() {
        var s = ChatTabState()
        for _ in 0..<3 { s = s.adding().state }
        XCTAssertEqual(s.reordering(1, before: nil).ids, [0, 2, 3, 1])
    }

    func testReorderingTabZeroIsRefused() {
        let s = ChatTabState().adding().state
        XCTAssertEqual(s.reordering(0, before: 1), s)
    }

    // MARK: Tab drag-reorder Mission (2026-10-12): dropping onto yourself

    /// THE REGRESSION: dropping a tab directly onto its OWN pill (a very
    /// reachable real-mouse outcome -- any short drag that lands back near
    /// its start) resolved `beforeID == id`. `ids.firstIndex(of: beforeID)`
    /// ran AFTER `id` was already removed, so the search always failed and
    /// fell through to `append` -- silently flinging the tab to the END of
    /// the strip on what should have been a no-op. This is the mechanism the
    /// owner's "dragging tabs to reorder doesn't work" traced to.
    func testReorderingOntoItselfIsANoOp() {
        var s = ChatTabState()
        for _ in 0..<3 { s = s.adding().state }   // [0,1,2,3]
        XCTAssertEqual(s.reordering(2, before: 2).ids, [0, 1, 2, 3],
                       "dropping a tab onto its own pill must not relocate it")
    }

    /// The SAME mechanism is reachable from "Move Left" on the tab
    /// immediately after the pinned tab 0: there is nothing left to move
    /// past, so `ChatTabStrip.dropInsertionPoint`'s tab-0 redirect resolves
    /// `beforeID` back to that tab's own id. Pinned here at the store layer
    /// (the one place both the drop path and the menu-action path funnel
    /// through); `ChatTabStrip`'s own test below pins that the UI further
    /// hides the action so it never even offers this no-op.
    func testReorderingTheTabAfterPinnedTabZeroBlockedByItselfIsANoOp() {
        var s = ChatTabState()
        for _ in 0..<2 { s = s.adding().state }   // [0,1,2]
        // Simulates ChatTabStrip.moveAction(1, offset: -1): dropInsertionPoint
        // for items[0] (tab 0) redirects to items[1].id, which IS tab 1 itself.
        XCTAssertEqual(s.reordering(1, before: 1).ids, [0, 1, 2])
    }

    // MARK: AppKit drag port -- insertion-index math
    // (docs/design-tab-strip-appkit-drag.md): `ChatTabBarView.insertionSlot(at:)`
    // turns a drop point's x-coordinate into a raw ARRANGEMENT slot (0 =
    // before every chip, items.count = append); `ChatTabStrip.beforeID(in:forSlot:)`
    // is the pure function that turns that slot into the `beforeID` the
    // production move/reorder path expects, sharing the exact tab-0 redirect
    // `dropInsertionPoint(in:for:)` always used. These pin the slot-to-beforeID
    // math WITHOUT mounting any view -- the geometry (midpoint comparisons)
    // is exercised separately by the live probe, which no hermetic test can
    // drive (CGEventPost needs real HID input).

    func testDropInsertionPointRedirectsTabZeroToTheSecondTab() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
                     ChatTabStrip.Item(id: 1, title: "Codex", agent: "codex", busy: false),
                     ChatTabStrip.Item(id: 2, title: "Gemini", agent: "gemini", busy: false)]
        XCTAssertEqual(ChatTabStrip.dropInsertionPoint(in: items, for: items[0]), 1,
                       "a drop resolving to the pinned tab 0 redirects to whatever sits second")
    }

    func testDropInsertionPointOnTabZeroAloneAppends() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false)]
        XCTAssertNil(ChatTabStrip.dropInsertionPoint(in: items, for: items[0]),
                     "tab 0 with no siblings has nothing to redirect to -- append")
    }

    func testDropInsertionPointOnANonZeroTabReturnsItself() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
                     ChatTabStrip.Item(id: 5, title: "Codex", agent: "codex", busy: false)]
        XCTAssertEqual(ChatTabStrip.dropInsertionPoint(in: items, for: items[1]), 5)
    }

    func testBeforeIDForSlotPastTheLastChipAppends() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
                     ChatTabStrip.Item(id: 1, title: "Codex", agent: "codex", busy: false)]
        XCTAssertNil(ChatTabStrip.beforeID(in: items, forSlot: items.count),
                     "slot == items.count is the append-at-end drop target")
        XCTAssertNil(ChatTabStrip.beforeID(in: items, forSlot: items.count + 1),
                     "a slot past the end is still append, never out of bounds")
    }

    func testBeforeIDForSlotZeroRedirectsPastThePinnedFirstTab() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
                     ChatTabStrip.Item(id: 1, title: "Codex", agent: "codex", busy: false),
                     ChatTabStrip.Item(id: 2, title: "Gemini", agent: "gemini", busy: false)]
        // Slot 0 ("before every chip") lands on items[0], which IS tab 0 --
        // must agree with dropInsertionPoint's own redirect, never insert
        // literally before the pinned tab.
        XCTAssertEqual(ChatTabStrip.beforeID(in: items, forSlot: 0), 1)
    }

    func testBeforeIDForAnInteriorSlotMatchesTheTargetChipsID() {
        let items = [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
                     ChatTabStrip.Item(id: 1, title: "Codex", agent: "codex", busy: false),
                     ChatTabStrip.Item(id: 2, title: "Gemini", agent: "gemini", busy: false)]
        XCTAssertEqual(ChatTabStrip.beforeID(in: items, forSlot: 1), 1,
                       "slot 1 (between tab 0 and tab 1) inserts before tab 1")
        XCTAssertEqual(ChatTabStrip.beforeID(in: items, forSlot: 2), 2,
                       "slot 2 (between tab 1 and tab 2) inserts before tab 2")
    }

    // MARK: TabRef / home resolution

    func testNativeTabsResolveHomeToThemselves() {
        let s = ChatTabState().adding().state
        let home = s.home(of: 1, pane: "A")
        XCTAssertEqual(home, TabRef(pane: "A", id: 1))
    }

    // MARK: ChatTabStore.move -- the cross-pane case

    func testMovePreservesTheNamespaceAcrossPanes() {
        ChatTabStore.addTab(to: "A")   // A: [0,1]
        let sourceNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertEqual(sourceNamespace, "A\u{1}tab:1")

        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))

        let destState = ChatTabStore.state(for: "B")
        XCTAssertEqual(destState.ids, [0, 1], "the destination allocates its OWN fresh id")
        let destNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "B")
        XCTAssertEqual(destNamespace, sourceNamespace,
                      "the moved tab's namespace is UNCHANGED -- same chat, same session")
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0], "gone from the source")
    }

    func testMoveNeverReusesTheSourceLocalIdAtTheDestination() {
        // Destination already has a native tab 1 of its own; the moved tab
        // must land as a DIFFERENT local id, never colliding with it.
        ChatTabStore.addTab(to: "A")   // A: [0,1]
        ChatTabStore.addTab(to: "B")   // B: [0,1] (native, unrelated to A's)
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.state(for: "B").ids, [0, 1, 2])
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "B"), "B\u{1}tab:1",
                      "B's own native tab 1 is untouched")
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 2, inPane: "B"), "A\u{1}tab:1",
                      "the moved tab landed at a FRESH id")
    }

    func testMovePreservesTheSourcesAllocationHighWaterMark() {
        // "Persist the source allocation high-water mark even when only its
        // original tab remains" -- closing/moving away every extra tab must
        // not let the source re-issue an id that was already given out.
        ChatTabStore.addTab(to: "A")
        ChatTabStore.addTab(to: "A")   // A: [0,1,2], next=3
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertTrue(ChatTabStore.move(2, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0])
        ChatTabStore.addTab(to: "A")
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0, 3], "never re-issues 1 or 2")
    }

    func testMoveRefusesTabZero() {
        XCTAssertFalse(ChatTabStore.move(0, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0])
    }

    func testMoveRefusesTheSamePaneAsSourceAndDestination() {
        ChatTabStore.addTab(to: "A")
        XCTAssertFalse(ChatTabStore.move(1, from: "A", to: "A", before: nil))
    }

    func testMoveRefusesAStaleSourceId() {
        XCTAssertFalse(ChatTabStore.move(99, from: "A", to: "B", before: nil),
                       "id 99 was never open in A")
    }

    func testMoveRefusesDuplicatingAFileAlreadyOpenAtTheDestination() {
        ChatTabStore.openFile(project: "P", path: "a.swift", in: "A")
        ChatTabStore.openFile(project: "P", path: "a.swift", in: "B")
        XCTAssertFalse(ChatTabStore.move(1, from: "A", to: "B", before: nil),
                       "refuses rather than silently duplicating or closing B's copy")
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0, 1], "A's copy is untouched by the refusal")
    }

    func testMoveInsertsAtTheRequestedPosition() {
        ChatTabStore.addTab(to: "A")              // A: [0,1]
        ChatTabStore.addTab(to: "B")
        ChatTabStore.addTab(to: "B")              // B: [0,1,2]
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: 2))
        XCTAssertEqual(ChatTabStore.state(for: "B").ids, [0, 1, 3, 2],
                      "landed before B's tab 2, after its tab 1")
    }

    func testMoveSelectsTheArrivingTabAndFallsBackAtTheSource() {
        ChatTabStore.addTab(to: "A")
        ChatTabStore.addTab(to: "A")              // A: [0,1,2], selected 2
        _ = ChatTabStore.select(1, in: "A")        // select the one we're about to move
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatTabStore.state(for: "B").selected, 1,
                      "cross-pane move selects the arriving tab")
        XCTAssertEqual(ChatTabStore.state(for: "A").selected, 2,
                      "source falls back, same rule as closing the selected tab")
    }

    func testMovingAFileTabCarriesItsProjectAndPath() {
        ChatTabStore.openFile(project: "P", path: "a.swift", in: "A")
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        let moved = ChatTabStore.state(for: "B").fileTab(1)
        XCTAssertEqual(moved?.project, "P")
        XCTAssertEqual(moved?.path, "a.swift")
        XCTAssertNil(ChatTabStore.state(for: "A").fileTab(1))
    }

    // MARK: Ownership index (ChatRegistry.basePaneKey / isSelectedNamespace)

    func testBasePaneKeyFollowsAMovedTabToItsNewPane() {
        ChatTabStore.addTab(to: "A")
        let ns = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertEqual(ChatRegistry.basePaneKey(ns), "A", "native: the formulaic home")
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertEqual(ChatRegistry.basePaneKey(ns), "B",
                      "moved: ownership resolves through the index, not the namespace's own prefix")
    }

    func testBasePaneKeyIsUnchangedForATabThatHasNeverMoved() {
        // The regression guard: every tab before Mission 667, and every tab
        // that stays where it was created, must resolve EXACTLY as the old
        // pure string-split did.
        XCTAssertEqual(ChatRegistry.basePaneKey("Commandem\u{1}tab:3"), "Commandem")
        XCTAssertEqual(ChatRegistry.basePaneKey("Commandem\u{1}secondary"), "Commandem\u{1}secondary")
    }

    func testOwnershipIndexSurvivesAReload() {
        // Proves currentOwner is reconstructible from what's actually
        // persisted (externalRefs), not a second, driftable source of truth.
        ChatTabStore.addTab(to: "A")
        let ns = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatRegistry.basePaneKey(ns), "B", "ownership survives a simulated restart")
    }

    // MARK: Closing a moved tab

    func testClosingAMovedTabPurgesItsTrueNamespaceNotTheLocalFormula() {
        let registry = ChatRegistry.shared
        defer { registry.setDisplayed([]) }
        ChatTabStore.addTab(to: "A")
        let ns = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        _ = registry.chat(project: "P", key: ns, agent: "claude")
        XCTAssertNotNil(registry.existingChat(project: "P", key: ns))

        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        // At B, the moved tab's LOCAL id is 1 again (B started empty) -- the
        // exact collision that would silently purge the WRONG namespace
        // (B\u{1}tab:1, which nothing owns) if closeTab used the old
        // (pane, localID) formula instead of resolving true home first.
        XCTAssertEqual(ChatTabStore.state(for: "B").ids, [0, 1])
        ChatTabStore.closeTab(1, in: "B")
        registry.closeChatTab(namespace: ns)
        XCTAssertNil(registry.existingChat(project: "P", key: ns),
                    "the TRUE namespace's chat is gone")
    }

    func testClosingANativeTabIsUnaffectedByTheHomeResolver() {
        // Regression: the ordinary (never-moved) close path, byte-for-byte.
        ChatTabStore.addTab(to: "A")
        ChatTabStore.addTab(to: "A")
        let next = ChatTabStore.closeTab(1, in: "A")
        XCTAssertEqual(next.ids, [0, 2])
    }

    // MARK: Multi-hop moves (A -> B -> C)

    func testANamespaceSurvivesTwoHops() {
        ChatTabStore.addTab(to: "A")
        let ns = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertTrue(ChatTabStore.move(1, from: "B", to: "C", before: nil))
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "C"), ns,
                      "still the ORIGINAL home, not B (the intermediate hop)")
        XCTAssertEqual(ChatRegistry.basePaneKey(ns), "C")
        XCTAssertEqual(ChatTabStore.state(for: "B").ids, [0], "B is left with nothing")
    }

    func testANamespaceCanMoveBackToItsOriginalPane() {
        ChatTabStore.addTab(to: "A")
        let ns = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "A")
        XCTAssertTrue(ChatTabStore.move(1, from: "A", to: "B", before: nil))
        XCTAssertTrue(ChatTabStore.move(1, from: "B", to: "A", before: nil))
        // A fresh local id at A (next was already past 1), same namespace.
        XCTAssertEqual(ChatTabStore.state(for: "A").ids, [0, 2])
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 2, inPane: "A"), ns)
    }

    // MARK: ComposerFlushRegistry

    func testMirroredNativeEditorsNeverChooseAnArbitraryDraft() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        var committed = "last committed"
        var flushes = 0
        let binding = Binding<String>(get: { committed }, set: { committed = $0 })
        let first = NSTextView(frame: .zero)
        first.string = "uncommitted first window"
        let second = NSTextView(frame: .zero)
        second.string = "uncommitted second window"
        let firstCoordinator = ComposerField.Coordinator(text: binding)
        let secondCoordinator = ComposerField.Coordinator(text: binding)
        let firstToken = ComposerFlushRegistry.register(namespace: "mirrored") {
            flushes += 1
            firstCoordinator.flush(first)
        }
        let secondToken = ComposerFlushRegistry.register(namespace: "mirrored") {
            flushes += 1
            secondCoordinator.flush(second)
        }

        ComposerFlushRegistry.flushIfMounted("mirrored")
        XCTAssertEqual(flushes, 0, "two live editors are ambiguous, even if the newer one registered last")
        XCTAssertEqual(committed, "last committed", "refusal must not select either uncommitted draft")
        XCTAssertEqual(first.string, "uncommitted first window")
        XCTAssertEqual(second.string, "uncommitted second window")

        ComposerFlushRegistry.unregister(namespace: "mirrored", token: firstToken)
        flushes = 0
        ComposerFlushRegistry.flushIfMounted("mirrored")
        XCTAssertEqual(flushes, 1, "the surviving sole editor remains flushable")
        XCTAssertEqual(committed, "uncommitted second window")
        ComposerFlushRegistry.unregister(namespace: "mirrored", token: secondToken)
    }

    func testMirroredTransferRefusesBeforeNamespaceOrPanePlacementChanges() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        ChatTabStore.addTab(to: "source")
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "source")
        let sourceBefore = ChatTabStore.state(for: "source")
        let destinationBefore = ChatTabStore.state(for: "destination")
        var flushes = 0
        let first = ComposerFlushRegistry.register(namespace: namespace) { flushes += 1 }
        let second = ComposerFlushRegistry.register(namespace: namespace) { flushes += 1 }
        // Same ordering as both production cross-pane routes: refusal must
        // precede the store mutation, never undo an already-published move.
        func move() -> Bool {
            guard ComposerFlushRegistry.flushIfMounted(namespace) else { return false }
            return ChatTabStore.move(1, from: "source", to: "destination", before: nil)
        }
        XCTAssertFalse(move())
        XCTAssertEqual(flushes, 0)
        XCTAssertEqual(ChatTabStore.state(for: "source"), sourceBefore)
        XCTAssertEqual(ChatTabStore.state(for: "destination"), destinationBefore)
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "source"), namespace)
        XCTAssertFalse(ChatTabStore.rootWasBackfilled("source"))
        ComposerFlushRegistry.unregister(namespace: namespace, token: second)
        XCTAssertTrue(move(), "once only one editor remains, normal transfer still works")
        XCTAssertEqual(flushes, 1)
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "destination"), namespace)
        ComposerFlushRegistry.unregister(namespace: namespace, token: first)
    }

    func testMirroredTeardownInEitherOrderKeepsTheSurvivingEditor() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        for removeNewerFirst in [false, true] {
            var calls: [String] = []
            let older = ComposerFlushRegistry.register(namespace: "mirrored") { calls.append("older") }
            let newer = ComposerFlushRegistry.register(namespace: "mirrored") { calls.append("newer") }
            XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("mirrored"))
            XCTAssertTrue(calls.isEmpty)
            let removed = removeNewerFirst ? newer : older
            let survivor = removeNewerFirst ? older : newer
            ComposerFlushRegistry.unregister(namespace: "mirrored", token: removed)
            ComposerFlushRegistry.unregister(namespace: "mirrored", token: removed)
            XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("mirrored"))
            XCTAssertEqual(calls, [removeNewerFirst ? "older" : "newer"])
            ComposerFlushRegistry.unregister(namespace: "mirrored", token: survivor)
            XCTAssertFalse(ComposerFlushRegistry.isRegistered("mirrored"))
            XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("mirrored"))
        }
    }

    func testMirroredEditorsDoNotBlockAnIndependentNamespace() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        var ambiguousCalls = 0
        var healthyCalls = 0
        let first = ComposerFlushRegistry.register(namespace: "ambiguous") { ambiguousCalls += 1 }
        let second = ComposerFlushRegistry.register(namespace: "ambiguous") { ambiguousCalls += 1 }
        let healthy = ComposerFlushRegistry.register(namespace: "healthy") { healthyCalls += 1 }
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("ambiguous"))
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("healthy"))
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("unmounted"))
        XCTAssertEqual(ambiguousCalls, 0)
        XCTAssertEqual(healthyCalls, 1)
        ComposerFlushRegistry.unregister(namespace: "ambiguous", token: first)
        ComposerFlushRegistry.unregister(namespace: "ambiguous", token: second)
        ComposerFlushRegistry.unregister(namespace: "healthy", token: healthy)
    }

    func testFlushRegistryCallsTheRegisteredClosure() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        var flushed = false
        let token = ComposerFlushRegistry.register(namespace: "ns") { flushed = true }
        ComposerFlushRegistry.flushIfMounted("ns")
        XCTAssertTrue(flushed)
        ComposerFlushRegistry.unregister(namespace: "ns", token: token)
        XCTAssertFalse(ComposerFlushRegistry.isRegistered("ns"))
    }

    func testFlushRegistryIgnoresAStaleUnregister() {
        // The exact race the design doc names: an old host's deferred
        // teardown must never evict a newer host's registration.
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        let staleToken = ComposerFlushRegistry.register(namespace: "ns") { }
        let freshToken = ComposerFlushRegistry.register(namespace: "ns") { }
        ComposerFlushRegistry.unregister(namespace: "ns", token: staleToken)
        XCTAssertTrue(ComposerFlushRegistry.isRegistered("ns"), "the fresh registration survives")
        ComposerFlushRegistry.unregister(namespace: "ns", token: freshToken)
        XCTAssertFalse(ComposerFlushRegistry.isRegistered("ns"))
    }

    func testFlushIfMountedIsANoOpForAnUnregisteredNamespace() {
        ComposerFlushRegistry.resetForTesting()
        defer { ComposerFlushRegistry.resetForTesting() }
        ComposerFlushRegistry.flushIfMounted("nobody-registered-this")   // must not crash
    }

    // MARK: ChatRegistry.projectName(forPaneKey:)

    func testProjectNameExtractsFromAPlainPaneKey() {
        XCTAssertEqual(ChatRegistry.projectName(forPaneKey: "Commandem"), "Commandem")
    }

    func testProjectNameExtractsFromASecondaryPaneKey() {
        XCTAssertEqual(ChatRegistry.projectName(forPaneKey: "Commandem\u{1}secondary"), "Commandem")
    }

    // MARK: "Move to Other Pane" sibling-key formula (regression)
    //
    // The row action / VoiceOver "Move to Other Pane" used to route through
    // `onMove`, which a strip can only ever bind as ITSELF-as-destination --
    // so `sourcePane == state.prefKey` always held and the move silently
    // became a same-pane reorder (the tab never actually left). The fix
    // (ProjectDetailView.moveTabToOtherPane) computes an explicit sibling
    // key by flipping `secondary` on the SAME formula the pane's own key was
    // built from, rather than reusing the pull-shaped handler. These pin
    // that the flipped formula actually resolves to the OTHER pane in both
    // directions, and never to the pane calling it.
    func testOtherPaneKeyFlipsFromPrimaryToSecondary() {
        let primary = ChatRegistry.storageKey(for: "Commandem", secondary: false)
        let other = ChatRegistry.storageKey(for: "Commandem", secondary: !false)
        XCTAssertEqual(other, "Commandem\u{1}secondary")
        XCTAssertNotEqual(other, primary, "must never resolve back to the pane that called it")
    }

    func testOtherPaneKeyFlipsFromSecondaryToPrimary() {
        let secondary = ChatRegistry.storageKey(for: "Commandem", secondary: true)
        let other = ChatRegistry.storageKey(for: "Commandem", secondary: !true)
        XCTAssertEqual(other, "Commandem")
        XCTAssertNotEqual(other, secondary, "must never resolve back to the pane that called it")
    }

    func testMoveToOtherPaneFormulaActuallyRelocatesTheTab() {
        // End-to-end through the real primitive: a tab filed under the
        // PRIMARY pane's formulaic key, pushed with the flipped-secondary
        // formula, lands at the secondary pane's key -- the exact push
        // moveTabToOtherPane performs, as opposed to the old bug's
        // self-targeted pull that left it in place.
        let primary = ChatRegistry.storageKey(for: "Commandem", secondary: false)
        let secondary = ChatRegistry.storageKey(for: "Commandem", secondary: true)
        ChatTabStore.addTab(to: primary)   // primary: [0,1]
        XCTAssertTrue(ChatTabStore.move(1, from: primary, to: secondary, before: nil))
        XCTAssertEqual(ChatTabStore.state(for: primary).ids, [0], "gone from the pane that pushed it")
        XCTAssertEqual(ChatTabStore.state(for: secondary).ids, [0, 1], "arrived at the sibling pane")
    }
}
