import XCTest
@testable import CommandemMenuBar

/// Cmd+Shift+[ / ] cycles a pane's chat-tab strip (owner request,
/// 2026-10-09), and every path that moves the strip's selection saves the
/// departing composer first (the e7006372 draft-loss guard).
@MainActor
final class ChatTabCycleTests: XCTestCase {
    func testCyclingWrapsBothWaysInDisplayOrder() {
        var s = ChatTabState()
        for _ in 0..<3 { s = s.adding().state }           // [0,1,2,3], selected 3
        XCTAssertEqual(s.cycling(by: 1).selected, 0, "next from the last tab wraps to the first")
        XCTAssertEqual(s.cycling(by: -1).selected, 2)
        let first = s.selecting(0)
        XCTAssertEqual(first.cycling(by: -1).selected, 3, "previous from the first tab wraps to the last")
        XCTAssertEqual(first.cycling(by: 1).selected, 1)
    }

    func testCyclingFollowsReorderedDisplayOrderAndIncludesFileTabs() {
        var s = ChatTabState()
        s = s.adding().state                               // 1
        s = s.openingFile(project: "P", path: "a.go").state // 2 (file)
        s = s.reordering(2, before: 1)                     // display [0,2,1]
        s = s.selecting(0)
        XCTAssertEqual(s.cycling(by: 1).selected, 2, "a file tab is a stop, in display order")
        XCTAssertEqual(s.cycling(by: 1).cycling(by: 1).selected, 1)
    }

    func testALoneTabDoesNotCycle() {
        let s = ChatTabState()
        XCTAssertEqual(s.cycling(by: 1), s)
        XCTAssertEqual(s.cycling(by: -1), s)
    }

    func testStoreCyclePersistsTheNewSelection() {
        ChatTabStore.resetForTesting()
        defer { ChatTabStore.resetForTesting() }
        let pane = "cycle-" + UUID().uuidString
        ChatTabStore.addTab(to: pane)
        ChatTabStore.addTab(to: pane)                      // [0,1,2], selected 2
        ChatTabStore.cycle(by: 1, in: pane)
        XCTAssertEqual(ChatTabStore.state(for: pane).selected, 0)
        ChatTabStore.cycle(by: -1, in: pane)
        XCTAssertEqual(ChatTabStore.state(for: pane).selected, 2)
    }

    func testSelectedChatComposerIsFlushedButAFileTabIsSkipped() {
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        defer { ChatTabStore.resetForTesting(); ComposerFlushRegistry.resetForTesting() }
        let pane = "flush-" + UUID().uuidString
        ChatTabStore.addTab(to: pane)                      // chat tab 1 selected
        var flushed: [String] = []
        let chatNS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: pane)
        let tok = ComposerFlushRegistry.register(namespace: chatNS) { flushed.append(chatNS) }
        defer { ComposerFlushRegistry.unregister(namespace: chatNS, token: tok) }

        XCTAssertTrue(ComposerFlushRegistry.flushSelectedChatTab(inPane: pane))
        XCTAssertEqual(flushed, [chatNS])

        ChatTabStore.openFile(project: "P", path: "a.go", in: pane) // file tab selected
        flushed = []
        XCTAssertTrue(ComposerFlushRegistry.flushSelectedChatTab(inPane: pane))
        XCTAssertEqual(flushed, [], "a selected file tab has no composer to save")
    }

    /// The chat file-link and sidebar/Quick Open route: opening a file tab
    /// takes the selection from the chat, so its draft must be saved first.
    func testOpeningAFileTabSavesTheDepartingChatDraft() {
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        defer { ChatTabStore.resetForTesting(); ComposerFlushRegistry.resetForTesting() }
        let project = "file-open-" + UUID().uuidString
        let pane = ChatRegistry.storageKey(for: project, secondary: false)
        var flushes = 0
        let tok = ComposerFlushRegistry.register(namespace: pane) { flushes += 1 } // tab 0 == pane
        defer { ComposerFlushRegistry.unregister(namespace: pane, token: tok) }

        FileLinkOpen.openAsChatTab(project: project, relativePath: "README.md",
                                   paneKey: pane, model: CommandemModel())

        XCTAssertEqual(flushes, 1)
        let s = ChatTabStore.state(for: pane)
        XCTAssertEqual(s.fileTab(s.selected)?.path, "README.md")
    }
}
