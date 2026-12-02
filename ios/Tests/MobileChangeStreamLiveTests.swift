import XCTest
@testable import Commandem

/// Opt-in live run against a real `commandem web [--events]` on loopback.
/// Skipped unless COMMANDEM_LIVE_EVENTS_URL is set, so the ordinary suite
/// never touches a network or the real support directory. It prints a
/// timestamped timeline (state changes and every refetch the feed asks for)
/// for COMMANDEM_LIVE_SECONDS while an outside script changes the server.
@MainActor
final class MobileChangeStreamLiveTests: XCTestCase {
    func testLiveTimeline() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let url = env["COMMANDEM_LIVE_EVENTS_URL"], let token = env["COMMANDEM_LIVE_EVENTS_TOKEN"] else {
            throw XCTSkip("set COMMANDEM_LIVE_EVENTS_URL and COMMANDEM_LIVE_EVENTS_TOKEN to run against a live server")
        }
        let seconds = Double(env["COMMANDEM_LIVE_SECONDS"] ?? "") ?? 30
        let start = Date()
        @MainActor func say(_ line: String) { print(String(format: "LIVE t=%5.1fs %@", Date().timeIntervalSince(start), line)) }
        var timing = MobileChangeFeed.Timing()
        timing.pollInterval = 2   // the product default is 8; shortened so a short run shows the poll
        let feed = MobileChangeFeed(opener: LoggingOpener(inner: ConnectChangeStream(baseURL: url, token: token), say: say), timing: timing,
                                    onRefresh: { say("refetch \($0.map(\.rawValue).sorted())") })
        feed.start()
        var last: MobileChangeFeed.State?
        while Date().timeIntervalSince(start) < seconds {
            if feed.state != last { last = feed.state; say("state -> \(feed.state) epoch=\(feed.lastEpoch ?? "-")") }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        feed.stop()
        say("stopped, final state \(feed.state)")
    }
}

/// Logs every open attempt and every raw event, so the timeline shows what the
/// server sent as well as what the feed did with it.
private struct LoggingOpener: ChangeStreamOpening {
    let inner: ChangeStreamOpening
    let say: @MainActor (String) -> Void

    func open() async throws -> AsyncThrowingStream<ChangeEvent, Error> {
        await say("open() called")
        do {
            let stream = try await inner.open()
            await say("open() returned a stream (HTTP 200)")
            return AsyncThrowingStream { continuation in
                let task = Task {
                    do {
                        for try await event in stream { await say("event \(event)"); continuation.yield(event) }
                        await say("stream ended cleanly")
                        continuation.finish()
                    } catch {
                        await say("stream failed: \(error)")
                        continuation.finish(throwing: error)
                    }
                }
                continuation.onTermination = { _ in task.cancel() }
            }
        } catch {
            await say("open() failed: \(error)")
            throw error
        }
    }
}
