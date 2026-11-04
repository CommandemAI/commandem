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

    func testAdvanceRestartsWhenCursorItemWasResolved() {
        let n = NextWaitingWalker.advance([item("a"), item("b")], after: "gone")!
        XCTAssertEqual(n.item.id, "a")
        XCTAssertEqual(n.index, 1)
    }

    func testAdvanceEmptyIsNil() {
        XCTAssertNil(NextWaitingWalker.advance([], after: "x"))
    }

    func testLineWording() {
        XCTAssertEqual(NextWaitingWalker.line(index: 2, total: 7, reason: "waiting on your approval"),
                       "2 of 7: waiting on your approval")
        XCTAssertEqual(NextWaitingWalker.line(index: 0, total: 0, reason: ""), "Nothing is waiting on you.")
        XCTAssertEqual(NextWaitingWalker.line(index: 1, total: 2, reason: "  "), "1 of 2: reason unknown")
    }

    // MARK: destinations

    func testDestinations() {
        XCTAssertEqual(NextWaitingDestination.for(item("a", "approval")), .approvals)
        XCTAssertEqual(NextWaitingDestination.for(item("a", "plan")), .review)
        XCTAssertEqual(NextWaitingDestination.for(item("a", "blocked")), .review)
        XCTAssertEqual(NextWaitingDestination.for(NextWaitingItem(id: "r", kind: "run", project: "P", reason: "x", ref: "run-9")),
                       .finishedRun("run-9"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "run")), .review,
                       "a run row with no id has no report to open")
        XCTAssertEqual(NotificationDestination.finishedRunRoute(runID: "run-9"), .debrief(runID: "run-9"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "review")), .reviews)
        XCTAssertEqual(NextWaitingDestination.for(item("a", "stalled")), .projectChat("P-a"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "run", node: "box")), .review,
                       "a remote item has no local project to open")
        XCTAssertEqual(NextWaitingDestination.for(item("a", "check")), .project("P-a"))
        XCTAssertEqual(NextWaitingDestination.for(item("a", "something-new")), .review)
    }

    // MARK: cache policy: a keypress never waits on a fetch it does not need

    func testPolicy() {
        XCTAssertEqual(NextWaitingPolicy.plan(hasCache: false, cacheAge: nil), .fetchThenAdvance)
        XCTAssertEqual(NextWaitingPolicy.plan(hasCache: true, cacheAge: 3 * 3600), .fetchThenAdvance)
        XCTAssertEqual(NextWaitingPolicy.plan(hasCache: true, cacheAge: 5), .useCache)
        XCTAssertEqual(NextWaitingPolicy.plan(hasCache: true, cacheAge: 60), .useCacheAndRefresh)
    }

    func testToastClampOnlyForWalkerLines() {
        XCTAssertTrue(NextWaitingWalker.isWalkerLine("2 of 7: why"))
        XCTAssertTrue(NextWaitingWalker.isWalkerLine("Nothing is waiting on you."))
        XCTAssertFalse(NextWaitingWalker.isWalkerLine("Opening Foo"))
        XCTAssertFalse(NextWaitingWalker.isWalkerLine("Dismissed 3 of 4: x items"))
    }

    // MARK: decoding the Go contract

    func testDecodesGoPayloadAndToleratesMissingOptionalKeys() throws {
        let json = """
        {"next":null,"index":1,"total":2,"line":"1 of 2: x","items":[
         {"id":"approval:p:1","source":"inbox","kind":"approval","project":"p","urgency":100,
          "reason":"waiting on your approval: Bash","reason_kind":"waiting_on_you","age":"3m","ref":"1"},
         {"id":"stalled:q:claude:","source":"stalled","kind":"stalled","project":"q","reason":"session went quiet; cause unknown"}]}
        """
        let r = try JSONDecoder().decode(NextWaitingReport.self, from: Data(json.utf8))
        XCTAssertEqual(r.items.count, 2)
        XCTAssertEqual(r.items[0].reasonKind, "waiting_on_you")
        XCTAssertEqual(r.items[1].reasonKind, "unknown")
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

    // MARK: controller: walks, wraps, never fetches twice while fresh

    @MainActor func testControllerWalksWrapsAndFetchesOnce() async {
        let model = CommandemModel()
        let controller = NextWaitingController()
        var fetches = 0
        controller.fetcher = { _ in
            fetches += 1
            return [self.item("a", reason: "one"), self.item("b", reason: "two")]
        }
        controller.press(model: model)           // fetch, then step
        for _ in 0..<50 where model.toast != "1 of 2: one" { await Task.yield(); try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(model.toast, "1 of 2: one")
        controller.press(model: model)
        XCTAssertEqual(model.toast, "2 of 2: two")
        controller.press(model: model)
        XCTAssertEqual(model.toast, "1 of 2: one", "wraps")
        XCTAssertEqual(fetches, 1, "fresh cache must not refetch")
    }

    @MainActor func testControllerSaysNothingWaiting() async {
        let model = CommandemModel()
        let controller = NextWaitingController()
        controller.fetcher = { _ in [] }
        controller.press(model: model)
        for _ in 0..<50 where model.toast != "Nothing is waiting on you." { await Task.yield(); try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(model.toast, "Nothing is waiting on you.")
    }

    @MainActor func testControllerFailedFetchSaysSoAndKeepsNothingStale() async {
        let model = CommandemModel()
        let controller = NextWaitingController()
        controller.fetcher = { _ in nil }
        controller.press(model: model)
        for _ in 0..<50 where model.toast?.hasPrefix("Couldn't") != true { await Task.yield(); try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(model.toast, "Couldn't read what's waiting on you. Try again.")
    }
}
