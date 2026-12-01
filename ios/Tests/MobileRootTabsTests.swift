import XCTest
@testable import Commandem

// The shell's tabs must be the shared layout: Needs you / Chats / Fleet /
// Bridge, in that order, with the ids and labels in contract/vocab.json.
// Owner decision 2026-12-01: Bridge is the fourth tab on iOS, Android and web.
// Until vocab.json lists bridge in app_tabs (it carries it only in
// web_extra_sections), the iOS table appends it after the vocab tabs.
final class MobileRootTabsTests: XCTestCase {
    /// app_tabs / app_tab_labels from contract/vocab.json when the shared
    /// vocabulary lane has landed; otherwise the agreed values, stubbed.
    private func sharedVocab() throws -> (tabs: [String], labels: [String: String], stubbed: Bool) {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        if var tabs = object["app_tabs"] as? [String], var labels = object["app_tab_labels"] as? [String: String] {
            if !tabs.contains("bridge") {
                tabs.append("bridge")
                labels["bridge"] = (object["web_extra_section_labels"] as? [String: String])?["bridge"] ?? "Bridge"
            }
            return (tabs, labels, false)
        }
        return (["needs_you", "chats", "fleet", "bridge"],
                ["needs_you": "Needs you", "chats": "Chats", "fleet": "Fleet", "bridge": "Bridge"], true)
    }

    func testTabIDsAndOrderMatchVocab() throws {
        let vocab = try sharedVocab()
        XCTAssertEqual(MobileRootTab.allCases.map(\.rawValue), vocab.tabs)
    }

    func testTabLabelsMatchVocab() throws {
        let vocab = try sharedVocab()
        XCTAssertEqual(MobileRootTab.allCases.map(\.label), vocab.tabs.map { vocab.labels[$0] })
    }

    func testExactlyFourTabsBridgeLast() {
        XCTAssertEqual(MobileRootTab.allCases.count, 4)
        XCTAssertEqual(MobileRootTab.allCases.last, .bridge)
        XCTAssertEqual(MobileRootTab.bridge.label, "Bridge")
    }

    func testSavedShortcutIDsStillResolve() {
        XCTAssertEqual(MobileRootTab(shortcutID: "status"), .needsYou)
        XCTAssertEqual(MobileRootTab(shortcutID: "approvals"), .needsYou)
        XCTAssertEqual(MobileRootTab(shortcutID: "chat"), .chats)
        XCTAssertEqual(MobileRootTab(shortcutID: "roadmap"), .fleet)
        XCTAssertEqual(MobileRootTab(shortcutID: "needs_you"), .needsYou)
        XCTAssertEqual(MobileRootTab(shortcutID: "bridge"), .bridge)
        XCTAssertNil(MobileRootTab(shortcutID: "nope"))
    }
}
