import XCTest
@testable import Commandem

// One read-failure block on web, iOS and Android: title, reason, Try again.
// The kinds, words and labels are contract/vocab.json read_failure_*; renaming
// or rewording either side fails here. URLError codes and HTTP statuses map to
// the kinds the same way web/src/api/readFailure.ts does.
final class MobileReadFailureTests: XCTestCase {
    private func vocab() throws -> [String: Any] {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    func testKindsWordsAndLabelsAreTheVocab() throws {
        let v = try vocab()
        XCTAssertEqual(MobileReadFailure.Kind.allCases.map(\.rawValue), v["read_failure_kinds"] as? [String])
        XCTAssertEqual(MobileReadFailure.words, v["read_failure_words"] as? [String: String])
        XCTAssertEqual(MobileReadFailure.title, (v["read_failure_labels"] as? [String: String])?["title"])
        XCTAssertEqual(MobileReadFailure.retryLabel, (v["read_failure_labels"] as? [String: String])?["retry"])
    }

    func testURLErrorCodesMapToKinds() {
        let cases: [(URLError.Code, MobileReadFailure.Kind)] = [
            (.notConnectedToInternet, .offline), (.networkConnectionLost, .offline),
            (.cannotFindHost, .offline), (.dnsLookupFailed, .offline),
            (.cannotConnectToHost, .refused), (.timedOut, .timeout), (.badServerResponse, .unknown),
        ]
        for (code, kind) in cases {
            XCTAssertEqual(MobileReadFailure.kind(for: URLError(code)), kind, "\(code)")
        }
    }

    func testHTTPStatusesMapToKinds() {
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(401)), .unauthorized)
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(500)), .server)
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(503)), .server)
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(504)), .timeout)
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(408)), .timeout)
        XCTAssertEqual(MobileReadFailure.kind(for: APIError.status(404)), .unknown)
    }

    func testReasonUsesPlainWordsAndKeepsASpecificServerMessage() {
        XCTAssertEqual(MobileReadFailure.reason(for: URLError(.timedOut)), MobileReadFailure.words["timeout"])
        XCTAssertEqual(MobileReadFailure.reason(for: APIError.status(401)), MobileReadFailure.words["unauthorized"])
        XCTAssertEqual(MobileReadFailure.reason(for: APIError.message("no such project")), "no such project")
        XCTAssertEqual(MobileReadFailure.reason(for: CancellationError()), MobileReadFailure.words["unknown"])
    }

    func testNoWordHasADash() {
        for (_, w) in MobileReadFailure.words {
            XCTAssertFalse(w.contains("\u{2014}") || w.contains("\u{2013}"), w)
        }
    }

    // A user-facing error never shows localizedDescription (for example
    // "The operation couldn't be completed. (NSURLErrorDomain error -1004.)").
    // Only MobileReadFailure itself may name it; SourceCopyLintTests covers the
    // wider raw-error patterns with a log-line exemption.
    func testNoViewShowsRawLocalizedDescription() throws {
        let allowed: Set<String> = ["MobileReadFailure.swift"]
        var offenders: [String] = []
        for source in try IOSSourceTree.swiftSources() where !allowed.contains(source.name) {
            for (n, line) in source.text.split(separator: "\n", omittingEmptySubsequences: false).enumerated()
            where line.contains(".localizedDescription") && !line.trimmingCharacters(in: .whitespaces).hasPrefix("//")
                && !line.contains("mobileChatLog") {
                offenders.append("\(source.name):\(n + 1)")
            }
        }
        XCTAssertEqual(offenders, [])
    }

    func testPairingKeepsTheSpecificInvalidTokenText() {
        XCTAssertEqual(MobileReadFailure.reason(for: APIError.status(401), pairing: true), "Invalid token.")
        XCTAssertEqual(MobileReadFailure.reason(for: APIError.status(401)), MobileReadFailure.words["unauthorized"])
    }
}
