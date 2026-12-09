import XCTest
@testable import CommandemMenuBar

/// Every chat tab has a unique lane key outside the app. Storage keeps the
/// bare pane key for tab 0 (so no preference migrates); the outward key gains
/// `tab:0`. Mirrors Go `announce.CanonicalLaneKey`.
final class ChatLaneKeyTests: XCTestCase {
    func testPrimaryTabGetsTabZeroLaneKeyWhileStorageStaysBare() {
        XCTAssertEqual(ChatRegistry.chatTabKey(paneKey: "Commandem", tab: 0), "Commandem")
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: "Commandem"), "Commandem\u{1}tab:0")
    }

    func testTabNKeepsItsKey() {
        let key = ChatRegistry.chatTabKey(paneKey: "Commandem", tab: 23)
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: key), "Commandem\u{1}tab:23")
    }

    func testSecondaryPaneAndItsTabs() {
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: "Commandem\u{1}secondary"), "Commandem\u{1}secondary\u{1}tab:0")
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: "Commandem\u{1}secondary\u{1}tab:2"), "Commandem\u{1}secondary\u{1}tab:2")
    }

    func testPanelAndEmptyKeysAreUnchanged() {
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: "Commandem\u{1}admiral"), "Commandem\u{1}admiral")
        XCTAssertEqual(ChatRegistry.laneKey(forNamespace: ""), "")
    }

    func testNamespaceIsTheInverseAndOldBareKeysMatch() {
        for ns in ["Commandem", "Commandem\u{1}secondary", "Commandem\u{1}tab:5", "Commandem\u{1}admiral"] {
            XCTAssertEqual(ChatRegistry.namespace(forLaneKey: ChatRegistry.laneKey(forNamespace: ns)), ns)
        }
        XCTAssertTrue(ChatRegistry.sameLaneKey("Commandem", "Commandem\u{1}tab:0"))
        XCTAssertFalse(ChatRegistry.sameLaneKey("Commandem", "Commandem\u{1}tab:1"))
    }
}
