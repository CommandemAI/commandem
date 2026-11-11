import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedHistoryKnownContinuationTests: XCTestCase {
    private func scope(_ provider: String) -> HistoryPageStore.Scope {
        .init(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project", workbench: false,
            provider: provider, account: "default", session: "owned-session", chatGeneration: 1, presentationGeneration: 1)
    }
    private func object(provider: String, codes: [String], next: String? = "next", current: Bool = true) -> [String: Any] {
        var value: [String: Any] = ["schema_version": 1, "provider": provider, "account": "default", "session": "owned-session",
            "representation": provider == "claude" ? "claude_jsonl" : "response_item", "source_current": current,
            "rows": [], "has_more": true, "body_preview_limited": false,
            "limits": codes.map { ["code": $0, "offset": 1] },
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 0]]
        if let next { value["next_cursor"] = next }
        return value
    }
    func testKnownCodexAndQuotaWarningsRetainExplicitInitialAndPageContinuation() throws {
        for (provider, codes) in [("codex", ["representation_default_unverified"]), ("codex", ["malformed_record", "scan_budget_exhausted"]),
                                  ("codex", ["row_budget_exhausted"]), ("codex", ["scan_time_budget_exhausted"]),
                                  ("claude", ["row_budget_exhausted"]), ("claude", ["scan_time_budget_exhausted"])] {
            let bound = scope(provider)
            let value = object(provider: provider, codes: codes)
            let metadata = try JSONDecoder().decode(ChatHistoryPageMetadata.self, from: JSONSerialization.data(withJSONObject: value))
            var initial = HistoryPageStore()
            let validated = try metadata.validated(account: bound.account, session: bound.session, provider: provider)
            try initial.bind(bound, latest: [], metadata: validated)
            XCTAssertNotNil(validated.limitation, "Preserve warning; do not downgrade it to provenance-only")
            XCTAssertNotNil(initial.begin(), "SAVED_INITIAL_KNOWN_CURSOR_STALLED: \(provider)/\(codes)")
            let bytes = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": value])
            guard case .page(let page) = try HistoryPageWire.decode(bytes, exitCode: 0,
                expected: .init(account: bound.account, session: bound.session, representation: metadata.representation, before: "before", provider: provider)) else {
                return XCTFail("INSTRUMENT_INVALID: page not decoded")
            }
            var endpoint = HistoryPageStore()
            try endpoint.bind(bound, latest: [], metadata: page.storePage.metadata)
            XCTAssertNotNil(page.storePage.metadata.limitation)
            XCTAssertNotNil(endpoint.begin(), "SAVED_PAGE_KNOWN_CURSOR_STALLED: \(provider)/\(codes)")
        }
    }
    func testUnknownMissingChangedAndRepresentationMismatchRemainHard() throws {
        let bound = scope("codex")
        for (codes,next) in [(["future_limit"],"next" as String?), (["scan_budget_exhausted","future_limit"],"next"), (["row_budget_exhausted"],nil)] {
            let metadata = try JSONDecoder().decode(ChatHistoryPageMetadata.self, from: JSONSerialization.data(withJSONObject: object(provider: "codex", codes: codes, next: next)))
            var store = HistoryPageStore()
            try store.bind(bound, latest: [], metadata: metadata.validated(account: bound.account, session: bound.session, provider: bound.provider))
            XCTAssertNil(store.begin())
        }
        for (next,current,representation) in [("same",true,"response_item"),("next",false,"response_item"),("next",true,"event_msg")] {
            let bytes = try JSONSerialization.data(withJSONObject: ["schema_version":1,"history_page":object(provider:"codex",codes:["representation_default_unverified"],next:next,current:current)])
            XCTAssertThrowsError(try HistoryPageWire.decode(bytes,exitCode:0,expected:.init(account:bound.account,session:bound.session,representation:representation,before:"same",provider:"codex")))
        }
    }
    private func proof(_ provider: String) -> HistoryOrderedEviction.Snapshot {
        let bound=scope(provider), row=UUID(), installed=UUID(), run=UUID()
        let token=HistoryReadingWindow.Token(presentation:UUID(),publication:0,interaction:0)
        let request=HistoryPageStore.Request(id:UUID(),scope:bound,storeGeneration:1,before:"before")
        let representation=provider=="claude" ? "claude_jsonl":"response_item"
        let binding=HistoryOrderedEviction.Binding(installed:installed,intentBinding:installed,currentScope:bound,installedScope:bound,
            request:request,inFlight:request,storeGeneration:1,cursor:"before",representation:representation,inputRepresentation:representation,
            executable:"/owned/never-run",inputExecutable:"/owned/never-run",intentRun:run,intentToken:token,cancelled:false)
        let evidence=HistoryReadingWindow.Evidence(token:token,currentIDs:[row],anchorID:row,visibleIDs:[row],requiredCoverageIDs:[row],
            protectedIDs:[],provenAboveViewport:[],provenBelowViewport:[],coverageComplete:true)
        return .init(binding:binding,run:.init(id:run,entries:[.init(id:row,sourceID:"source",revision:"r1",resident:true)],
            continuous:true,hasNewerGap:false,baselineIDs:[],baselineSources:[]),frame:.init(evidence,placement:.sequentialSourceBlocks),nativeToken:token,
            paintedIDs:[row],paintedRevisions:["source":"r1"])
    }
    func testClaudeSourceOrderProofUsesItsPinnedRepresentationAndExactScope() {
        let good=proof("claude")
        if case .failure(let failure)=HistoryOrderedEviction.make(good,incoming:[]) {XCTFail("CLAUDE_ORDER_PROOF_REJECTED: \(failure)")}
        var mismatch=good;mismatch.binding.inputRepresentation="response_item"
        if case .success=HistoryOrderedEviction.make(mismatch,incoming:[]) {XCTFail("Provider representation mismatch admitted")}
        var unmeasured=good;unmeasured.frame.coverageComplete=false
        if case .success=HistoryOrderedEviction.make(unmeasured,incoming:[]) {XCTFail("Unmeasured native frame admitted")}
        let codex=proof("codex")
        if case .failure(let failure)=HistoryOrderedEviction.make(codex,incoming:[]) {XCTFail("Healthy Codex proof regressed: \(failure)")}
    }
}
