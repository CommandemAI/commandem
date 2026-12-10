import XCTest
@testable import CommandemMenuBar

/// Mission m-ac920c5c: the hover-card instrument names why a card did not show,
/// once per hover.
@MainActor
final class ChatRefHoverTraceTests: XCTestCase {
    private let mission = ChatRefTarget(kind: .mission, value: "m-ac920c5c")

    func testReasonOrder() {
        typealias T = ChatRefHoverTrace
        XCTAssertEqual(T.reason(hasRef: false, windowKey: false, suppressed: true, kind: nil, missionKnown: false), .noRef)
        XCTAssertEqual(T.reason(hasRef: true, windowKey: false, suppressed: true, kind: .mission, missionKnown: false), .windowNotKey)
        XCTAssertEqual(T.reason(hasRef: true, windowKey: true, suppressed: true, kind: .mission, missionKnown: false), .suppressedByMenu)
        XCTAssertEqual(T.reason(hasRef: true, windowKey: true, suppressed: false, kind: .mission, missionKnown: false), .missionUnknown)
        XCTAssertEqual(T.reason(hasRef: true, windowKey: true, suppressed: false, kind: .commit, missionKnown: false), .shown)
        XCTAssertEqual(T.reason(hasRef: true, windowKey: true, suppressed: false, kind: .mission, missionKnown: true), .shown)
    }

    func testLineNamesTargetAndMenuDepth() {
        XCTAssertEqual(ChatRefHoverTrace.line(.suppressedByMenu, target: mission, menuDepth: 2),
                       "ref-hover: suppressed_by_menu target=mission:m-ac920c5c menu_depth=2")
        XCTAssertEqual(ChatRefHoverTrace.line(.noRef, target: nil, menuDepth: 0), "ref-hover: no_ref")
    }

    func testLogsOncePerHoverNotPerMove() {
        ChatRefHoverTrace.reset()
        XCTAssertTrue(ChatRefHoverTrace.note(.noRef, target: nil, menuDepth: 0))
        for _ in 0..<20 { XCTAssertFalse(ChatRefHoverTrace.note(.noRef, target: nil, menuDepth: 0)) }
        XCTAssertTrue(ChatRefHoverTrace.note(.shown, target: mission, menuDepth: 0))
        XCTAssertFalse(ChatRefHoverTrace.note(.shown, target: mission, menuDepth: 0))
        ChatRefHoverTrace.reset()
        XCTAssertTrue(ChatRefHoverTrace.note(.shown, target: mission, menuDepth: 0), "a new hover after leaving logs again")
    }
}
