import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedDeliveryJSONUnsignedTests: XCTestCase {
    private typealias Domain = SavedDeliveryJSON.NumberDomain

    private func parse(_ text: String, domain: Domain = .unsignedUInt64) throws -> SavedDeliveryJSON {
        try SavedDeliveryJSON(text, limit: 1024 * 1024, numberDomain: domain)
    }

    func testExistingDefaultKeepsSignedBoundsAndUnsignedRequiresOptIn() throws {
        for number in [Int64.min, -1, 0, Int64.max] {
            let document = try SavedDeliveryJSON("{\"n\":\(number)}", limit: 256)
            XCTAssertEqual(try document.root.field("n").int64(), number)
            XCTAssertThrowsError(try document.root.field("n").uint64())
        }
        // The legacy signed grammar accepts negative zero; the opt-in does not.
        let signedZero = try SavedDeliveryJSON("{\"n\":-0}", limit: 256)
        XCTAssertEqual(try signedZero.root.field("n").int64(), 0)
        for token in ["-9223372036854775809", "9223372036854775808", "18446744073709551615"] {
            XCTAssertThrowsError(try SavedDeliveryJSON("{\"n\":\(token)}", limit: 256))
            XCTAssertThrowsError(try SavedDeliveryJSON(data: Data("{\"n\":\(token)}".utf8), limit: 256))
        }
        for number in [UInt64(0), UInt64(Int64.max), UInt64(Int64.max) + 1, UInt64.max] {
            let text = "{\"n\":\(number)}"
            let fromString = try parse(text)
            let fromData = try SavedDeliveryJSON(data: Data(text.utf8), limit: 256,
                                                numberDomain: .unsignedUInt64)
            XCTAssertEqual(try fromString.root.field("n").uint64(), number)
            XCTAssertTrue(fromString.root.sameValue(as: fromData.root))
            XCTAssertThrowsError(try fromString.root.field("n").int64())
        }
    }

    func testUnsignedRefusesNegativeAndNonIntegerOrOverflowTokens() throws {
        for token in ["-0", "-1", "-9223372036854775808", "+0", "+1", "00", "01",
                      "1.0", "1e0", "1E+0", "NaN", "Infinity", "18446744073709551616", ""] {
            let text = "{\"n\":\(token)}"
            XCTAssertThrowsError(try parse(text), token)
            XCTAssertThrowsError(try SavedDeliveryJSON(data: Data(text.utf8), limit: 256,
                                                      numberDomain: .unsignedUInt64), token)
        }
        XCTAssertEqual(try parse("{\"n\": 0 }").root.field("n").uint64(), 0)
    }

    func testAccessorsAndValueEqualityNeverCoerceSignedUnsignedOrBoolean() throws {
        let signed = try parse("{\"n\":1}", domain: .signedInt64).root.field("n")
        let unsigned = try parse("{\"n\":1}").root.field("n")
        let boolean = try parse("{\"n\":true}").root.field("n")
        let null = try parse("{\"n\":null}").root.field("n")
        XCTAssertEqual(try signed.int64(), 1)
        XCTAssertEqual(try unsigned.uint64(), 1)
        XCTAssertThrowsError(try signed.uint64())
        XCTAssertThrowsError(try unsigned.int64())
        XCTAssertThrowsError(try boolean.uint64())
        XCTAssertThrowsError(try null.uint64())
        XCTAssertFalse(signed.sameValue(as: unsigned))
        XCTAssertFalse(unsigned.sameValue(as: signed))
        XCTAssertFalse(unsigned.sameValue(as: boolean))
        XCTAssertFalse(unsigned.sameValue(as: null))
    }

    func testAdjacentLargeUnsignedValuesAndDisplayPreserveExactIntegers() throws {
        let first = try parse("{\"n\":9007199254740992}").root.field("n")
        let second = try parse("{\"n\":9007199254740993}").root.field("n")
        let third = try parse("{\"n\":9007199254740994}").root.field("n")
        XCTAssertEqual(try first.uint64(), 9_007_199_254_740_992)
        XCTAssertEqual(try second.uint64(), 9_007_199_254_740_993)
        XCTAssertEqual(try third.uint64(), 9_007_199_254_740_994)
        XCTAssertFalse(first.sameValue(as: second))
        XCTAssertFalse(second.sameValue(as: third))
        let document = try parse("{\"n\":18446744073709551615,\"a\":[0,true,null]}")
        XCTAssertEqual(document.raw(try document.root.field("n")), "18446744073709551615")
        XCTAssertEqual(document.root.display(), "{\"n\":18446744073709551615,\"a\":[0,true,null]}")
        let reordered = try parse("{\"a\":[0,true,null],\"n\":18446744073709551615}")
        XCTAssertTrue(document.root.sameValue(as: reordered.root))
        XCTAssertTrue(document.root.sameValue(as: try parse(document.root.display()).root))
    }

    func testDataInitializerRejectsInvalidUTF8WithoutRepair() throws {
        let valid = Data("{\"text\":\"é🙂\",\"n\":0}".utf8)
        let malformed = [
            Data([123, 34, 120, 34, 58, 34, 0xC3, 0x28, 34, 125]),
            Data([123, 34, 120, 34, 58, 34, 0xED, 0xA0, 0x80, 34, 125]),
            Data([123, 34, 120, 34, 58, 34, 0xF0, 0x9F, 34, 125]),
        ]
        for domain in [Domain.signedInt64, .unsignedUInt64] {
            let document = try SavedDeliveryJSON(data: valid, limit: valid.count, numberDomain: domain)
            XCTAssertEqual(try document.root.string("text"), "é🙂")
            for bytes in malformed {
                XCTAssertThrowsError(try SavedDeliveryJSON(data: bytes, limit: 256, numberDomain: domain))
            }
        }
    }

    func testBothDomainsKeepDuplicateUnknownAndUnicodeIdentityBoundaries() throws {
        let composed = "é", decomposed = "e\u{301}"
        XCTAssertEqual(composed, decomposed, "Calibrate Swift canonical equivalence.")
        XCTAssertNotEqual(Data(composed.utf8), Data(decomposed.utf8))
        for domain in [Domain.signedInt64, .unsignedUInt64] {
            for text in [#"{"n":0,"n":1}"#, #"{"n":0,"\u006e":1}"#,
                         #"{"nested":{"n":0,"\u006e":1}}"#,
                         #"{"n":"\ud800"}"#, #"{"n":"\udc00"}"#,
                         #"{"n":"\ud800\u0041"}"#] {
                XCTAssertThrowsError(try parse(text, domain: domain), text)
            }
            let document = try parse("{\"scope\":\"\(composed)\",\"n\":0}", domain: domain)
            XCTAssertNoThrow(try document.root.members(["scope", "n"]))
            XCTAssertNoThrow(try document.root.match("scope", composed))
            XCTAssertThrowsError(try document.root.match("scope", decomposed))
            let other = try parse("{\"scope\":\"\(decomposed)\",\"n\":0}", domain: domain)
            XCTAssertFalse(document.root.sameValue(as: other.root))
            let unknown = try parse("{\"n\":0,\"future\":0}", domain: domain)
            XCTAssertThrowsError(try unknown.root.members(["n"]))
            XCTAssertNoThrow(try unknown.root.members(["n"], optional: ["future"]))
            let missing = try parse("{}", domain: domain)
            XCTAssertThrowsError(try missing.root.members(["n"]))
        }
    }

    func testBothDomainsKeepExactByteLimitAndSingleObjectRequirement() throws {
        let text = "{\"text\":\"é🙂\",\"n\":0}"
        let data = Data(text.utf8)
        for domain in [Domain.signedInt64, .unsignedUInt64] {
            XCTAssertNoThrow(try SavedDeliveryJSON(data: data, limit: data.count, numberDomain: domain))
            XCTAssertThrowsError(try SavedDeliveryJSON(data: data, limit: data.count - 1, numberDomain: domain))
            XCTAssertThrowsError(try SavedDeliveryJSON(text, limit: text.count, numberDomain: domain))
            for invalid in ["", "[]", "0", "{} {}", "{}x", "{\"n\":0,}"] {
                XCTAssertThrowsError(try parse(invalid, domain: domain), invalid)
            }
        }
    }

    func testUnsignedKeepsDepthLimitWithOpposedBoundary() throws {
        func nested(_ count: Int) -> String {
            "{\"x\":" + String(repeating: "[", count: count) + "0" + String(repeating: "]", count: count) + "}"
        }
        XCTAssertNoThrow(try parse(nested(63)))
        XCTAssertThrowsError(try parse(nested(64)))
    }

    func testUnsignedKeepsNodeLimitWithOpposedBoundary() throws {
        func nodes(_ integers: Int) -> String {
            "{\"x\":[" + Array(repeating: "0", count: integers).joined(separator: ",") + "]}"
        }
        XCTAssertNoThrow(try parse(nodes(199998)))
        XCTAssertThrowsError(try parse(nodes(199999)))
    }
}
