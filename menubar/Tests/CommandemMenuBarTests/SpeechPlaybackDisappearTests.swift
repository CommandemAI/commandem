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

    /// Closest static guard: a disappear closure must not call the synchronous
    /// `stop()` on the playback controller or the catalog session.
    func testDisappearPathsUseDeferredStops() throws {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        for name in ["SpeechPlaybackSettings.swift", "VoiceInput.swift"] {
            let text = try String(contentsOf: dir.appendingPathComponent(name), encoding: .utf8)
            var rest = Substring(text)
            while let r = rest.range(of: ".onDisappear {") {
                let tail = rest[r.upperBound...]
                var depth = 1, end = tail.startIndex
                for i in tail.indices {
                    if tail[i] == "{" { depth += 1 } else if tail[i] == "}" { depth -= 1 }
                    if depth == 0 { end = i; break }
                }
                let body = String(tail[tail.startIndex..<end])
                for line in body.split(separator: "\n") {
                    let code = line.split(separator: "/", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
                    XCTAssertFalse(
                        code.contains("player.stop()") || code.contains("speaker.stop()")
                            || code.contains("catalogSession.stop()"),
                        "\(name): synchronous stop() in .onDisappear: \(line)")
                }
                rest = tail[end...]
            }
        }
    }
}
