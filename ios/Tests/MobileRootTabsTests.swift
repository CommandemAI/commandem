import XCTest
@testable import Commandem

// The shell's tabs must be the shared layout: exactly Needs you / Chats /
// Fleet, in that order, with the ids and labels in contract/vocab.json. The
// iOS and Android shells are a strict matched pair.
final class MobileRootTabsTests: XCTestCase {
    /// app_tabs / app_tab_labels from contract/vocab.json when the shared
    /// vocabulary lane has landed; otherwise the agreed values, stubbed.
    private func sharedVocab() throws -> (tabs: [String], labels: [String: String], stubbed: Bool) {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        if let tabs = object["app_tabs"] as? [String], let labels = object["app_tab_labels"] as? [String: String] {
            return (tabs, labels, false)
        }
        return (["needs_you", "chats", "fleet"],
                ["needs_you": "Needs you", "chats": "Chats", "fleet": "Fleet"], true)
    }

    func testTabIDsAndOrderMatchVocab() throws {
        let vocab = try sharedVocab()
        XCTAssertEqual(MobileRootTab.allCases.map(\.rawValue), vocab.tabs)
    }

    func testTabLabelsMatchVocab() throws {
        let vocab = try sharedVocab()
        XCTAssertEqual(MobileRootTab.allCases.map(\.label), vocab.tabs.map { vocab.labels[$0] })
    }

    func testExactlyThreeTabs() {
        XCTAssertEqual(MobileRootTab.allCases.count, 3)
    }

    func testSavedShortcutIDsStillResolve() {
        XCTAssertEqual(MobileRootTab(shortcutID: "status"), .needsYou)
        XCTAssertEqual(MobileRootTab(shortcutID: "approvals"), .needsYou)
        XCTAssertEqual(MobileRootTab(shortcutID: "chat"), .chats)
        XCTAssertEqual(MobileRootTab(shortcutID: "roadmap"), .fleet)
        XCTAssertEqual(MobileRootTab(shortcutID: "needs_you"), .needsYou)
        XCTAssertNil(MobileRootTab(shortcutID: "nope"))
    }
}
