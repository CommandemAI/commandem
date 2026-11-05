import XCTest
@testable import CommandemMenuBar

final class CombinedRealCaptureAdmissionTests: XCTestCase {
    private func data(_ rows: [[String: Any]]) throws -> Data {
        try JSONSerialization.data(withJSONObject: rows)
    }
    private var primary: [String: Any] { ["name": "Commandem", "working_dir": "/fixture/primary", "is_periodic": false] }
    private var quiet: [String: Any] { ["name": "Quiet fixture", "working_dir": "/fixture/quiet", "bucket": "quiet", "is_periodic": false] }

    func testActualAdmissionPreservesTwoRecordsWithoutInventingSourceEvidence() throws {
        let records = try LiveSnapshot.combinedRealProjects(from: data([primary, quiet]))
        XCTAssertEqual(records.map(\.name), ["Commandem", "Quiet fixture"])
        XCTAssertEqual(records.map(\.workingDir), ["/fixture/primary", "/fixture/quiet"])
        // These synthetic records validate data admission only, never live values.
    }

    func testOpposedInputsCannotEnterTheRealProjectMatrix() throws {
        var relative = quiet; relative["working_dir"] = "relative"
        var wrongBucket = quiet; wrongBucket["bucket"] = "busy"
        var control = quiet; control["name"] = "bad\0name"
        for rows in [[], [primary], [quiet], [primary, primary], [quiet, quiet],
                     [primary, quiet, quiet], [primary, relative], [primary, wrongBucket], [primary, control]] {
            XCTAssertThrowsError(try LiveSnapshot.combinedRealProjects(from: data(rows)))
        }
        XCTAssertThrowsError(try LiveSnapshot.combinedRealProjects(from: Data("not JSON".utf8)))
        XCTAssertThrowsError(try LiveSnapshot.combinedRealProjects(from: Data(repeating: 32, count: 65537)))
    }
}
