import XCTest
@testable import CommandemMenuBar

/// Thread-safe fake `commandem` runner: records every argv and answers from
/// a closure, so no real CLI is spawned.
final class FakeQuickRunner: @unchecked Sendable {
    private let lock = NSLock()
    private var _calls: [[String]] = []
    var handler: @Sendable ([String]) async -> Data?
    init(_ handler: @escaping @Sendable ([String]) async -> Data?) { self.handler = handler }
    var calls: [[String]] { lock.lock(); defer { lock.unlock() }; return _calls }
    var runner: QuickActionsModel.Runner {
        { [self] args in
            lock.lock(); _calls.append(args); lock.unlock()
            return await handler(args)
        }
    }
}

private func payloadJSON(cache: String = "live", cachedAt: String? = nil, freq: [String] = [],
                         pinned: [String]? = [], extra: String = "") -> Data {
    func sec(_ items: String) -> String { #"{"status":"ok","items":[\#(items)]}"# }
    let f = freq.map { #"{"text":"\#($0)","id":"freq:\#($0)","pinned":false}"# }.joined(separator: ",")
    let pinnedPart = pinned.map { ids in
        let items = ids.map { #"{"id":"freq:\#($0)","section":"frequent","title":"\#($0)","text":"\#($0)"}"# }.joined(separator: ",")
        return #","pinned":\#(sec(items))"#
    } ?? ""
    let at = cachedAt.map { #","cached_at":"\#($0)""# } ?? ""
    return Data(#"{"quick":{"project":"P","cache":"\#(cache)"\#(at)\#(pinnedPart),"frequent":\#(sec(f)),"saved":\#(sec("")),"scripts":\#(sec("")),"context":\#(sec(""))\#(extra)}}"#.utf8)
}

@MainActor
final class QuickActionsModelTests: XCTestCase {
    private func model(_ fake: FakeQuickRunner) -> QuickActionsModel {
        QuickActionsModel(runner: fake.runner, cache: QuickActionsCache())
    }

    func testCachedRowsShownBeforeFullCallFinishes() async {
        let gate = AsyncStream<Void>.makeStream()
        let fake = FakeQuickRunner { args in
            if args.contains("--cached") { return payloadJSON(cache: "cached", cachedAt: "2026-11-04T10:00:00Z", freq: ["old"]) }
            for await _ in gate.stream { break }
            return payloadJSON(freq: ["new"])
        }
        let m = model(fake)
        let task = Task { await m.open(project: "P", agent: "claude", profile: "work") }
        // Wait until the cached rows land while the full call is still gated.
        for _ in 0..<200 where m.payload == nil { try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["old"])
        XCTAssertTrue(m.isLoading, "full call still running")
        XCTAssertNotNil(m.staleLabel)
        gate.continuation.yield(); gate.continuation.finish()
        await task.value
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["new"])
        XCTAssertNil(m.staleLabel)
        let calls = fake.calls
        XCTAssertEqual(calls.count, 2)
        XCTAssertTrue(calls[0].contains("--cached"), "cached read comes first")
        XCTAssertFalse(calls[1].contains("--cached"))
        XCTAssertEqual(Array(calls[1].dropFirst(2).prefix(4)), ["--agent", "claude", "--profile", "work"])
    }

    /// The real scenario: the user selects a row while the CACHED rows are on
    /// screen, then the full call lands and swaps the rows in place.
    private func swapSelection(selected: String, fresh: [String]) async -> (String?, [String]) {
        let gate = AsyncStream<Void>.makeStream()
        let fake = FakeQuickRunner { args in
            if args.contains("--cached") { return payloadJSON(cache: "cached", freq: ["a", "b"]) }
            for await _ in gate.stream { break }
            return payloadJSON(freq: fresh)
        }
        let m = model(fake)
        let task = Task { await m.open(project: "P", agent: "claude", profile: "") }
        for _ in 0..<200 where m.payload == nil { try? await Task.sleep(nanoseconds: 5_000_000) }
        m.selectedID = selected
        gate.continuation.yield(); gate.continuation.finish()
        await task.value
        return (m.selectedID, m.payload?.frequent.items.map(\.id) ?? [])
    }

    func testSwapKeepsSelectionWhenRowSurvives() async {
        let (sel, ids) = await swapSelection(selected: "freq:b", fresh: ["b", "c"])
        XCTAssertEqual(ids, ["freq:b", "freq:c"])
        XCTAssertEqual(sel, "freq:b", "row survives the swap, selection kept")
    }

    func testSwapClearsSelectionWhenRowVanishes() async {
        let (sel, ids) = await swapSelection(selected: "freq:a", fresh: ["c"])
        XCTAssertEqual(ids, ["freq:c"])
        XCTAssertNil(sel, "selected row vanished")
    }

    func testRefreshFailureKeepsRowsWithQuietNote() async {
        let fake = FakeQuickRunner { args in
            args.contains("--cached") ? payloadJSON(cache: "cached", freq: ["keep"]) : nil
        }
        let m = model(fake)
        await m.open(project: "P", agent: "claude", profile: "")
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["keep"])
        XCTAssertEqual(m.note, "Couldn't refresh. Showing earlier results.")
        XCTAssertNil(m.loadError)
    }

    func testEmptyCacheShowsPinsAndLoadingUntilFullCall() async {
        let gate = AsyncStream<Void>.makeStream()
        let fake = FakeQuickRunner { args in
            if args.contains("--cached") { return payloadJSON(cache: "empty", pinned: ["p1"]) }
            for await _ in gate.stream { break }
            return payloadJSON(freq: ["x"], pinned: ["p1"])
        }
        let m = model(fake)
        let task = Task { await m.open(project: "P", agent: "claude", profile: "") }
        for _ in 0..<200 where m.payload == nil { try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(m.payload?.pinned?.items.map(\.id), ["freq:p1"])
        XCTAssertTrue(m.showsLoading)
        gate.continuation.yield(); gate.continuation.finish()
        await task.value
        XCTAssertFalse(m.showsLoading)
    }

    func testPinToggleIsOptimisticAndRollsBackOnFailure() async {
        let fake = FakeQuickRunner { args in
            if args.contains("--pin") || args.contains("--unpin") { return nil }
            return payloadJSON(freq: ["a"], pinned: [])
        }
        let m = model(fake)
        await m.open(project: "P", agent: "", profile: "")
        XCTAssertEqual(m.payload?.isPinned("freq:a"), false)
        await m.togglePin(id: "freq:a")
        XCTAssertEqual(m.payload?.isPinned("freq:a"), false, "rolled back")
        XCTAssertEqual(m.payload?.frequent.items.first?.pinned, false)
        XCTAssertEqual(m.note, "Couldn't update the pin.")
        XCTAssertTrue(fake.calls.contains(["quick", "P", "--pin", "freq:a", "--json"]))
        XCTAssertTrue(m.pendingPins.isEmpty)
    }

    func testPinToggleSuccessAndOptimisticVisibleDuringCall() async {
        let gate = AsyncStream<Void>.makeStream()
        let fake = FakeQuickRunner { args in
            if args.contains("--pin") { for await _ in gate.stream { break }; return Data("{}".utf8) }
            return payloadJSON(freq: ["a"], pinned: [])
        }
        let m = model(fake)
        await m.open(project: "P", agent: "", profile: "")
        let t = Task { await m.togglePin(id: "freq:a") }
        for _ in 0..<200 where m.payload?.isPinned("freq:a") != true { try? await Task.sleep(nanoseconds: 5_000_000) }
        XCTAssertEqual(m.payload?.isPinned("freq:a"), true, "optimistic before the CLI answers")
        gate.continuation.yield(); gate.continuation.finish()
        await t.value
        XCTAssertEqual(m.payload?.isPinned("freq:a"), true)
        XCTAssertNil(m.note)
    }

    func testOldBinaryFallsBackToFullFlagFreeCall() async {
        // An old commandem rejects --cached/--agent (nonzero exit) and
        // returns the original payload with none of the new fields.
        let old = Data(#"{"quick":{"project":"P","frequent":{"status":"ok","items":[{"text":"hello"}]},"saved":{"status":"empty","items":[]},"scripts":{"status":"empty","items":[]},"context":{"status":"empty","items":[]}}}"#.utf8)
        let fake = FakeQuickRunner { args in
            (args.contains("--cached") || args.contains("--agent")) ? nil : old
        }
        let m = model(fake)
        await m.open(project: "P", agent: "claude", profile: "work")
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["hello"])
        XCTAssertEqual(m.payload?.frequent.items.first?.id, "hello", "falls back to text id")
        XCTAssertNil(m.payload?.pinned, "no pin controls on an old binary")
        XCTAssertEqual(fake.calls.last, ["quick", "P", "--json"])
        XCTAssertNil(m.loadError)
        await m.togglePin(id: "hello")   // no-op, must not call the CLI
        XCTAssertFalse(fake.calls.contains { $0.contains("--pin") })
    }

    func testCacheKeyedByProjectAgentProfile() async {
        let cache = QuickActionsCache()
        let fake = FakeQuickRunner { args in
            args.contains("--cached") ? payloadJSON(cache: "empty")
                : payloadJSON(freq: [args.contains("codex") ? "codexrow" : "clauderow"])
        }
        let m = QuickActionsModel(runner: fake.runner, cache: cache)
        await m.open(project: "P", agent: "claude", profile: "default")
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["clauderow"])
        await m.open(project: "P", agent: "codex", profile: "default")
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["codexrow"], "other loadout is not served from the claude entry")
        let before = fake.calls.count
        await m.open(project: "P", agent: "claude", profile: "default")   // within TTL
        XCTAssertEqual(fake.calls.count, before, "same key hits the 20s memory cache")
        XCTAssertEqual(m.payload?.frequent.items.map(\.text), ["clauderow"])
        XCTAssertNotEqual(QuickActionsCache.key(project: "P", agent: "claude", profile: "a"),
                          QuickActionsCache.key(project: "P", agent: "claude", profile: "b"))
    }

    func testCachedContextOnlyInsertableWhenHeadKnownUnchangedAndYoung() throws {
        func payload(_ extra: String) throws -> QuickActionsPayload {
            try JSONDecoder().decode(QuickActionsEnvelope.self, from: payloadJSON(
                cache: extra.isEmpty ? "live" : "cached", extra: extra)).quick
        }
        XCTAssertTrue(try payload("").contextInsertable, "live data is insertable")
        XCTAssertTrue(try payload(#","age_seconds":30,"head_changed":false"#).contextInsertable)
        XCTAssertFalse(try payload(#","age_seconds":30,"head_changed":true"#).contextInsertable)
        XCTAssertFalse(try payload(#","age_seconds":30"#).contextInsertable, "head_changed absent")
        XCTAssertFalse(try payload(#","age_seconds":9000,"head_changed":false"#).contextInsertable, "old")
    }

    func testPinRecoveredAndRejectedNotesAreShown() throws {
        func note(_ pinnedJSON: String) throws -> String? {
            let json = #"{"quick":{"project":"P","pinned":\#(pinnedJSON),"frequent":{"status":"ok","items":[]},"saved":{"status":"ok","items":[]},"scripts":{"status":"ok","items":[]},"context":{"status":"ok","items":[]}}}"#
            return try JSONDecoder().decode(QuickActionsEnvelope.self, from: Data(json.utf8)).quick.pinNote
        }
        XCTAssertEqual(try note(#"{"status":"empty","items":[],"recovered":true,"reason":"pin file was corrupt"}"#),
                       "Pins were reset: pin file was corrupt")
        XCTAssertEqual(try note(#"{"status":"empty","items":[],"rejected":true,"reason":"different folder"}"#),
                       "Pins were ignored: different folder")
        XCTAssertNil(try note(#"{"status":"ok","items":[]}"#))
    }

    func testWithheldFrequentDecodesWithoutText() throws {
        let json = #"{"quick":{"project":"P","cache":"cached","age_seconds":5,"head_changed":false,"frequent":{"status":"unavailable","reason":"not cached: project classification is restricted","items":[]},"saved":{"status":"ok","items":[]},"scripts":{"status":"ok","items":[]},"context":{"status":"unavailable","reason":"not cached: project classification is restricted","items":[]}}}"#
        let p = try JSONDecoder().decode(QuickActionsEnvelope.self, from: Data(json.utf8)).quick
        XCTAssertEqual(p.frequent.status, "unavailable")
        XCTAssertTrue(p.frequent.items.isEmpty)
        XCTAssertNotNil(p.frequent.reason)
    }

    func testUpdatedLabel() {
        let now = ISO8601DateFormatter().date(from: "2026-11-04T10:03:10Z")!
        XCTAssertEqual(quickActionsUpdatedLabel(cachedAt: "2026-11-04T10:00:00Z", now: now), "Updated 3m ago")
        XCTAssertNil(quickActionsUpdatedLabel(cachedAt: "junk", now: now))
    }
}
