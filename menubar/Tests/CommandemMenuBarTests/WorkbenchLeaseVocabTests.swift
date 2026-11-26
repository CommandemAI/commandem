import Foundation
import XCTest
@testable import CommandemMenuBar

final class WorkbenchLeaseVocabTests: XCTestCase {
    func testWorkbenchLeaseStatesMatchContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let vocab = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])

        XCTAssertEqual(vocab["workbench_lease_states"] as? [String],
                       WorkbenchLeaseStateVocab.allCases.map(\.rawValue))
    }
}
