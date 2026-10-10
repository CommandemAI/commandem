import XCTest
import SwiftUI
import Combine
@testable import CommandemMenuBar

/// Cmd+F (owner request, 2026-10-10): the find bar's cross-conversation
/// scopes ("This project" / "All projects", shelling out to `chatsearch`,
/// vs. the original "This conversation" local match/scroll behavior) and the
/// app-level Cmd+F -> ProjectViewState.findRequest -> showFind wiring that
/// closes the "Cmd+F does nothing" gap (the open-toggle button was dropped
/// as collateral damage of 3c67a91e7 and never reconnected).
@MainActor
final class ChatFindTests: XCTestCase {

    // MARK: crossSearchRows (pure, extracted like rateLimitBanner above it)

    func testCrossSearchRowsFlattensProjectsInOrderAndLabelsBySource() {
        let results = [
            CommandemChatsearch.ProjectResult(project: "alpha", sessions: [
                CommandemChatsearch.Session(session_id: "s1", source: "codex", title: "t1",
                                            hits: 1, matches: [.init(role: "user", text: "fix the bug")]),
            ]),
            CommandemChatsearch.ProjectResult(project: "beta", sessions: [
                CommandemChatsearch.Session(session_id: "s2", source: nil, title: nil,
                                            hits: 1, matches: nil),
            ]),
        ]
        let rows = ChatPaneView.crossSearchRows(from: results)
        XCTAssertEqual(rows.map(\.project), ["alpha", "beta"], "project order follows the Go side's own ranking")
        XCTAssertEqual(rows[0].label, "[codex] alpha: fix the bug")
        XCTAssertEqual(rows[1].source, "claude", "a missing source defaults to claude, matching the palette's own fallback")
        XCTAssertEqual(rows[1].label, "[claude] beta: ", "no matches/title falls back to an empty snippet, not a crash")
    }

    func testCrossSearchRowsCapsPerProjectAndOverallSoAFindBarNeverRendersAnUnboundedList() {
        let manySessions = (0..<10).map { i in
            CommandemChatsearch.Session(session_id: "s\(i)", source: "claude", title: nil,
                                        hits: 1, matches: [.init(role: "user", text: "hit \(i)")])
        }
        let results = [CommandemChatsearch.ProjectResult(project: "alpha", sessions: manySessions)]
        XCTAssertEqual(ChatPaneView.crossSearchRows(from: results, perProjectCap: 3, totalCap: 20).count, 3,
                       "perProjectCap bounds one project's own session list")

        let manyProjects = (0..<10).map { i in
            CommandemChatsearch.ProjectResult(project: "p\(i)", sessions: [
                CommandemChatsearch.Session(session_id: "s\(i)", source: "claude", title: nil, hits: 1, matches: nil),
            ])
        }
        XCTAssertEqual(ChatPaneView.crossSearchRows(from: manyProjects, perProjectCap: 3, totalCap: 5).count, 5,
                       "totalCap bounds the flattened list across every project -- the render-perf doctrine's bound-by-count discipline")
    }

    func testCrossSearchRowsOnEmptyResultsIsEmptyNotACrash() {
        XCTAssertEqual(ChatPaneView.crossSearchRows(from: []), [])
    }

    // MARK: ChatFindScope

    func testFindScopeHasExactlyTheThreeDocumentedCasesWithDistinctLabels() {
        let labels = Set(ChatPaneView.ChatFindScope.allCases.map(\.label))
        XCTAssertEqual(ChatPaneView.ChatFindScope.allCases.count, 3)
        XCTAssertEqual(labels.count, 3, "each scope must render a visually distinct segmented-picker label")
        XCTAssertTrue(ChatPaneView.ChatFindScope.allCases.contains(.conversation))
        XCTAssertTrue(ChatPaneView.ChatFindScope.allCases.contains(.project))
        XCTAssertTrue(ChatPaneView.ChatFindScope.allCases.contains(.allProjects))
    }

    // MARK: Cmd+F open wiring (ProjectViewState.findRequest)

    /// Reproduces the exact gap this closes: findRequest is how the
    /// app-level hidden Cmd+F button reaches a specific chat tab's own
    /// ProjectViewState (the same object ChatPaneView's showFind/findScope
    /// live beside); it must be a counter, not a Bool, so a second Cmd+F
    /// while find is ALREADY open still re-fires (a Bool toggled true twice
    /// in a row is a no-op SwiftUI publish).
    func testFindRequestIsAMonotonicCounterNotABoolSoARepeatedOpenStillPublishes() {
        let state = ProjectViewState(project: "findwire-" + UUID().uuidString)
        var observed: [Int] = []
        let cancellable = state.$findRequest.sink { observed.append($0) }
        defer { cancellable.cancel() }

        state.findRequest += 1
        state.findRequest += 1 // a second Cmd+F while already open
        XCTAssertEqual(observed, [0, 1, 2], "every bump publishes, unlike a Bool re-set to its current value")
    }
}
