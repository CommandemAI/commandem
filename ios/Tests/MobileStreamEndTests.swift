import XCTest
@testable import Commandem

/// Mobile audit item 9: a dropped stream must not look like a finished reply.
final class MobileStreamEndTests: XCTestCase {
    func testTransportErrorAfterADeltaIsReportedInPlainWords() {
        let notice = MobileStreamEnd.notice(error: URLError(.networkConnectionLost), sawTerminal: false, cancelled: false)
        XCTAssertEqual(notice, MobileStreamEnd.interruptedPrefix + MobileReadFailure.words["offline"]!)
    }

    func testCloseWithoutATerminalEventIsReportedAsEarly() {
        XCTAssertEqual(MobileStreamEnd.notice(error: nil, sawTerminal: false, cancelled: false), MobileStreamEnd.closedEarly)
    }

    func testNormalEndAndOwnerStopSayNothing() {
        XCTAssertNil(MobileStreamEnd.notice(error: nil, sawTerminal: true, cancelled: false))
        XCTAssertNil(MobileStreamEnd.notice(error: URLError(.cancelled), sawTerminal: false, cancelled: false))
        XCTAssertNil(MobileStreamEnd.notice(error: nil, sawTerminal: false, cancelled: true))
    }
}
