import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-03: with the default "Only when at bottom" mode the
/// transcript intermittently stops following although the reader sits at the
/// bottom.
///
/// MECHANISM UNDER TEST: `updateNSView` decides `wasAtBottom` from live
/// geometry. A follow is an async hop plus a 0.18s glide, so for that window
/// the document has already grown but the viewport has not caught up. A second
/// content update landing inside it (streaming flushes arrive far faster than
/// 0.18s) reads geometry as "scrolled up by the growth", answers
/// wasAtBottom=false, and also bumps followGeneration so the first follow is
/// cancelled: the transcript is stranded above the newest content.
@MainActor
final class AppKitTranscriptFollowInFlightTests: XCTestCase {
    private typealias Message = CommandemChat.ChatMessage

    private func messages(_ count: Int, start: Int = 0, repeatBody: Int = 8) -> [Message] {
        (start..<(start + count)).map { i in
            Message(role: i.isMultiple(of: 2) ? "user" : "assistant",
                    text: "MARKERID\(i)X " + String(repeating: "Ordinary follow fixture body text. ", count: repeatBody))
        }
    }

    private func view(_ messages: [Message]) -> AppKitTranscriptView {
        AppKitTranscriptView(messages: messages, presentationIdentity: nil,
                             fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                             windowBase: 60)
    }

    private func mount(_ v: AppKitTranscriptView) throws -> (NSWindow, NSHostingView<AppKitTranscriptView>, NSScrollView) {
        let hosting = NSHostingView(rootView: v)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        func find(_ root: NSView) -> NSScrollView? {
            if let s = root as? NSScrollView { return s }
            for sub in root.subviews { if let s = find(sub) { return s } }
            return nil
        }
        let scroll = try XCTUnwrap(find(hosting))
        pump(hosting, 0.6)
        return (window, hosting, scroll)
    }

    private func pump(_ hosting: NSView, _ seconds: TimeInterval) {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
            hosting.layoutSubtreeIfNeeded()
        }
    }

    private func distance(_ scroll: NSScrollView) -> CGFloat {
        scroll.documentView!.bounds.height - scroll.contentView.bounds.maxY
    }

    private func withAtBottomOnly(_ body: () throws -> Void) rethrows {
        let previous = UserDefaults.standard.string(forKey: ChatAutoScrollPrefs.key)
        UserDefaults.standard.set(ChatAutoScrollMode.atBottomOnly.rawValue, forKey: ChatAutoScrollPrefs.key)
        TranscriptDoc.clearOptionChecks()
        defer {
            if let previous { UserDefaults.standard.set(previous, forKey: ChatAutoScrollPrefs.key) }
            else { UserDefaults.standard.removeObject(forKey: ChatAutoScrollPrefs.key) }
        }
        try body()
    }

    /// Two updates before the first follow's async hop has run.
    func testSecondUpdateBeforeFollowHopStillFollows() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            XCTAssertLessThan(abs(distance(scroll)), 24, "precondition: opened at latest")
            hosting.rootView = view(base + messages(2, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()   // update #1 applied, hop not yet run
            hosting.rootView = view(base + messages(3, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()   // update #2 inside the follow window
            pump(hosting, 1.5)
            XCTAssertLessThan(abs(distance(scroll)), 24,
                              "reader was at the bottom; two quick appends must not strand it (distance \(distance(scroll)))")
        }
    }

    /// Second update lands while the 0.18s glide is in flight.
    func testUpdateDuringGlideStillFollows() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            hosting.rootView = view(base + messages(2, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.06)               // hop has run, glide mid-flight
            hosting.rootView = view(base + messages(3, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.5)
            XCTAssertLessThan(abs(distance(scroll)), 24,
                              "an update during the glide must keep following (distance \(distance(scroll)))")
        }
    }

    /// Control: a reader who really scrolled up must NOT be pulled down.
    func testScrolledUpReaderIsStillHeld() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            scroll.contentView.scroll(to: NSPoint(x: 0, y: 600))
            scroll.reflectScrolledClipView(scroll.contentView)
            pump(hosting, 0.3)
            hosting.rootView = view(base + messages(2, start: 40))
            hosting.layoutSubtreeIfNeeded()
            hosting.rootView = view(base + messages(3, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertGreaterThan(distance(scroll), 200, "scrolled-up reader must not be yanked")
        }
    }

    /// The glide completion never fires: the flag must still expire, and a
    /// genuine scroll-up afterwards must stay put.
    func testFlagCannotStickWhenGlideCompletionNeverFires() throws {
        AppKitTranscriptView.suppressGlideCompletionForTests = true
        AppKitTranscriptView.followInFlightSlack = 0.05
        defer {
            AppKitTranscriptView.suppressGlideCompletionForTests = false
            AppKitTranscriptView.followInFlightSlack = 0.5
        }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            hosting.rootView = view(base + messages(2, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.6)                // follow done, flag would be stuck; deadline passed
            XCTAssertLessThan(abs(distance(scroll)), 24)
            scroll.contentView.scroll(to: NSPoint(x: 0, y: 600))
            scroll.reflectScrolledClipView(scroll.contentView)
            pump(hosting, 0.2)
            hosting.rootView = view(base + messages(3, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertGreaterThan(distance(scroll), 200,
                                 "an expired in-flight flag must not pull a scrolled-up reader down")
        }
    }
}
