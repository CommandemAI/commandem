import XCTest
@testable import CommandemMenuBar

final class NextWaitingTests: XCTestCase {
    private func item(_ id: String, _ kind: String = "approval", reason: String = "r", node: String? = nil) -> NextWaitingItem {
        NextWaitingItem(id: id, kind: kind, project: "P-\(id)", reason: reason, node: node)
    }

    // MARK: ordering is Go's; the walker must keep it and wrap

    func testAdvanceWalksInGivenOrderAndWraps() {
        let items = [item("a"), item("b"), item("c")]
        var cursor: String? = nil
        var seen: [String] = []
        for _ in 0..<5 {
            let n = NextWaitingWalker.advance(items, after: cursor)!
            seen.append("\(n.item.id)\(n.index)/\(n.total)")
            cursor = n.item.id
        }
        XCTAssertEqual(seen, ["a1/3", "b2/3", "c3/3", "a1/3", "b2/3"])
    }

    /// A, B, C, D and the cursor is on B. B is resolved. The next press must go
    /// to C (what took B's place), not back to A.
    func testAdvanceGoesToWhatTookTheVanishedCursorsPlace() {
        let previous = [item("a"), item("b"), item("c"), item("d")]
        let now = [item("a"), item("c"), item("d")]
        let n = NextWaitingWalker.advance(now, after: "b", previous: previous)!
        XCTAssertEqual(n.item.id, "c")
        XCTAssertEqual(n.index, 2)
        // Cursor on the last row and it vanished: wrap to the first.
        XCTAssertEqual(NextWaitingWalker.advance([item("a"), item("b"), item("c")], after: "d", previous: previous)!.item.id, "a")
        // Cursor and its successor both gone: the next survivor after them.
        XCTAssertEqual(NextWaitingWalker.advance([item("a"), item("d")], after: "b", previous: previous)!.item.id, "d")
        // Unknown cursor with no history: restart at the first.
        XCTAssertEqual(NextWaitingWalker.advance(now, after: "zzz")!.item.id, "a")
    }

    func testAdvanceEmptyIsNil() {
        XCTAssertNil(NextWaitingWalker.advance([], after: "x"))
    }

    func testLineWording() {
        XCTAssertEqual(NextWaitingWalker.line(index: 2, total: 7, reason: "waiting on your approval"),
                       "2 of 7: waiting on your approval")
        XCTAssertEqual(NextWaitingWalker.line(index: 0, total: 0, reason: ""), "Nothing is waiting on you.")
        XCTAssertEqual(NextWaitingWalker.line(index: 1, total: 2, reason: "  "), "1 of 2: reason unknown")
        // Mirrors internal/nextitem.LineFor.
        XCTAssertEqual(NextWaitingWalker.lineFor(index: 0, total: 0, reason: "", failed: ["approvals", "runs"]),
                       "Nothing found, but couldn't check: approvals, runs.")
        XCTAssertEqual(NextWaitingWalker.lineFor(index: 2, total: 7, reason: "why", failed: ["stalled"]),
                       "2 of 7: why (couldn't check: stalled)")
    }

    // MARK: destinations

