import XCTest
@testable import CommandemMenuBar

// The Mac shell words a failure the same way web, iOS and Android do: the
// plain words in contract/vocab.json read_failure_*, never Foundation
// boilerplate such as "The operation couldn't be completed. (NSPOSIXErrorDomain
// error 2.)" or "JSON decode: ...". UserErrorText.describe is the one mapper.
final class UserErrorTextTests: XCTestCase {
    private struct Vocab: Decodable {
        let read_failure_kinds: [String]
        let read_failure_words: [String: String]
    }

    private func vocab() throws -> Vocab {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        return try JSONDecoder().decode(Vocab.self, from: Data(contentsOf: url))
    }

    func testKindsAndWordsAreTheVocab() throws {
        let v = try vocab()
        XCTAssertEqual(UserErrorText.Kind.allCases.map(\.rawValue), v.read_failure_kinds)
        XCTAssertEqual(UserErrorText.words, v.read_failure_words)
    }

    func testURLErrorsUseTheSharedWords() {
        XCTAssertEqual(UserErrorText.describe(URLError(.notConnectedToInternet), fallback: "Could not load."),
                       "Could not load. " + UserErrorText.words["offline"]!)
        XCTAssertEqual(UserErrorText.describe(URLError(.timedOut), fallback: "Could not load."),
                       "Could not load. " + UserErrorText.words["timeout"]!)
    }

    func testFileErrorsGetAPlainReasonWithNoDomainOrCode() {
        let posix = UserErrorText.describe(POSIXError(.ENOENT), fallback: "Could not open the file.")
        XCTAssertEqual(posix, "Could not open the file. The file was not found.")
        let perm = UserErrorText.describe(CocoaError(.fileWriteNoPermission), fallback: "Could not save.")
        XCTAssertEqual(perm, "Could not save. Permission was denied.")
        let full = UserErrorText.describe(CocoaError(.fileWriteOutOfSpace), fallback: "Could not save.")
        XCTAssertEqual(full, "Could not save. The disk is full.")
        for text in [posix, perm, full] {
            XCTAssertFalse(text.contains("NSPOSIXErrorDomain") || text.contains("NSCocoaErrorDomain") || text.contains("error 2"), text)
        }
    }

    func testDecodingErrorsNeverShowDecoderJargon() {
        let err = DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "bad"))
        XCTAssertEqual(UserErrorText.describe(err, fallback: "Could not read search results. Try again."),
                       "Could not read search results. Try again.")
    }

    func testAnAppErrorWithItsOwnTextKeepsItAndABareErrorUsesTheFallback() {
        struct Own: LocalizedError { var errorDescription: String? { "The brief is locked." } }
        struct Bare: Error {}
        XCTAssertEqual(UserErrorText.describe(Own(), fallback: "Could not save."), "Could not save. The brief is locked.")
        XCTAssertEqual(UserErrorText.describe(Bare(), fallback: "Could not save."), "Could not save.")
    }

    func testNoDashInAnyWord() {
        for (_, w) in UserErrorText.words { XCTAssertFalse(w.contains("\u{2014}") || w.contains("\u{2013}"), w) }
    }

    // The areas the audit named show no raw localizedDescription to the owner;
    // NSLog lines may keep it for the log.
    func testNamedAreasDoNotShowRawLocalizedDescription() throws {
        var dir = URL(fileURLWithPath: #filePath)
        for _ in 0..<3 { dir.deleteLastPathComponent() }
        dir.appendPathComponent("Sources/CommandemMenuBar")
        let files = ["CommandemSearch", "CommandemChat", "CommandemLog", "CommandemShell", "CommandemFiles",
                     "CommandemPanes", "ConflictResolveSheet", "CommandemWindow", "AddProjectDialog",
                     "BriefDialog", "CollaborationAdaptersPanel", "CommandemApp"]
        var offenders: [String] = []
        for name in files {
            let text = try String(contentsOf: dir.appendingPathComponent(name + ".swift"), encoding: .utf8)
            for (n, line) in text.split(separator: "\n", omittingEmptySubsequences: false).enumerated()
            where line.contains(".localizedDescription") && !line.contains("NSLog") {
                offenders.append("\(name).swift:\(n + 1)")
            }
        }
        XCTAssertEqual(offenders, [])
    }
}
