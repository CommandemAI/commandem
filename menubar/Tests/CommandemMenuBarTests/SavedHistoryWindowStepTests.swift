import AppKit
import XCTest
@testable import CommandemMenuBar

/// Pure controller controls use explicitly supplied geometry premises. Native
/// installation and actual scroll qualification are covered separately.
@MainActor final class SavedHistoryWindowStepTests: XCTestCase {
    nonisolated private static func row(_ n: Int) -> [String: Any] {
        ["event":"history_activity","role":"assistant","text":"Owned output", "tool":"Read",
         "historical":true,"source_id":"source-\(n)","record_revision":"revision-\(n)",
         "history_partial":true,"history_activity_kind":n.isMultiple(of:2) ? "tool_call":"tool_output"]
    }
    nonisolated private static func object(_ range: Range<Int>, next: String?) -> [String: Any] {
        var value: [String: Any] = ["schema_version":1,"provider":"codex","account":"default","session":"owned-session",
            "representation":"response_item","source_current":true,"rows":range.map(row),"has_more":next != nil,"body_preview_limited":false,
            "accounting":["lookup_unbounded":true,"lookup_microseconds":0,"source_bytes":1,"metadata_bytes":1,"witness_bytes":1,
                "discovery_bytes":1,"decoded_records":range.count]]
        if let next { value["next_cursor"]=next }; return value
    }
    private actor Reader {
        var cursors: [String] = []
        func read(_ input: HistoryPageFetch.Input) -> HistoryPageFetch.Fetched {
            cursors.append(input.request.before)
            let n=Int(input.request.before) ?? -1
            guard (0..<3).contains(n) else {
                return .init(input:input,capture:.refused(.invalidRequest),decoded:nil,decodeRejected:false,originCancelled:false)
            }
            do {
                let high=1200-n*400
                let data=try JSONSerialization.data(withJSONObject:["schema_version":1,"history_page":SavedHistoryWindowStepTests.object((high-400)..<high,next:n<2 ? String(n+1):nil)])
                let decoded=try HistoryPageWire.decode(data,exitCode:0,expected:.init(account:"default",session:"owned-session",representation:"response_item",before:input.request.before))
                return .init(input:input,capture:.init(output:data,exitCode:0,failure:nil,trigger:nil,launched:false,childTerminated:false,descriptorsClosed:true),decoded:decoded,decodeRejected:false,originCancelled:false)
            } catch { return .init(input:input,capture:.refused(.read),decoded:nil,decodeRejected:true,originCancelled:false) }
        }
    }
    @MainActor private final class Fixture {
        let scope=HistoryPageStore.Scope(chatObject:UUID(),commandemIdentity:"owned-cli",project:"owned-project",workbench:false,provider:"codex",account:"default",session:"owned-session",chatGeneration:1,presentationGeneration:1)
        let reader=Reader()
        var current: HistoryPageStore.Scope?
        var native: HistoryReadingWindow.Token?
        var pins=Set<UUID>()
        var value: ChatHistoryPaging!
        var initial: [UUID: CommandemChat.ChatMessage]=[:]
        var cachedIDs: [UUID]=[]
        var cachedRevisions: [String]=[]
        var projection: TranscriptDoc.SourceProjection?
        init() throws {
            current=scope
            let wire=try JSONDecoder().decode([HistoryPageWire.Row].self,from:JSONSerialization.data(withJSONObject:(1200..<1600).map(SavedHistoryWindowStepTests.row)))
            let messages=try ChatHistoryRows.messages(wire,preserving:[])
            initial=Dictionary(uniqueKeysWithValues:messages.map { ($0.id,$0) })
            let reader=self.reader
            value=ChatHistoryPaging(currentScope:{[weak self] in self?.current}, currentViewport:{[weak self] in self?.frame()},
                currentViewportToken:{[weak self] in self?.native}, rowCost:{_ in 100},
                preparePublication:{ viewport,ids,_ in
                    viewport.window.visibleIDs.union(viewport.window.requiredCoverageIDs).union(viewport.window.protectedIDs).isSubset(of:Set(ids))
                },finishIntent:{},invalidateNavigation:{},reader:{await reader.read($0)})
            var metadataObject=SavedHistoryWindowStepTests.object(0..<0,next:"0")
            metadataObject["rows"]=[]
            let metadata=try JSONDecoder().decode(ChatHistoryPageMetadata.self,from:JSONSerialization.data(withJSONObject:metadataObject))
            try value.install(scope:scope,canonicalWireRows:wire,exactSourceIDexistingMessages:Dictionary(uniqueKeysWithValues:messages.map { ($0.sourceID,$0.id) }),metadata:metadata,executable:"/owned/never-run")
            try value.beginBrowsing(currentIDs:messages.map(\.id)); native=value.batch.token
        }
        func frame() -> ChatHistoryPaging.Viewport? {
            guard let native,!value.batch.windowIDs.isEmpty else {return nil}
            let batch=value.batch
            let versions=batch.paintedRows.map { $0.source.sourceID+":"+$0.source.revision }
            if cachedIDs != batch.windowIDs || cachedRevisions != versions {
                let cached=Dictionary(uniqueKeysWithValues:batch.paintedRows.map { ($0.id,$0) })
                let messages=batch.windowIDs.compactMap { id -> CommandemChat.ChatMessage? in
                    if let row=cached[id], let wire=try? JSONDecoder().decode(HistoryPageWire.Row.self,from:row.source.payload) {
                        return try? ChatHistoryRows.message(wire,preserving:id)
                    }
                    return initial[id]
                }
                guard messages.count==batch.windowIDs.count else {return nil}
                projection=TranscriptDoc.buildWithRanges(messages,style:.init(bodySize:13,designName:"System"),newMarker:nil).sourceProjection
                cachedIDs=batch.windowIDs;cachedRevisions=versions
            }
            guard let projection,let anchor=projection.orderedPaintedRepresentativeIDs.first else {return nil}
            let visible=Set(projection.orderedPaintedRepresentativeIDs)
            let evidence=HistoryReadingWindow.Evidence(token:native,currentIDs:batch.windowIDs,anchorID:anchor,visibleIDs:visible,
                requiredCoverageIDs:visible,protectedIDs:pins,provenAboveViewport:[],provenBelowViewport:[],coverageComplete:true,sourceProjection:projection)
            return .init(window:evidence,cacheProvenBelowViewport:[],placement:.sequentialSourceBlocks)
        }
        func sourceIDs(_ ids: [UUID]) -> [String] {
            let painted=Dictionary(uniqueKeysWithValues:value.batch.paintedRows.map { ($0.id,$0.source.sourceID) })
            return ids.compactMap { painted[$0] ?? initial[$0]?.sourceID }
        }
        func settle() {
            native=value.batch.token
            if value.batch.restorePending {value.restored(token:value.batch.token,preserves:true)}
        }
        func firstPage() async throws {
            value.older();await value.waitForPendingRead();settle()
            XCTAssertEqual(value.batch.windowIDs.count,800,"INSTRUMENT_INVALID: qualified first page must establish two compact parts")
            let actualCursors=await reader.cursors
            XCTAssertEqual(actualCursors,["0"])
        }
    }
    func testExplicitOlderStepFreesTheNextPageWithoutClaimingPreservation() async throws {
        let f=try Fixture();defer{f.value.retire()};try await f.firstPage()
        for cursor in ["1","2"] {
            let before=f.value.batch.token
            let oldCache=f.value.batch.cachedRows
            let readCount=await f.reader.cursors.count
            f.value.older();await f.value.waitForPendingRead()
            XCTAssertNotEqual(f.value.batch.token.presentation,before.presentation,"COMPACT_ALL_VISIBLE_WINDOW_STUCK")
            XCTAssertNil(f.value.batch.anchorID,"Explicit navigation must not claim old-anchor preservation")
            XCTAssertFalse(f.value.batch.restorePending)
            XCTAssertEqual(f.value.batch.windowIDs.count,400)
            let stepLow=cursor=="1" ? 800:400
            XCTAssertTrue(f.sourceIDs(f.value.batch.windowIDs)==(stepLow..<(stepLow+400)).map { "source-\($0)" },"Step must open the oldest whole source unit")
            XCTAssertTrue(f.value.batch.cachedRows==oldCache,"Step changes presentation only")
            let actualCount=await f.reader.cursors.count
            XCTAssertEqual(actualCount,readCount,"One intent must not also read")
            f.settle();f.value.older();await f.value.waitForPendingRead();f.settle()
            let cursors=await f.reader.cursors
            XCTAssertEqual(cursors.last,cursor)
            XCTAssertEqual(f.value.batch.windowIDs.count,800)
            let low=cursor=="1" ? 400:0
            XCTAssertTrue(f.value.batch.cachedRows.map { $0.source.sourceID }==(low..<(low+800)).map { "source-\($0)" },"Fresh older source range must be retained exactly")
            XCTAssertTrue(f.value.batch.windowIDs==f.value.batch.cachedRows.map(\.id),"The shown range must include the fresh older fragment")
            XCTAssertLessThanOrEqual(f.value.batch.cachedRows.count,800)
            XCTAssertLessThanOrEqual(f.value.batch.retainedBytes,4*1024*1024)
        }
        XCTAssertEqual(f.value.batch.availability,.end)
        XCTAssertTrue(f.value.batch.hasUnloadedAfter,"Evicting newer cache must expose its gap")
        let before=f.value.batch.windowIDs;f.value.newer();XCTAssertTrue(f.value.batch.windowIDs==before,"Newer cannot invent rows across an unloaded gap")
        f.value.jumpLatest();XCTAssertFalse(f.value.batch.browsing)
    }
    /// Owner report 2026-11-17 (Codex chats cannot scroll up): scrolling while a
    /// read was in flight advanced the interaction epoch, and the finished page
    /// was discarded as stale, so each attempt needed a fresh scroll-end.
    func testAPageThatFinishesAfterMoreScrollingStillInstallsFromOneRead() async throws {
        let f=try Fixture();defer{f.value.retire()}
        f.value.older()
        let t=try XCTUnwrap(f.native)
        f.native = HistoryReadingWindow.Token(presentation: t.presentation, publication: t.publication, interaction: t.interaction &+ 1) // the owner keeps scrolling
        await f.value.waitForPendingRead();f.settle()
        XCTAssertNotEqual(f.value.batch.status,.viewportRequired,"a completed read must not be discarded for scrolling")
        XCTAssertEqual(f.value.batch.windowIDs.count,800,"the older page installed")
        let cursors=await f.reader.cursors
        XCTAssertEqual(cursors,["0"],"exactly one read for the page")
    }
    // Reading memo: the place survives a tab switch and is rebuilt by re-reading.
    private func readTwoPages(_ f: Fixture) async throws {
        try await f.firstPage()
        f.value.older(); await f.value.waitForPendingRead(); f.settle() // explicit step
        f.value.older(); await f.value.waitForPendingRead(); f.settle() // read "1"
    }

