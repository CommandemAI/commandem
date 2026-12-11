import XCTest
@testable import Commandem

// Live change notifications: the Connect JSON framing, the 404 mapping, and
// the feed that turns events into refreshes and falls back to polling. The
// feed tests use a fake opener and millisecond timings; nothing touches a
// network.

final class ChangeFrameTests: XCTestCase {
    private func frame(_ json: String, flags: UInt8 = 0) -> Data {
        ConnectFrameDecoder.envelope(Data(json.utf8), flags: flags)
    }

    func testDecodesFramesSplitAcrossReads() throws {
        var decoder = ConnectFrameDecoder()
        let bytes = [UInt8](frame(#"{"ping":{}}"#) + frame(#"{"hello":{"schemaVersion":1,"epoch":"ab"}}"#))
        var frames: [ConnectFrame] = []
        for b in bytes { frames += try decoder.append([b]) }
        XCTAssertEqual(frames.count, 2)
        XCTAssertEqual(try ChangeEventDecoder.event(from: frames[0].payload), .ping)
        XCTAssertEqual(try ChangeEventDecoder.event(from: frames[1].payload), .hello(schemaVersion: 1, epoch: "ab"))
    }

    func testChangedUsesProtojsonNamesAndStringSeq() throws {
        let e = try ChangeEventDecoder.event(from: Data(#"{"changed":{"topic":"TOPIC_NEEDS_YOU","seq":"7"}}"#.utf8))
        XCTAssertEqual(e, .changed(.needsYou, seq: 7))
        XCTAssertNil(try ChangeEventDecoder.event(from: Data(#"{"changed":{"topic":"TOPIC_FUTURE","seq":"1"}}"#.utf8)),
                     "an unknown topic is skipped, not fatal")
    }

    func testEndStreamErrorCarriesTheConnectCode() {
        let err = ChangeEventDecoder.endError(from: Data(#"{"error":{"code":"resource_exhausted","message":"too many"}}"#.utf8))
        XCTAssertEqual(err, .remote(code: "resource_exhausted", message: "too many"))
        XCTAssertEqual(ChangeEventDecoder.endError(from: Data("{}".utf8)), .endedByServer)
    }

    func testOversizeLengthIsRefused() {
        var decoder = ConnectFrameDecoder()
        XCTAssertThrowsError(try decoder.append([0, 0xff, 0xff, 0xff, 0xff]))
    }

    func testRequestIsAConnectJSONStreamWithTheBearer() throws {
        let req = try ConnectChangeStream.request(baseURL: "https://mac.local:7375/", token: "tok")
        XCTAssertEqual(req.url?.absoluteString, "https://mac.local:7375/commandem.events.v1.EventsService/Watch")
        XCTAssertEqual(req.httpMethod, "POST")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Content-Type"), "application/connect+json")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer tok")
        XCTAssertEqual(req.httpBody, ConnectFrameDecoder.envelope(Data("{}".utf8)))
    }

    func testStatusMapping() {
        XCTAssertNoThrow(try ConnectChangeStream.check(status: 200))
        XCTAssertThrowsError(try ConnectChangeStream.check(status: 404)) { XCTAssertEqual($0 as? ChangeStreamError, .notFound) }
        XCTAssertThrowsError(try ConnectChangeStream.check(status: 429)) { XCTAssertEqual($0 as? ChangeStreamError, .status(429)) }
    }

    func testBackoffStaysInOneToSixtyWithJitter() {
        for attempt in 0..<12 {
            for r in [0.0, 0.5, 1.0] {
                let d = MobileChangeFeed.backoff(attempt: attempt, random: r)
                XCTAssertGreaterThanOrEqual(d, 1); XCTAssertLessThanOrEqual(d, 60)
            }
        }
        XCTAssertLessThan(MobileChangeFeed.backoff(attempt: 3, random: 0), MobileChangeFeed.backoff(attempt: 3, random: 1),
                          "jitter must move the delay")
        XCTAssertEqual(MobileChangeFeed.backoff(attempt: 20, random: 1), 60)
    }
}

/// Hands out one scripted stream per open() and records how often it was asked.
final class FakeOpener: ChangeStreamOpening, @unchecked Sendable {
    enum Script { case stream(AsyncThrowingStream<ChangeEvent, Error>.Continuation), fail(Error) }
    private let lock = NSLock()
    private var scripts: [(Error?, Bool)] = []
    private(set) var opens = 0
    private(set) var terminated = 0
    private(set) var continuations: [AsyncThrowingStream<ChangeEvent, Error>.Continuation] = []
    /// Errors to throw from open() for the first N attempts; then streams.
    var failures: [Error] = []
    /// When set, open() never answers (a connect that hangs before headers).
    var hangs = false

    func open() async throws -> AsyncThrowingStream<ChangeEvent, Error> {
        lock.lock()
        opens += 1
        let failure = failures.isEmpty ? nil : failures.removeFirst()
        let hang = hangs
        lock.unlock()
        if hang { try await Task.sleep(nanoseconds: 60_000_000_000) }
        if let failure { throw failure }
        return AsyncThrowingStream { c in
            self.lock.lock(); self.continuations.append(c); self.lock.unlock()
            c.onTermination = { _ in self.lock.lock(); self.terminated += 1; self.lock.unlock() }
        }
    }

    func send(_ event: ChangeEvent, on index: Int = -1) {
        lock.lock(); let c = continuations[index < 0 ? continuations.count - 1 : index]; lock.unlock()
        c.yield(event)
    }
    var openCount: Int { lock.lock(); defer { lock.unlock() }; return opens }
    var terminatedCount: Int { lock.lock(); defer { lock.unlock() }; return terminated }
}

@MainActor
final class MobileChangeFeedTests: XCTestCase {
    private let fast = MobileChangeFeed.Timing(pingInterval: 0.08, pollInterval: 0.05, backoffMin: 0.01, backoffMax: 0.02)

    private final class Log { var sets: [Set<EventTopic>] = []; var count: Int { sets.count } }

    private func make(_ opener: FakeOpener, _ log: Log) -> MobileChangeFeed {
        MobileChangeFeed(opener: opener, timing: fast, random: { 0 }, onRefresh: { log.sets.append($0) })
    }

    private func wait(_ what: String, timeout: TimeInterval = 3, _ cond: () -> Bool) async {
        let end = Date().addingTimeInterval(timeout)
        while !cond() && Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(cond(), "timed out waiting for: \(what)")
    }

    func testChangedRefreshesOnlyTheMatchingTopic() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("hello refreshes all") { log.sets.contains(Set(EventTopic.allCases)) }
        let before = log.count
        opener.send(.changed(.needsYou, seq: 1))
        await wait("needs_you refresh") { log.count == before + 1 }
        XCTAssertEqual(log.sets.last, [.needsYou])
        XCTAssertEqual(feed.needsYouTick, 2, "hello plus the change")
        XCTAssertEqual(feed.lanesTick, 1, "lanes only moved with the hello")
        XCTAssertEqual(feed.state, .live)
        XCTAssertNil(feed.quietNote, "live says nothing")
        feed.stop()
    }

    /// Your steps ride the needs_you topic: no new wire topic, one more tick.
    func testStepsRefreshOnNeedsYouAndNotOnOtherTopics() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("hello refreshes all") { log.sets.contains(Set(EventTopic.allCases)) }
        XCTAssertEqual(feed.stepsTick, 1, "hello refetches everything, steps included")
        let before = log.count
        opener.send(.changed(.bridge, seq: 1))
        await wait("bridge refresh") { log.count == before + 1 }
        XCTAssertEqual(log.sets.last, [.bridge], "the refresh carried only the bridge topic")
        XCTAssertEqual(feed.stepsTick, 1, "a bridge change leaves steps alone")
        opener.send(.changed(.needsYou, seq: 2))
        await wait("needs_you refresh") { log.count == before + 2 }
        XCTAssertEqual(log.sets.last, [.needsYou], "the refresh callback ran for needs_you")
        XCTAssertEqual(feed.stepsTick, 2)
        feed.stop()
    }

    func testA404FallsBackToQuietPollingWithNoStreamRetries() async {
        let opener = FakeOpener(), log = Log()
        opener.failures = [ChangeStreamError.notFound]
        let feed = make(opener, log)
        feed.start()
        await wait("unsupported") { feed.state == .unsupported }
        await wait("polls") { log.count >= 3 }
        XCTAssertEqual(opener.openCount, 1, "a server without --events is never asked again")
        XCTAssertTrue(log.sets.allSatisfy { $0 == Set(EventTopic.allCases) })
        XCTAssertNil(feed.quietNote, "the 404 case is silent")
        feed.stop()
    }

    func testTwoMissedPingsDegradePollAndSayUpdatingEvery8s() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("live") { feed.state == .live }
        // The socket stays open and silent: no ping, no change.
        await wait("degraded") { feed.state == .degraded }
        XCTAssertEqual(feed.quietNote, MobileChangeFeed.degradedNote(fast))
        XCTAssertEqual(MobileChangeFeed.degradedNote(), "Updating every 8s")
        let at = log.count
        await wait("fallback poll") { log.count > at }
        await wait("reconnect attempt") { opener.openCount >= 2 }
        XCTAssertGreaterThanOrEqual(opener.terminatedCount, 1, "the silent stream was dropped")
        feed.stop()
    }

    func testAPingKeepsTheStreamLive() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        for _ in 0..<8 {
            try? await Task.sleep(nanoseconds: 50_000_000)
            opener.send(.ping)
        }
        XCTAssertEqual(feed.state, .live)
        XCTAssertEqual(opener.openCount, 1)
        feed.stop()
    }

    func testANewEpochRefreshesEverything() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("first hello") { feed.lastEpoch == "e1" }
        opener.send(.changed(.lanes, seq: 1))
        await wait("lanes") { log.sets.last == [.lanes] }
        // The Mac restarted: the stream ends, the next one carries a new epoch.
        opener.continuations[0].finish(throwing: ChangeStreamError.endedByServer)
        await wait("reconnect") { opener.openCount == 2 }
        await wait("second stream") { opener.continuations.count == 2 }
        let before = log.sets.filter { $0 == Set(EventTopic.allCases) }.count
        opener.send(.hello(schemaVersion: 1, epoch: "e2"))
        await wait("epoch change") { feed.lastEpoch == "e2" }
        await wait("refresh all") { log.sets.filter { $0 == Set(EventTopic.allCases) }.count > before }
        XCTAssertEqual(feed.state, .live)
        feed.stop()
    }

    func testStopEndsTheStreamAndAllPolling() async {
        let opener = FakeOpener(), log = Log()
        let feed = make(opener, log)
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("live") { feed.state == .live }
        feed.stop()
        XCTAssertEqual(feed.state, .idle)
        await wait("stream torn down") { opener.terminatedCount == 1 }
        let count = log.count, opens = opener.openCount
        try? await Task.sleep(nanoseconds: 400_000_000)
        XCTAssertEqual(log.count, count, "a backgrounded app does not poll")
        XCTAssertEqual(opener.openCount, opens, "a backgrounded app does not reconnect")
    }

    func testFailedConnectsRetryWithBackoffAndPollMeanwhile() async {
        let opener = FakeOpener(), log = Log()
        opener.failures = [ChangeStreamError.status(503), ChangeStreamError.status(503)]
        let feed = make(opener, log)
        feed.start()
        await wait("third attempt streams") { opener.openCount == 3 }
        XCTAssertNotEqual(feed.state, .unsupported)
        feed.stop()
    }
    // MARK: polling holds until `hello`, not until a socket opens

    /// A long ping window so the silence watchdog never degrades the feed: any
    /// poll seen here comes from the not-live poll itself.
    private let slowPing = MobileChangeFeed.Timing(pingInterval: 30, pollInterval: 0.05, backoffMin: 0.01, backoffMax: 0.02)

    func testThePollDefaultsToTheOldEightSecondBridgeLoop() {
        XCTAssertEqual(MobileChangeFeed.Timing().pollInterval, 8)
    }

    func testA404KeepsPollingAtTheConfiguredCadence() async {
        let opener = FakeOpener(), log = Log()
        opener.failures = [ChangeStreamError.notFound]
        let feed = MobileChangeFeed(opener: opener, timing: slowPing, random: { 0 }, onRefresh: { log.sets.append($0) })
        feed.start()
        await wait("unsupported") { feed.state == .unsupported }
        await wait("keeps polling") { log.count >= 4 }
        XCTAssertEqual(opener.openCount, 1)
        feed.stop()
    }

    func testConnectedWithoutHelloKeepsPolling() async {
        let opener = FakeOpener(), log = Log()
        let feed = MobileChangeFeed(opener: opener, timing: slowPing, random: { 0 }, onRefresh: { log.sets.append($0) })
        feed.start()
        await wait("open") { opener.openCount == 1 }
        // The socket is open (a proxy, or a server that has not spoken) but no hello.
        await wait("polls while only connected") { log.count >= 3 }
        XCTAssertNotEqual(feed.state, .live)
        feed.stop()
    }

    func testAHangingConnectKeepsPolling() async {
        let opener = FakeOpener(), log = Log()
        opener.hangs = true
        let feed = MobileChangeFeed(opener: opener, timing: slowPing, random: { 0 }, onRefresh: { log.sets.append($0) })
        feed.start()
        await wait("open called") { opener.openCount == 1 }
        // open() never returns: 4+ poll intervals pass with no response headers.
        await wait("polls while the connect hangs") { log.count >= 4 }
        XCTAssertEqual(opener.openCount, 1, "still the one hanging connect")
        XCTAssertNotEqual(feed.state, .live)
        feed.stop()
    }

    func testHelloStopsThePoll() async {
        let opener = FakeOpener(), log = Log()
        let feed = MobileChangeFeed(opener: opener, timing: slowPing, random: { 0 }, onRefresh: { log.sets.append($0) })
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("live") { feed.state == .live }
        try? await Task.sleep(nanoseconds: 100_000_000)
        let settled = log.count
        try? await Task.sleep(nanoseconds: 400_000_000)
        XCTAssertEqual(log.count, settled, "a live stream replaces the poll")
        feed.stop()
    }

    // MARK: one load per trigger

    func testOneStatusTickPerTrigger() async {
        let opener = FakeOpener(), log = Log()
        let feed = MobileChangeFeed(opener: opener, timing: slowPing, random: { 0 }, onRefresh: { log.sets.append($0) })
        feed.start()
        await wait("open") { opener.openCount == 1 }
        opener.send(.hello(schemaVersion: 1, epoch: "e1"))
        await wait("live") { feed.state == .live }
        XCTAssertEqual(feed.statusTick, 1, "hello moves needs_you and lanes but is ONE status trigger")
        opener.send(.changed(.lanes, seq: 1))
        await wait("lanes") { feed.statusTick == 2 }
        opener.send(.changed(.bridge, seq: 2))
        await wait("bridge") { feed.bridgeTick == 2 }
        XCTAssertEqual(feed.statusTick, 2, "bridge is not a status trigger")
        feed.stop()
    }
}

@MainActor
final class GuardedLoadTests: XCTestCase {
    private final class Probe { var started = 0, running = 0, maxRunning = 0 }

    private func make(_ probe: Probe) -> GuardedLoad {
        GuardedLoad {
            probe.started += 1
            probe.running += 1
            probe.maxRunning = max(probe.maxRunning, probe.running)
            try? await Task.sleep(nanoseconds: 60_000_000)
            probe.running -= 1
        }
    }

    func testOneTriggerIsOneLoad() async {
        let probe = Probe()
        await make(probe).trigger()
        XCTAssertEqual(probe.started, 1)
    }

    func testTriggersDuringALoadNeverOverlapAndCoalesceToOneRerun() async {
        let probe = Probe()
        let guarded = make(probe)
        async let a: Void = guarded.trigger()
        try? await Task.sleep(nanoseconds: 10_000_000)
        async let b: Void = guarded.trigger()
        async let c: Void = guarded.trigger()
        async let d: Void = guarded.trigger()
        _ = await (a, b, c, d)
        XCTAssertEqual(probe.maxRunning, 1, "no two fetches race")
        XCTAssertEqual(probe.started, 2, "one load plus one trailing rerun for the changes that arrived mid-fetch")
    }
}
