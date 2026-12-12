import XCTest
@testable import CommandemMenuBar

final class ButtonInstrumentTests: XCTestCase {
    func testLinesCarryInstanceId() {
        var lines: [String] = []
        let inst = ButtonInstrument(sink: { lines.append($0) })
        let token = ButtonInstrumentToken()
        inst.log("STAGE-BUTTON", id: token, "destination=plan")
        inst.log("SELECTION-SET", id: token, "to=A")
        XCTAssertEqual(lines.count, 2)
        for l in lines { XCTAssertTrue(l.contains("instance=\(token.id)"), l) }
        XCTAssertTrue(lines[0].hasPrefix("STAGE-BUTTON "))
    }

    func testRemountedInstanceGetsNewId() {
        let a = ButtonInstrumentToken()
        let b = ButtonInstrumentToken()
        XCTAssertNotEqual(a.id, b.id)
        XCTAssertNotEqual(a.serial, b.serial)
    }

    func testRateCapDropsAndReports() {
        var lines: [String] = []
        var t = Date(timeIntervalSince1970: 1000)
        let inst = ButtonInstrument(maxLines: 3, window: 10, now: { t }, sink: { lines.append($0) })
        let token = ButtonInstrumentToken()
        for _ in 0..<10 { inst.log("SELECTION-CHANGE", id: token, "x") }
        XCTAssertEqual(lines.count, 3)
        t = t.addingTimeInterval(11)
        inst.log("SELECTION-CHANGE", id: token, "y")
        XCTAssertEqual(lines.count, 5)
        XCTAssertTrue(lines[3].contains("dropped 7"))
    }
}