    func testDestinations() {
        XCTAssertEqual(NextWaitingDestination.for(NextWaitingItem(id: "x", kind: "approval", project: "P", reason: "r", ref: "ap1")),
                       .approval(ref: "ap1", project: "P"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "plan")), .reviewTab)
        XCTAssertEqual(NextWaitingDestination.for(item("a", "blocked")), .reviewTab)
        XCTAssertEqual(NextWaitingDestination.for(NextWaitingItem(id: "r", kind: "run", project: "P", reason: "x", ref: "run-9")),
                       .finishedRun("run-9"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "run")), .reviewTab,
                       "a run row with no id has no report to open")
        XCTAssertEqual(NotificationDestination.finishedRunRoute(runID: "run-9"), .debrief(runID: "run-9"))
        XCTAssertEqual(NextWaitingDestination.for(NextWaitingItem(id: "p", kind: "review", project: "P", reason: "x", ref: "42")),
                       .pullRequest(project: "P", number: "42"))
        XCTAssertEqual(NextWaitingDestination.for(NextWaitingItem(id: "p", kind: "review", project: "", reason: "3 pull requests")),
                       .pullRequests)
        XCTAssertEqual(NextWaitingDestination.for(item("a", "stalled")), .stalled("P-a"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "check")), .checks("P-a"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "run", node: "box")), .reviewTab,
                       "a remote item has no local project")
        XCTAssertEqual(NextWaitingDestination.for(item("a", "something-new")), .reviewTab)
        // Only a list destination says so; an exact one does not.
        XCTAssertTrue(NextWaitingDestination.reviewTab.toastSuffix.contains("Review tab"))
        XCTAssertEqual(NextWaitingDestination.stalled("P").toastSuffix, "")
        XCTAssertEqual(NextWaitingDestination.checks("P").project, "P")
        XCTAssertNil(NextWaitingDestination.approval(ref: "1", project: "P").project)
    }

    func testToastClampOnlyForWalkerLines() {
        XCTAssertTrue(NextWaitingWalker.isWalkerLine("2 of 7: why"))
        XCTAssertTrue(NextWaitingWalker.isWalkerLine("Nothing is waiting on you."))
        XCTAssertTrue(NextWaitingWalker.isWalkerLine("Nothing found, but couldn't check: approvals."))
        XCTAssertFalse(NextWaitingWalker.isWalkerLine("Opening Foo"))
        XCTAssertFalse(NextWaitingWalker.isWalkerLine("Dismissed 3 of 4: x items"))
    }

    // MARK: decoding the Go contract

    func testDecodesGoPayloadSourcesAndLine() throws {
        let json = """
        {"next":null,"index":0,"total":0,"line":"Nothing found, but couldn't check: approvals.","items":[],
         "sources":{"approvals":{"status":"error","count":0,"error":"disk"},"runs":{"status":"ok","count":0}}}
        """
        let r = try JSONDecoder().decode(NextWaitingReport.self, from: Data(json.utf8))
        XCTAssertTrue(r.items.isEmpty)
        XCTAssertEqual(r.failedSources, ["approvals"])
        XCTAssertEqual(r.line, "Nothing found, but couldn't check: approvals.")
        let items = """
        {"items":[
         {"id":"approval:p:1","source":"inbox","kind":"approval","project":"p","urgency":100,
          "reason":"waiting on your approval: Bash","reason_kind":"waiting_on_you","age":"3m","ref":"1"},
         {"id":"stalled:q:claude:","source":"stalled","kind":"stalled","project":"q","reason":"session went quiet; cause unknown"}]}
        """
        let r2 = try JSONDecoder().decode(NextWaitingReport.self, from: Data(items.utf8))
        XCTAssertEqual(r2.items.count, 2)
        XCTAssertEqual(r2.items[1].reasonKind, "unknown")
        XCTAssertTrue(r2.failedSources.isEmpty, "missing sources must not read as failed")
    }

    // MARK: the shortcut

    func testDefaultShortcutIsUniqueAndNotADigit() {
        let a = KBCommandAction.all.first { $0.id == "nextWaiting" }
        XCTAssertNotNil(a)
        XCTAssertEqual(a?.command, "nextWaiting")
        let b = a?.defaultBinding
        XCTAssertNotNil(b)
        XCTAssertFalse("1234".contains(b!.key), "digit chords belong to the toolbar lane")
        let sameChord = KBCommandAction.all.filter { $0.defaultBinding == b }
        XCTAssertEqual(sameChord.map(\.id), ["nextWaiting"])
        for sidebar in KBAction.allCases {
            XCTAssertNotEqual(sidebar.defaultBinding, b)
        }
    }

    // MARK: controller: always refetches, remembers the cursor

    private func report(_ items: [NextWaitingItem], failed: [String] = [], line: String? = nil) -> NextWaitingReport {
        var src: [String: NextWaitingReport.Source] = ["runs": .init(status: "ok")]
        for f in failed { src[f] = .init(status: "error", error: "boom") }
        return NextWaitingReport(items: items, line: line, sources: src)
    }

    @MainActor private func settle(_ model: CommandemModel, until: @escaping (String?) -> Bool) async {
        for _ in 0..<100 where !until(model.toast) { await Task.yield(); try? await Task.sleep(nanoseconds: 5_000_000) }
    }

    @MainActor private func controller(lists: [[NextWaitingItem]]) -> (NextWaitingController, () -> Int) {
        let c = NextWaitingController()
        var n = 0
        c.fetcher = { _ in
            defer { n += 1 }
            return self.report(lists[min(n, lists.count - 1)])
        }
        return (c, { n })
    }

    @MainActor func testControllerWalksWrapsAndRefetchesEveryPress() async {
        let model = CommandemModel()
        let (c, fetches) = controller(lists: [[item("a", reason: "one"), item("b", reason: "two")]])
        for (i, want) in ["1 of 2: one", "2 of 2: two", "1 of 2: one"].enumerated() {
            c.press(model: model)
            await settle(model) { $0?.hasPrefix(want) == true }
            XCTAssertTrue(model.toast?.hasPrefix(want) == true, "press \(i + 1): \(model.toast ?? "nil")")
        }
        XCTAssertEqual(fetches(), 3, "a press never trusts an old list")
    }

    /// Approve item 1, press: the fresh list no longer has it and the walk
    /// must not go back to it.
    @MainActor func testAResolvedItemIsNeverWalkedTo() async {
        let model = CommandemModel()
        let (c, _) = controller(lists: [
            [item("a", reason: "one"), item("b", reason: "two")],
            [item("b", reason: "two")],
        ])
        c.press(model: model)
        await settle(model) { $0?.hasPrefix("1 of 2: one") == true }
        c.press(model: model)
        await settle(model) { $0?.hasPrefix("1 of 1: two") == true }
        XCTAssertTrue(model.toast?.hasPrefix("1 of 1: two") == true, model.toast ?? "nil")
    }

    /// Refresh mid-walk: on B of A,B,C,D; B resolved; the next press shows C.
    @MainActor func testRefreshMidWalkGoesToWhatTookTheCursorsPlace() async {
        let model = CommandemModel()
        let four = [item("a", reason: "A"), item("b", reason: "B"), item("c", reason: "C"), item("d", reason: "D")]
        let (c, _) = controller(lists: [four, four, [item("a", reason: "A"), item("c", reason: "C"), item("d", reason: "D")]])
        for want in ["1 of 4: A", "2 of 4: B"] {
            c.press(model: model)
            await settle(model) { $0?.hasPrefix(want) == true }
        }
        c.press(model: model)
        await settle(model) { $0?.hasPrefix("2 of 3: C") == true }
        XCTAssertTrue(model.toast?.hasPrefix("2 of 3: C") == true, model.toast ?? "nil")
    }

    /// The reported bug: a failed source with empty items must not read as
    /// "Nothing is waiting on you.".
    @MainActor func testEmptyListWithAFailedSourceSaysWhatCouldNotBeChecked() async {
        let model = CommandemModel()
        let c = NextWaitingController()
        c.fetcher = { _ in
            self.report([], failed: ["approvals"], line: "Nothing found, but couldn't check: approvals.")
        }
        c.press(model: model)
        await settle(model) { $0?.contains("couldn't check") == true }
        XCTAssertEqual(model.toast, "Nothing found, but couldn't check: approvals.")
        // Even if Go's line were absent, the app words it from the sources.
        let c2 = NextWaitingController()
        c2.fetcher = { _ in self.report([], failed: ["runs", "approvals"]) }
        c2.press(model: model)
        await settle(model) { $0 == "Nothing found, but couldn't check: approvals, runs." }
        XCTAssertEqual(model.toast, "Nothing found, but couldn't check: approvals, runs.")
    }

    @MainActor func testSaysNothingWaitingOnlyWhenEverySourceIsReadable() async {
        let model = CommandemModel()
        let c = NextWaitingController()
        c.fetcher = { _ in self.report([], line: "Nothing is waiting on you.") }
        c.press(model: model)
        await settle(model) { $0 == "Nothing is waiting on you." }
        XCTAssertEqual(model.toast, "Nothing is waiting on you.")
    }

    @MainActor func testFailedFetchSaysSo() async {
        let model = CommandemModel()
        let c = NextWaitingController()
        c.fetcher = { _ in nil }
        c.press(model: model)
        await settle(model) { $0?.hasPrefix("Couldn't") == true }
        XCTAssertEqual(model.toast, "Couldn't read what's waiting on you. Try again.")
    }

    /// A slow reply shows "Checking..." instead of silence, then the answer.
    @MainActor func testSlowReplySaysCheckingThenAnswers() async {
        let model = CommandemModel()
        let c = NextWaitingController()
        c.slowAfterNanos = 5_000_000
        c.fetcher = { _ in
            try? await Task.sleep(nanoseconds: 150_000_000)
            return self.report([self.item("a", reason: "one")])
        }
        c.press(model: model)
        await settle(model) { $0?.hasPrefix("Checking") == true }
        XCTAssertEqual(model.toast, "Checking what's waiting on you...")
        await settle(model) { $0?.hasPrefix("1 of 1: one") == true }
        XCTAssertTrue(model.toast?.hasPrefix("1 of 1: one") == true, model.toast ?? "nil")
    }

    /// A project the window does not list: say so, and write no view state.
    @MainActor func testUnregisteredProjectSaysSoAndTouchesNoViewState() async {
        let model = CommandemModel()
        let ghost = "no-such-project-\(UUID().uuidString)"
        let c = NextWaitingController()
        c.fetcher = { _ in
            self.report([NextWaitingItem(id: "stalled:x", source: "stalled", kind: "stalled", project: ghost, reason: "quiet")])
        }
        c.press(model: model)
        await settle(model) { $0 == "That project is no longer registered." }
        XCTAssertEqual(model.toast, "That project is no longer registered.")
        try? await Task.sleep(nanoseconds: 30_000_000)
        XCTAssertNil(ChatRegistry.shared.existingViewState(key: ChatRegistry.storageKey(for: ghost, secondary: false)),
                     "no view state may be created for a missing project")
    }
}
