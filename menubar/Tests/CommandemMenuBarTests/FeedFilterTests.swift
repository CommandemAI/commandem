import XCTest
@testable import CommandemMenuBar

/// The feed's customization contract.
///
/// It used to be a transient single-select filter: one kind at a time, and the
/// choice reset whenever the view remounted. A preference that forgets is not
/// a preference — if you never want check noise, you had to re-say so every
/// time you opened the app. Now the two knobs are independent and persisted,
/// and this pins what they mean, because "hide a kind" and "curate to signal"
/// are easy to conflate into one switch that does neither well.
final class FeedFilterTests: XCTestCase {

    private func ev(_ kind: String, ok: Bool? = nil,
                    title: String = "t") -> CommandemActivity.Event {
        CommandemActivity.Event(id: UUID().uuidString, kind: kind, project: "p",
                                ts: "2026-08-19T12:00:00Z", title: title, detail: nil,
                                ok: ok, url: nil, comments: nil)
    }

    /// The significance rule the view uses, restated here so the filter can be
    /// tested without a view: routine check chatter is noise, everything else
    /// is worth a glance.
    private func significant(_ e: CommandemActivity.Event) -> Bool {
        switch e.kind {
        case "commit", "run", "deploy": return true
        case "check":
            if e.ok == false { return true }
            let t = e.title.lowercased()
            return t.contains("recover") || t.contains("fail") || t.contains("error")
        default: return true
        }
    }

    func testHidingAKindRemovesItEntirely() {
        let events = [ev("commit"), ev("check", ok: false), ev("deploy")]
        let out = ActivityFeedView.visible(events, hidden: ["check"], signalOnly: false,
                                           significant: significant)
        XCTAssertEqual(out.shown.count, 2)
        XCTAssertFalse(out.shown.contains { $0.kind == "check" },
                       "a hidden kind must not come back through the signal rule")
    }

    /// The two knobs are INDEPENDENT: hiding is absolute, curation only trims
    /// the kinds you kept. A failing check is significant, but if checks are
    /// hidden it must still not appear — otherwise "hide" silently means
    /// "hide unless I think it's important", which is not what was asked for.
    func testHidingBeatsSignificance() {
        let events = [ev("check", ok: false, title: "tests failed")]
        let out = ActivityFeedView.visible(events, hidden: ["check"], signalOnly: true,
                                           significant: significant)
        XCTAssertTrue(out.shown.isEmpty)
        XCTAssertEqual(out.curated, 0, "nothing was curated — it was hidden outright")
    }

    func testSignalOnlyCuratesRoutineChecksAndCountsThem() {
        let events = [ev("commit"), ev("check", ok: true, title: "still passing"),
                      ev("check", ok: true, title: "still passing"), ev("deploy")]
        let out = ActivityFeedView.visible(events, hidden: [], signalOnly: true,
                                           significant: significant)
        XCTAssertEqual(out.shown.count, 2, "the two routine checks are curated away")
        XCTAssertEqual(out.curated, 2, "and the count is reported, so the fold is honest")
    }

    func testEverythingModeCuratesNothing() {
        let events = [ev("check", ok: true, title: "still passing"), ev("commit")]
        let out = ActivityFeedView.visible(events, hidden: [], signalOnly: false,
                                           significant: significant)
        XCTAssertEqual(out.shown.count, 2)
        XCTAssertEqual(out.curated, 0)
    }

    /// A failing check survives curation — that is the whole point of the
    /// signal mode, and the row most likely to be regressed by a refactor of
    /// the significance rule.
    func testAFailingCheckIsNeverCuratedAway() {
        let out = ActivityFeedView.visible([ev("check", ok: false, title: "build broke")],
                                           hidden: [], signalOnly: true,
                                           significant: significant)
        XCTAssertEqual(out.shown.count, 1)
    }

    func testHidingEveryKindLeavesAnEmptyFeedRatherThanFallingBackToAll() {
        let events = [ev("commit"), ev("run"), ev("check"), ev("deploy")]
        let out = ActivityFeedView.visible(events, hidden: ["commit", "run", "check", "deploy"],
                                           signalOnly: false, significant: significant)
        XCTAssertTrue(out.shown.isEmpty,
                      "a feed with everything hidden must stay empty -- silently ignoring "
                      + "the preference because the result looks broken is worse than the "
                      + "empty state, which at least says why")
    }

    /// Every kind the feed can render has a chip, so a hidden kind can always
    /// be brought back. A preference you cannot reach is a trap.
    func testEveryKnownKindIsListedSoAHiddenOneCanBeRestored() {
        for k in ["commit", "run", "check", "deploy", "instruction_change"] {
            XCTAssertTrue(ActivityFeedView.kindOrder.contains(k),
                          "\(k) has no chip, so hiding it would strand the preference")
        }
    }
}
