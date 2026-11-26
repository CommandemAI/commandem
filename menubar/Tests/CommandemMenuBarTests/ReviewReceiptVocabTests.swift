import Foundation
import XCTest
@testable import CommandemMenuBar

final class ReviewReceiptVocabTests: XCTestCase {
    func testReviewVocabularyMatchesContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])

        XCTAssertEqual(object["ready_red_kinds"] as? [String], ReadyRedKindVocab.allCases.map(\.rawValue))
        XCTAssertEqual(object["review_check_qualities"] as? [String], ReviewCheckQualityVocab.allCases.map(\.rawValue))
    }
}