    func testTheReadingPlaceSurvivesATabSwitchAndRefetchReachesIt() async throws {
        let a = try Fixture(); defer { a.value.retire() }
        try await readTwoPages(a)
        let memo = try XCTUnwrap(a.value.readingMemo(), "a reader who scrolled up has a place")
        XCTAssertEqual(memo.reads, 2)
        a.value.retire() // the tab switch tears the pager down
        XCTAssertNil(a.value.readingMemo(), "a retired pager remembers nothing itself; the memo was taken first")
        let b = try Fixture(); defer { b.value.retire() }
        let loaded = await b.value.resume(memo, pageCap: 8, afterEachRead: { b.settle() })
        XCTAssertEqual(loaded, 2)
        let cursors = await b.reader.cursors
        XCTAssertEqual(cursors, ["0", "1"], "refetch reads exactly up to the remembered depth")
    }

    func testASourceChangeDiscardsTheMemo() async throws {
        let a = try Fixture(); defer { a.value.retire() }
        try await readTwoPages(a)
        let memo = try XCTUnwrap(a.value.readingMemo())
        let b = try Fixture(); defer { b.value.retire() }
        let other = HistoryPageStore.Scope(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project",
            workbench: false, provider: "codex", account: "default", session: "another-session",
            chatGeneration: 1, presentationGeneration: 1)
        b.current = other
        let loaded = await b.value.resume(memo, pageCap: 8, afterEachRead: { b.settle() })
        XCTAssertEqual(loaded, 0)
        let cursors = await b.reader.cursors
        XCTAssertTrue(cursors.isEmpty, "a different session never reads on the old memo")
    }

    func testRefetchIsBoundedByThePageCap() async throws {
        let a = try Fixture(); defer { a.value.retire() }
        try await readTwoPages(a)
        let memo = try XCTUnwrap(a.value.readingMemo())
        let b = try Fixture(); defer { b.value.retire() }
        let loaded = await b.value.resume(memo, pageCap: 1, afterEachRead: { b.settle() })
        XCTAssertLessThanOrEqual(loaded, 1)
        let cursors = await b.reader.cursors
        XCTAssertLessThanOrEqual(cursors.count, 1, "returning never reads past the cap")
    }

    func testSelectionPreventsAnExplicitWindowStepAndSourceRead() async throws {
        let f=try Fixture();defer{f.value.retire()};try await f.firstPage()
        let before=f.value.batch.token;f.pins=[try XCTUnwrap(f.value.batch.windowIDs.last)]
        f.value.older();await f.value.waitForPendingRead()
        XCTAssertEqual(f.value.batch.token.presentation,before.presentation)
        XCTAssertEqual(f.value.batch.windowIDs.count,800)
        let cursors=await f.reader.cursors
        XCTAssertEqual(cursors,["0"],"Pinned source must not be evicted or bypassed")
    }
}
