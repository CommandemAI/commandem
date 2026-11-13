import XCTest
@testable import CommandemMenuBar

// ISOLATION: ChatTabStore/ChatDraftPrefs keys have no injectable `defaults`
// parameter -- routed through TestPrefsOverride into a per-test isolated
// suite instead of racing other `swift test` processes on the real,
// shared UserDefaults.standard domain.
@MainActor
final class ChatTabUndoTests:XCTestCase {
    private var panes:[String]=[]
    private var suiteName: String!
    private var defaults: UserDefaults!
    private func pane() -> String { let p="undo-fixture-"+UUID().uuidString;panes.append(p);return p }
    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-tab-undo-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }
    override func tearDown() {
        for pane in panes {
            for id in 0..<20 { ChatTabStore.purgePreferences(namespace:ChatRegistry.chatTabKey(paneKey:pane,tab:id)) }
        }
        var map=(try? JSONDecoder().decode([String:ChatTabState].self,from:Data((defaults.string(forKey:ChatTabStore.defaultsKey) ?? "{}").utf8))) ?? [:]
        panes.forEach { map.removeValue(forKey:$0) }
        if let data=try? JSONEncoder().encode(map) { defaults.set(String(data:data,encoding:.utf8),forKey:ChatTabStore.defaultsKey) }
        ChatTabStore.reloadForTesting();panes=[]
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }
    func testUndoPreservesIdentityDraftOrderAndDoesNotReuseNewTabIDs() {
        let p=pane();let first=ChatTabStore.addTab(to:p).selected
        _=ChatTabStore.addTab(to:p)
        let namespace=ChatTabStore.resolvedNamespace(forLocalID:first,inPane:p)
        ChatDraftPrefs.setDraft("unsent fixture",for:namespace)
        _=ChatTabStore.closeTab(first,in:p)
        XCTAssertEqual(ChatDraftPrefs.draft(for:namespace),"")
        let newest=ChatTabStore.addTab(to:p).selected
        let restored=ChatTabStore.undoClose(in:p)
        XCTAssertEqual(restored?.selected,first)
        XCTAssertEqual(restored?.ids,[0,first,2,newest])
        XCTAssertEqual(ChatDraftPrefs.draft(for:namespace),"unsent fixture")
        XCTAssertGreaterThan(ChatTabStore.addTab(to:p).selected,newest)
        XCTAssertNil(ChatTabStore.undoClose(in:p))
    }
    func testMovedChatUndoKeepsTrueNamespaceAndFileUndoKeepsDescriptor() {
        let source=pane(),dest=pane()
        let id=ChatTabStore.addTab(to:source).selected
        let ns=ChatTabStore.resolvedNamespace(forLocalID:id,inPane:source)
        ChatDraftPrefs.setDraft("moved fixture",for:ns)
        XCTAssertTrue(ChatTabStore.move(id,from:source,to:dest,before:nil))
        let local=ChatTabStore.state(for:dest).selected
        _=ChatTabStore.closeTab(local,in:dest)
        XCTAssertNotNil(ChatTabStore.undoClose(in:dest))
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID:local,inPane:dest),ns)
        XCTAssertEqual(ChatDraftPrefs.draft(for:ns),"moved fixture")
        let file=ChatTabStore.openFile(project:source,path:"fixture.txt",in:source).selected
        _=ChatTabStore.closeTab(file,in:source)
        XCTAssertEqual(ChatTabStore.undoClose(in:source)?.fileTab(file),ChatFileTab(id:file,project:source,path:"fixture.txt"))
    }
    func testEmptyForeignExpiredAndChangedPreferencesRefuseWithoutFreshSubstitute() {
        let p=pane(),foreign=pane()
        XCTAssertNil(ChatTabStore.undoClose(in:p))
        let id=ChatTabStore.addTab(to:p).selected
        let ns=ChatTabStore.resolvedNamespace(forLocalID:id,inPane:p)
        ChatDraftPrefs.setDraft("before",for:ns);_=ChatTabStore.closeTab(id,in:p)
        XCTAssertNil(ChatTabStore.undoClose(in:foreign))
        ChatDraftPrefs.setDraft("changed after close",for:ns)
        let before=ChatTabStore.state(for:p)
        XCTAssertFalse(ChatTabStore.canUndoClose(in:p));XCTAssertNil(ChatTabStore.undoClose(in:p))
        XCTAssertEqual(ChatTabStore.state(for:p),before)
        XCTAssertFalse(ChatTabStore.canUndoClose(in:p,now:Date().addingTimeInterval(1801)))
        ChatTabStore.purgePreferences(namespace:ns)
        XCTAssertNil(ChatTabStore.undoClose(in:p))
    }
    func testTenEntryBound() {
        let p=pane()
        for _ in 0..<12 { let id=ChatTabStore.addTab(to:p).selected;_=ChatTabStore.closeTab(id,in:p) }
        var restored=0
        while ChatTabStore.undoClose(in:p) != nil { restored += 1 }
        XCTAssertEqual(restored,10)
    }
    func testOversizedRetentionNeverBlocksTheCloseButLeavesNoUndoEntry() {
        let p=pane()
        let id=ChatTabStore.addTab(to:p).selected, before=ChatTabStore.state(for:p)
        ChatDraftPrefs.setDraft(String(repeating:"x",count:600000),for:ChatTabStore.resolvedNamespace(forLocalID:id,inPane:p))
        let after=ChatTabStore.closeTab(id,in:p)
        XCTAssertNotEqual(after,before)
        XCTAssertFalse(after.ids.contains(id))
        XCTAssertNil(ChatTabStore.undoClose(in:p))
    }
}
