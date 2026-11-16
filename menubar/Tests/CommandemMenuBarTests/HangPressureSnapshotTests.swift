import Foundation
import XCTest
@testable import CommandemMenuBar

final class HangPressureSnapshotTests: XCTestCase {
    func testTopRetainsOnlySecondSampleWhitelistedContentFreeFields() {
        let data = Data("""
        Processes: arbitrary header text must not persist
        PID COMMAND %CPU
        11 FirstSample 99.0
        PID COMMAND %CPU
        22 Commandem 25.5
        23 /private/secret/path 80.0
        24 executable --token 10.0
        25 unknown nan
        """.utf8)
        let parsed = HangPressureSnapshot.parse(data)
        XCTAssertEqual(parsed, .rows([.init(pid: 22, executable: "Commandem", cpu: 25.5)]))
        XCTAssertFalse(parsed.note.contains("secret")); XCTAssertFalse(parsed.note.contains("token"))
        XCTAssertFalse(parsed.note.contains("header")); XCTAssertFalse(parsed.note.contains("FirstSample"))
        XCTAssertEqual(HangPressureSnapshot.parse(Data("PID COMMAND %CPU\n11 OnlyFirst 99.0\n".utf8)), .unrecognized)
        XCTAssertEqual(HangPressureSnapshot.parse(Data(repeating: 65, count: HangPressureSnapshot.byteLimit)), .unrecognized)
    }
    func testMainWaitClassifiesOnlyObservedMainFramesAndDisclosesUnknownOrMixed() {
        func sample(_ main: String, background: String = "") -> String {
            "Thread_1 DispatchQueue_1: com.apple.main-thread (serial)\n" + main + "\nThread_2 background\n" + background
        }
        XCTAssertEqual(HangPressureSnapshot.mainWait(sample("__ulock_wait\nCFDateFormatterCreate")), .icuWait)
        XCTAssertEqual(HangPressureSnapshot.mainWait(sample("mach_msg2_trap", background: "__ulock_wait\nCFDateFormatterCreate")), .machMessageWait)
        XCTAssertEqual(HangPressureSnapshot.mainWait(sample("AttributeGraph::Graph::update")), .renderGraph)
        XCTAssertEqual(HangPressureSnapshot.mainWait(sample("mach_msg2_trap\nAttributeGraph::Graph::update")), .mixed)
        XCTAssertEqual(HangPressureSnapshot.mainWait("Thread_2 background\nCFDateFormatterCreate"), .unknown)
        XCTAssertEqual(HangPressureSnapshot.mainWait("Thread_1 com.apple.main-thread\n__ulock_wait\nCFDateFormatterCreate", truncated: true), .unknown)
        XCTAssertEqual(HangPressureSnapshot.mainWait(sample("mach_msg2_trap"), truncated: true), .machMessageWait,
                       "a complete main section remains useful when later background bytes were truncated")
    }
    func testDiagnosticCompletionNeedsBothComponentsAndIgnoresDuplicatesOrUnknownNames() {
        var completed = 0
        let receipt = HangPressureSnapshot.Completion { completed += 1 }
        receipt.finish("sample"); receipt.finish("sample"); receipt.finish("unknown")
        XCTAssertEqual(completed, 0)
        receipt.finish("top"); receipt.finish("top"); receipt.finish("unknown")
        XCTAssertEqual(completed, 1)
    }
    func testTopArgumentsBoundObservationsProcessesAndFields() {
        XCTAssertEqual(HangPressureSnapshot.arguments, ["-l", "2", "-s", "1", "-n", "12", "-F", "-R", "-o", "cpu", "-stats", "pid,command,cpu"])
        let rows = (1...20).map { "\($0) OwnedExecutable 1.0" }.joined(separator: "\n")
        let parsed = HangPressureSnapshot.parse(Data(("PID COMMAND %CPU\n1 InvalidFirst 99.0\nPID COMMAND %CPU\n" + rows).utf8))
        guard case let .rows(retained) = parsed else { XCTFail("positive top receiver refused owned rows"); return }
        XCTAssertEqual(retained.count, 12)
    }
}
