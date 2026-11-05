import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Trigger: four SIGTRAPs (2026-11-03/04, all in the snapshot harness) whose
/// AppKit exception was "layout requested while layout in progress", raised by
/// `SpeechPlaybackController.stop()` writing `@Published isSpeaking` from
/// `SpeechPlaybackSettingsSection`'s `.onDisappear`, inside a layout pass.
/// A disappear action cannot be forced into a layout pass deterministically,
/// so these pin the contract that makes it safe: an idle stop publishes
/// nothing, and a teardown stop never publishes synchronously.
@MainActor
final class SpeechPlaybackDisappearTests: XCTestCase {
    func testIdleStopPublishesNothing() {
        let player = SpeechPlaybackController()
        var sends = 0
        let sub = player.objectWillChange.sink { _ in sends += 1 }
        player.stop()
        XCTAssertEqual(sends, 0, "idle stop() must not invalidate observing views")
        sub.cancel()
    }

    func testIdleDeferredStopPublishesNothingNowOrLater() async {
        let player = SpeechPlaybackController()
        var sends = 0
        let sub = player.objectWillChange.sink { _ in sends += 1 }
        player.stopDeferred()
        XCTAssertEqual(sends, 0)
        await Task.yield(); await Task.yield()
        XCTAssertEqual(sends, 0)
        sub.cancel()
    }

    func testCatalogSessionDeferredStopDoesNotPublishSynchronously() async {
        let owner = SpeechVoiceCatalog(provider: { [] })
        let session = owner.makeSession()
        session.start()
        XCTAssertTrue(session.isLive)
        var sends = 0
        let sub = session.objectWillChange.sink { _ in sends += 1 }
        session.stopDeferred()
        XCTAssertEqual(sends, 0, "no synchronous @Published write from a disappear path")
        XCTAssertTrue(session.isLive)
        for _ in 0..<20 where session.isLive { await Task.yield() }
        XCTAssertFalse(session.isLive, "the deferred stop must still happen")
        sub.cancel()
    }

    func testDeferredStopDoesNotRetireANewerSubscription() async {
        let owner = SpeechVoiceCatalog(provider: { [] })
        let session = owner.makeSession()
        session.start()
        session.stopDeferred()
        session.stop()
        session.start()   // reappeared before the deferred stop ran
        for _ in 0..<20 { await Task.yield() }
        XCTAssertTrue(session.isLive, "a stale deferred stop must not kill the new subscription")
    }

    /// A view that disappears and reappears within one turn: `onDisappear`
    /// defers a stop, then `onAppear` calls start(), which no-ops on a live
    /// session. The deferred stop must not then kill it.
    func testDeferredStopThenStartInOneTurnLeavesSessionLive() async {
        let owner = SpeechVoiceCatalog(provider: { [] })
        let session = owner.makeSession()
        session.start()
        session.stopDeferred()
        session.start()
        for _ in 0..<20 { await Task.yield() }
        XCTAssertTrue(session.isLive, "stopDeferred(); start(); yield must leave isLive == true")
    }

    func testIdleVoiceCancelPublishesNothing() async {
        let voice = VoiceInput()
        var sends = 0
        let sub = voice.objectWillChange.sink { _ in sends += 1 }
        voice.cancel()
        XCTAssertEqual(sends, 0, "idle cancel() must not invalidate observing views")
        voice.cancelDeferred()
        await Task.yield(); await Task.yield()
        XCTAssertEqual(sends, 0)
        sub.cancel()
    }

    /// Static guard over every `.onDisappear` body (indentation-delimited, not
    /// brace-counted): no synchronous stop()/cancel() on a @Published-backed
    /// speech or voice object. The deferred forms are the allowed ones.
    func testDisappearPathsUseDeferredStops() throws {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let banned = try NSRegularExpression(
            pattern: #"\b(player|speaker|catalogSession|voice|confirmationVoice|SpeechPlaybackController\.shared)\.(stop|cancel)\(\)"#)
        var scanned = 0
        for name in ["SpeechPlaybackSettings.swift", "VoiceInput.swift"] {
            let lines = try String(contentsOf: dir.appendingPathComponent(name), encoding: .utf8)
                .components(separatedBy: "\n")
            func indent(_ l: String) -> Int { l.prefix { $0 == " " }.count }
            for (n, line) in lines.enumerated() where line.contains(".onDisappear") {
                scanned += 1
                var body = [line]
                var k = n + 1
                while k < lines.count,
                      lines[k].trimmingCharacters(in: .whitespaces).isEmpty || indent(lines[k]) > indent(line) {
                    body.append(lines[k]); k += 1
                }
                // The closing line of a multi-line closure shares the opener's indent.
                if k < lines.count, lines[k].trimmingCharacters(in: .whitespaces) == "}" { body.append(lines[k]) }
                for l in body {
                    let code = l.components(separatedBy: "//").first ?? l
                    let range = NSRange(code.startIndex..., in: code)
                    XCTAssertNil(banned.firstMatch(in: code, range: range),
                                 "\(name):\(n + 1): synchronous stop()/cancel() in .onDisappear: \(l)")
                }
            }
        }
        XCTAssertGreaterThanOrEqual(scanned, 3, "the guard must actually find the disappear sites")
    }
}
