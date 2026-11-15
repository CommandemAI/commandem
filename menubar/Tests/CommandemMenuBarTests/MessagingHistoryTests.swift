import XCTest
@testable import CommandemMenuBar

final class MessagingHistoryTests: XCTestCase {
    private func report(_ entries: [MessagingHistory.Entry], privacy: String = "standard", bodies: Bool = false) -> MessagingHistory.Report {
        .init(schema_version: 1, scope: "Demo", entries: entries, coverage: [], omitted: 0,
              privacy: "fixture", privacy_mode: privacy, bodies_included: bodies, content_notice: "unverified", limits: [])
    }
    private func entry(stage: String = "delivered", body: String? = nil, store: String = "announce_receipts/safe.json", recordID: String = "safe") -> MessagingHistory.Entry {
        .init(id: "announce:safe:" + stage, record_id: recordID, source: "announce", project: "Demo", from: "codex", to: "claude",
              at: "2026-10-04T12:00:00Z", stage: stage, summary: "Delivery observed", store: store, reply_to: nil,
              link_status: "not_recorded", body: body, body_truncated: false, acknowledgement: false)
    }
    func testDeliveredRowDoesNotInventAcknowledgement() {
        let text = String(MessagingHistory.doc(report([entry()])).characters)
        XCTAssertTrue(text.contains("Handed to lane; acceptance unconfirmed"))
        XCTAssertFalse(text.contains("ACK"))
        XCTAssertFalse(text.contains("acknowledged"))
        XCTAssertTrue(text.contains("not recorded"))
    }
    func testExplicitAndLegacyClaimsHaveDifferentVisibleLabels() {
        let text = String(MessagingHistory.doc(MessagingHistory.fixture).characters)
        XCTAssertTrue(text.contains("Explicit ACK recorded"))
        XCTAssertTrue(text.contains("Unlinked ACK claim"))
        XCTAssertTrue(text.contains("Reply reference: board:probe"))
    }
    func testBodyRequiresUserChoiceAndStandardWirePosture() {
        let e = entry(body: "PRIVATE BODY")
        XCTAssertFalse(String(MessagingHistory.doc(report([e], bodies: true)).characters).contains("PRIVATE BODY"))
        XCTAssertTrue(String(MessagingHistory.doc(report([e], bodies: true), showBodies: true).characters).contains("PRIVATE BODY"))
        for mode in ["strict", "incognito", "unknown"] {
            XCTAssertFalse(String(MessagingHistory.doc(report([e], privacy: mode, bodies: true), showBodies: true).characters).contains("PRIVATE BODY"))
        }
    }
    func testProjectionMustMatchCurrentProjectAndPrivacy() {
        XCTAssertTrue(MessagingHistory.accepts(report([]), project: "Demo", privacy: .standard))
        XCTAssertFalse(MessagingHistory.accepts(report([]), project: "Other", privacy: .standard))
        XCTAssertFalse(MessagingHistory.accepts(report([]), project: "Demo", privacy: .strict))
        XCTAssertTrue(MessagingHistory.accepts(report([], privacy: "strict"), project: "Demo", privacy: .strict))
        XCTAssertFalse(MessagingHistory.accepts(report([entry(body: "private")], privacy: "strict"), project: "Demo", privacy: .strict))
        XCTAssertFalse(MessagingHistory.accepts(report([entry()], privacy: "incognito"), project: "Demo", privacy: .incognito))
        XCTAssertTrue(MessagingHistory.accepts(report([], privacy: "incognito"), project: "Demo", privacy: .incognito))
    }
    func testExactRecordReferencesRoundTripAndRejectOtherSchemes() throws {
        let id = "board:opaque id+&=#/?"
        let url = try XCTUnwrap(MessagingHistory.recordURL(id))
        XCTAssertEqual(MessagingHistory.selectedID(url), id)
        XCTAssertNil(MessagingHistory.selectedID(try XCTUnwrap(URL(string: "https://example.invalid/?id=board:opaque"))))
    }
    func testSourceLinksCannotEscapeCanonicalStores() {
        let root = URL(fileURLWithPath: "/tmp/fixture")
        XCTAssertEqual(MessagingHistory.sourceURL(entry(), root: root)?.path, "/tmp/fixture/announce_receipts/safe.json")
        XCTAssertNil(MessagingHistory.sourceURL(entry(store: "../../private.json"), root: root))
        XCTAssertNil(MessagingHistory.sourceURL(entry(recordID: "../private"), root: root))
        XCTAssertNil(MessagingHistory.sourceURL(entry(recordID: "safe\n"), root: root))
    }
    func testReadOnlyArgumentsCarryFiltersPrivacyAndLiteralProject() {
        let args = MessagingHistory.arguments(project: "-Project", source: "announce", outcome: "delivered", lane: " codex ", bodies: true, privacy: .strict)
        XCTAssertEqual(Array(args.suffix(2)), ["--", "-Project"])
        XCTAssertTrue(args.contains("--history")); XCTAssertTrue(args.contains("announce"))
        XCTAssertTrue(args.contains("delivered")); XCTAssertTrue(args.contains("codex")); XCTAssertTrue(args.contains("strict"))
        XCTAssertFalse(args.contains("--include-bodies")); XCTAssertFalse(args.contains("--mark-read"))
    }
    func testDocumentHasBoundedBudget() {
        let r = report(Array(repeating: entry(body: String(repeating: "x", count: 4000)), count: 500), bodies: true)
        let text = String(MessagingHistory.doc(r, showBodies: true).characters)
        XCTAssertLessThan(text.count, DisplaySlice.cap + 100)
        XCTAssertTrue(text.contains("display budget"))
    }
    func testCoverageLabelsMissingAndBoundedEvidence() {
        let text = MessagingHistory.coverageText(MessagingHistory.fixture)
        XCTAssertTrue(text.contains("1 invalid")); XCTAssertTrue(text.contains("500"))
        XCTAssertTrue(text.contains("Legacy ACKs"))
    }
    func testDecoderToleratesOptionalFieldsFromOlderProjection() throws {
        let data = Data(#"{"schema_version":1,"scope":"Demo","entries":[],"coverage":[],"omitted":0,"privacy":"metadata","content_notice":"reference","limits":[],"future_field":true}"#.utf8)
        let r = try JSONDecoder().decode(MessagingHistory.Report.self, from: data)
        XCTAssertNil(r.bodies_included); XCTAssertNil(r.privacy_mode)
    }
}
