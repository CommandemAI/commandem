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

    // MARK: persistence

    private func tempFile() -> URL {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-expired-\(UUID().uuidString)")
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return dir.appendingPathComponent("expired-approvals.json")
    }

    @MainActor func testExpiredRowsSurviveRelaunchWithPreviewAndTabKey() throws {
        let url = tempFile()
        let first = ExpiredApprovalLedger(fileURL: url)
        first.record(project: "Demo", waited: "5 minutes", id: "c1",
                     preferenceKey: "Demo\u{1}tab:2", preview: "rm -rf build")
        let second = ExpiredApprovalLedger(fileURL: url)
        let row = try XCTUnwrap(second.items.first)
        XCTAssertEqual(row.id, "c1")
        XCTAssertEqual(row.preferenceKey, "Demo\u{1}tab:2")
        XCTAssertEqual(row.summary, "Waited 5 minutes for your answer; not run: rm -rf build")
        second.dismiss("c1")
        XCTAssertTrue(ExpiredApprovalLedger(fileURL: url).items.isEmpty)
    }

    @MainActor func testStoreIsBoundedByCountAndBytesOldestFirst() throws {
        let url = tempFile()
        let ledger = ExpiredApprovalLedger(fileURL: url)
        for i in 0..<60 { ledger.record(project: "P", waited: "5 minutes", id: "k\(i)", preview: "cmd \(i)") }
        XCTAssertEqual(ledger.items.count, ExpiredApprovalLedger.capacity)
        XCTAssertEqual(ledger.items.first?.id, "k59")
        XCTAssertEqual(ledger.items.last?.id, "k40")
        let big = ExpiredApprovalLedger(fileURL: tempFile())
        let wide = String(repeating: "x", count: 4000)
        for i in 0..<10 { big.record(project: wide, waited: "5 minutes", id: "b\(i)") }
        let size = try XCTUnwrap(try? Data(contentsOf: big.fileURL!).count)
        XCTAssertLessThanOrEqual(size, ExpiredApprovalLedger.maxBytes)
        XCTAssertEqual(big.items.first?.id, "b9")
        XCTAssertEqual(ExpiredApprovalLedger(fileURL: url).items.count, ExpiredApprovalLedger.capacity)
    }

    @MainActor func testDedupByConfirmIDHoldsAcrossRelaunch() {
        let url = tempFile()
        let a = ExpiredApprovalLedger(fileURL: url)
        XCTAssertTrue(a.record(project: "Demo", waited: "5 minutes", id: "c9", preview: "ls"))
        let b = ExpiredApprovalLedger(fileURL: url)
        XCTAssertFalse(b.record(project: "Demo", waited: "5 minutes", id: "c9", preview: "ls"))
        XCTAssertEqual(b.items.count, 1)
    }

    @MainActor func testCorruptFileIsQuarantinedNotOverwritten() throws {
        let url = tempFile()
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data("not json".utf8).write(to: url)
        let ledger = ExpiredApprovalLedger(fileURL: url)
        XCTAssertTrue(ledger.items.isEmpty)
        XCTAssertTrue(FileManager.default.fileExists(atPath: url.appendingPathExtension("corrupt").path))
    }

    func testIncognitoAndStrictRowsCarryNoPreview() {
        XCTAssertEqual(ApprovalAttention.expiredPreview("git status", privacy: .standard), "git status")
        XCTAssertNil(ApprovalAttention.expiredPreview("git status", privacy: .incognito))
        XCTAssertNil(ApprovalAttention.expiredPreview("git status", privacy: .strict))
        XCTAssertNil(ApprovalAttention.expiredPreview(nil, privacy: .standard))
        XCTAssertEqual(ApprovalAttention.expiredPreview(String(repeating: "a", count: 200), privacy: .standard)?.count, 80)
    }

    // MARK: routing

    func testRoutingPicksTheExactTabAndFallsBackWhenGone() {
        let tabs: [(id: Int, namespace: String)] = [(0, "Demo"), (1, "Demo\u{1}tab:1"), (3, "Demo\u{1}tab:3")]
        XCTAssertEqual(ChatTabRouting.localTabID(preferenceKey: "Demo\u{1}tab:3", namespaces: tabs), 3)
        XCTAssertEqual(ChatTabRouting.localTabID(preferenceKey: "Demo", namespaces: tabs), 0)
        XCTAssertNil(ChatTabRouting.localTabID(preferenceKey: "Demo\u{1}tab:2", namespaces: tabs))
        XCTAssertNil(ChatTabRouting.localTabID(preferenceKey: "", namespaces: tabs))
        XCTAssertNil(ChatTabRouting.localTabID(preferenceKey: nil, namespaces: tabs))
    }

    @MainActor func testAnotherProjectsKeyIsIgnoredAndOpenSelectsOnlyInsideTheProject() {
        let suite = ScratchDefaults(suiteName: "commandem-expired-route-\(UUID().uuidString)")
        TestPrefsOverride.active = suite
        ChatTabStore.resetForTesting()
        defer { TestPrefsOverride.active = nil }
        let mine = "route-fixture-mine-" + UUID().uuidString
        let other = "route-fixture-other-" + UUID().uuidString
        ChatTabStore.addTab(to: mine)
        ChatTabStore.addTab(to: other)
        func spaces(_ pane: String) -> [(id: Int, namespace: String)] {
            ChatTabStore.state(for: pane).ids.map {
                (id: $0, namespace: ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane))
            }
        }
        let theirs = ChatRegistry.chatTabKey(paneKey: other, tab: 1)
        XCTAssertNil(ChatTabRouting.localTabID(preferenceKey: theirs, namespaces: spaces(mine)))
        let mineKey = ChatRegistry.chatTabKey(paneKey: mine, tab: 1)
        XCTAssertEqual(ChatTabRouting.localTabID(preferenceKey: mineKey, namespaces: spaces(mine)), 1)
    }
}

