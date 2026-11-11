import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedHistoryRawCapacityTests: XCTestCase {
    private func bytes(_ count: Int) throws -> Data {
        let rows: [[String: Any]] = (0..<count).map { index in
            ["event":"history_activity","role":"assistant","text":"Owned source record", "historical":true,
                "source_id":"owned-\(index)","record_revision":"revision-\(index)","history_partial":true,"history_activity_kind":"tool_output"]
        }
        return try JSONSerialization.data(withJSONObject: ["schema_version":1,"history_page":[
            "schema_version":1,"provider":"codex","account":"default","session":"owned-session","representation":"response_item",
            "source_current":true,"rows":rows,"has_more":true,"next_cursor":"next","body_preview_limited":false,"limits":[],
            "accounting":["lookup_unbounded":true,"lookup_microseconds":0,"source_bytes":1,"metadata_bytes":1,
                "witness_bytes":1,"discovery_bytes":1,"decoded_records":count]]])
    }
    private var expected: HistoryPageWire.Expected { .init(account:"default",session:"owned-session",representation:"response_item",before:"before") }
    private func scope() -> HistoryPageStore.Scope {
        .init(chatObject:UUID(),commandemIdentity:"owned-cli",project:"owned-project",workbench:false,provider:"codex",account:"default",session:"owned-session",chatGeneration:1,presentationGeneration:1)
    }
    private func rows(_ range: Range<Int>) -> [HistoryPageStore.SourceRow] {
        range.map { .init(sourceID:"owned-\($0)",revision:"revision-\($0)",payload:Data("owned".utf8),bodyTruncated:false) }
    }
    func testRealWireDecoderAdmitsFourHundredRawSourceRows() throws {
        do {
            guard case .page(let page) = try HistoryPageWire.decode(bytes(400),exitCode:0,expected:expected) else {
                return XCTFail("SOURCE400_WIRE_NOT_A_PAGE")
            }
            XCTAssertEqual(page.typedRows.count,400)
            XCTAssertEqual(page.storePage.rows.map(\.sourceID),(0..<400).map { "owned-\($0)" })
        } catch { XCTFail("SOURCE400_WIRE_REFUSED: \(error)") }
    }
    func testTwoFourHundredPagesRetainEightHundredExactRawIdentities() throws {
        var store=HistoryPageStore();let bound=scope()
        try store.bind(bound,latest:[],metadata:.init(hasMore:true,nextCursor:"before",limitation:nil))
        guard let first=store.begin() else { return XCTFail("INSTRUMENT_INVALID: initial request missing") }
        guard case .adopted = store.complete(first,currentScope:bound,
            page:.init(rows:rows(400..<800),metadata:.init(hasMore:true,nextCursor:"second",limitation:nil)),anchorID:nil) else {
            return XCTFail("SOURCE400_STORE_REFUSED")
        }
        let anchor=try XCTUnwrap(store.rows.first?.id)
        guard let second=store.begin() else { return XCTFail("INSTRUMENT_INVALID: second request missing") }
        guard case .adopted = store.complete(second,currentScope:bound,
            page:.init(rows:rows(0..<400),metadata:.init(hasMore:true,nextCursor:"third",limitation:nil)),anchorID:anchor) else {
            return XCTFail("SOURCE800_STORE_REFUSED")
        }
        XCTAssertEqual(store.rows.count,800)
        XCTAssertEqual(Set(store.rows.map(\.id)).count,800)
        XCTAssertEqual(store.rows.map { $0.source.sourceID },(0..<800).map { "owned-\($0)" })
        XCTAssertLessThanOrEqual(store.residentBytes,4*1024*1024)
    }
    func testRawFourHundredOneAndEightHundredOneStillRefuseWithoutEvictionProof() throws {
        XCTAssertThrowsError(try HistoryPageWire.decode(bytes(401),exitCode:0,expected:expected))
        var store=HistoryPageStore();let bound=scope()
        try store.bind(bound,latest:[],metadata:.init(hasMore:true,nextCursor:"before",limitation:nil))
        let request=try XCTUnwrap(store.begin())
        guard case .rejected(.retentionLimit)=store.complete(request,currentScope:bound,
            page:.init(rows:rows(0..<801),metadata:.init(hasMore:true,nextCursor:"next",limitation:nil)),anchorID:nil) else {
            return XCTFail("SOURCE801_STORE_CAP_WIDENED")
        }
        XCTAssertTrue(store.rows.isEmpty)
    }
}
