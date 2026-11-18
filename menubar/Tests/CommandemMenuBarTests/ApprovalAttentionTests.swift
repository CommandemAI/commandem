import XCTest
@testable import CommandemMenuBar

final class ApprovalAttentionTests: XCTestCase {
    private func item(_ id: String, preview: String, kind: String? = nil) -> ApprovalItem {
        ApprovalItem(id: id, project: "Demo", tool: "Bash", preview: preview, kind: kind)
    }

    func testPreviewIsSingleLineAndBounded() {
        let long = "git push origin main " + String(repeating: "x", count: 200) + "\nsecond line"
        let p = ApprovalAttention.boundedPreview(long)
        XCTAssertNotNil(p)
        XCTAssertLessThanOrEqual(p!.count, 80)
        XCTAssertFalse(p!.contains("\n"))
        XCTAssertTrue(p!.hasSuffix("\u{2026}"))
        XCTAssertNil(ApprovalAttention.boundedPreview("  \n  "))
        XCTAssertEqual(ApprovalAttention.boundedPreview("ls   -la"), "ls -la")
    }

    func testStandardChatNotificationNamesProjectToolAndPreview() {
        let c = ApprovalAttention.copy(for: item("a1", preview: "rm -rf build"), privacy: .standard)
        XCTAssertTrue(c.title.contains("Demo"))
        XCTAssertTrue(c.body.contains("Bash"))
        XCTAssertTrue(c.body.contains("rm -rf build"))
    }

    func testIncognitoAndStrictChatsNeverCarryThePreview() {
        for mode in [PrivacyMode.incognito, .strict] {
            let c = ApprovalAttention.copy(for: item("a1", preview: "rm -rf secret-dir"), privacy: mode)
            XCTAssertFalse(c.body.contains("secret-dir"), "\(mode)")
            XCTAssertTrue(c.body.contains("Bash"))
        }
    }

    func testReconnectDoesNotRepeatANotification() {
        let first = [item("a1", preview: "x"), item("a2", preview: "y")]
        var notified: Set<String> = []
        let fresh1 = approvalNotificationCandidates(notified: notified, incoming: first)
        notified.formUnion(fresh1.map(\.id))
        XCTAssertEqual(fresh1.map(\.id), ["a1", "a2"])
        let again = approvalNotificationCandidates(notified: notified, incoming: first + [item("a3", preview: "z")])
        XCTAssertEqual(again.map(\.id), ["a3"])
    }

    func testTimeoutLineParsesAndOtherTextDoesNot() {
        let line = "Waited 5 minutes for your answer. The request did not run. Ask again to start a new request."
        XCTAssertEqual(ApprovalAttention.waitedDuration(inChatLine: line), "5 minutes")
        XCTAssertNil(ApprovalAttention.waitedDuration(inChatLine: "Waited for the build."))
        XCTAssertNil(ApprovalAttention.waitedDuration(inChatLine: "All done."))
    }

    @MainActor func testLedgerDedupesBoundsAndWordsTheRow() {
        let ledger = ExpiredApprovalLedger()
        XCTAssertTrue(ledger.record(project: "Demo", waited: "5 minutes", id: "x"))
        XCTAssertFalse(ledger.record(project: "Demo", waited: "5 minutes", id: "x"))
        XCTAssertEqual(ledger.items.first?.summary, "Waited 5 minutes for your answer; not run")
        for i in 0..<40 { ledger.record(project: "P", waited: "5 minutes", id: "k\(i)") }
        XCTAssertEqual(ledger.items.count, ExpiredApprovalLedger.capacity)
        XCTAssertFalse(ledger.items.first!.summary.contains("\u{2014}"))
    }

    func testApprovalClickRoutesToTheProjectChat() {
        let route = NotificationDestination.route(destination: "approval", reference: "a1", project: "Demo")
        XCTAssertEqual(route, .approval(reference: "a1", project: "Demo"))
        XCTAssertEqual(ApprovalAttention.chatRoute(project: "Demo"), .projectTab("Demo", .chat))
        XCTAssertEqual(ApprovalAttention.chatRoute(project: ""), .none)
    }
}
