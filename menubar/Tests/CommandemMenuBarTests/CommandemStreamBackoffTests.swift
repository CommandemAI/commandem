import XCTest
@testable import CommandemMenuBar

// B4: the reconnect backoff is bounded exponential (2s -> x2 -> 30s cap)
// and resets on a successful connect. A flipped constant would cause a
// reconnect storm (too small) or sluggish recovery (too large); pin the
// sequence so that can't ship silently.
@MainActor
final class CommandemStreamBackoffTests: XCTestCase {
    func testBackoffSequenceAndCap() {
        var d = CommandemStream.initialReconnectDelay
        XCTAssertEqual(d, 2_000_000_000)
        let expected: [UInt64] = [
            4_000_000_000, 8_000_000_000, 16_000_000_000,
            30_000_000_000, 30_000_000_000, // capped at 30s, stays there
        ]
        for want in expected {
            d = CommandemStream.nextReconnectDelay(current: d, connected: false)
            XCTAssertEqual(d, want, "backoff step diverged from 2s->x2->30s-cap")
        }
    }

    func testBackoffResetsOnConnect() {
        let big: UInt64 = 30_000_000_000
        XCTAssertEqual(
            CommandemStream.nextReconnectDelay(current: big, connected: true),
            CommandemStream.initialReconnectDelay,
            "a successful connect must reset the backoff to the initial delay")
    }
}
