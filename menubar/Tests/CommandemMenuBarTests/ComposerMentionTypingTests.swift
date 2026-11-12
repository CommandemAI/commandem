import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-12: typing (owner request) then a letter immediately committed a
/// completion, so a longer handle ("@harbor-build") could not be typed. These
/// drive the REAL mounted composer through insertText, one character at a time.
@MainActor
final class ComposerMentionTypingTests: XCTestCase {
    private var windows: [NSWindow] = []

    override func tearDown() {
        for w in windows { w.orderOut(nil); w.contentView = nil }
        windows = []
        super.tearDown()
    }

    private func find(in view: NSView) -> ComposerTextView? {
        if let e = view as? ComposerTextView { return e }
        for c in view.subviews { if let e = find(in: c) { return e } }
        return nil
    }

    private func mount(agents: [String] = ["claude", "codex", "gemini", "antigravity", "goose", "local"],
                       commander: String = "Commander") async throws -> ComposerTextView {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: ComposerField(
            text: .constant(""), placeholder: "x", isEnabled: true,
            agentMention: commander, agentMentions: agents, onSend: {}))
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 120)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        windows.append(window)
        for _ in 0..<30 {
            host.layoutSubtreeIfNeeded()
            if let e = find(in: host) {
                window.makeFirstResponder(e)
                return e
            }
            try await Task.sleep(for: .milliseconds(10))
        }
        throw XCTSkip("composer did not mount")
    }

    private func settle() async { try? await Task.sleep(for: .milliseconds(150)) }

    private func type(_ s: String, into tv: ComposerTextView) async {
        for ch in s {
            tv.insertText(String(ch), replacementRange: NSRange(location: NSNotFound, length: 0))
            await settle()
        }
    }

    func testSingleCandidatePrefixDoesNotAutoCommit() async throws {
        let tv = try await mount()
        await type("@g", into: tv)  // only "gemini" matches
        XCTAssertEqual(tv.string, "@g", "a unique match must not replace the typed text")
    }

    func testFullHandleTypedCharacterByCharacterKeepsEveryCharacter() async throws {
        let tv = try await mount()
        let target = "@harbor-build"
        for ch in target {
            await type(String(ch), into: tv)
            XCTAssertTrue(target.hasPrefix(tv.string), "typed text was altered: \(tv.string)")
        }
        XCTAssertEqual(tv.string, target)
    }

    func testKnownHandleTypedFullyStays() async throws {
        let tv = try await mount()
        await type("@gemini", into: tv)
        XCTAssertEqual(tv.string, "@gemini")
    }

    func testNonMatchingNameTypesFreely() async throws {
        let tv = try await mount()
        await type("@zzqx", into: tv)
        XCTAssertEqual(tv.string, "@zzqx")
    }

    func testMultiCandidatePrefixKeepsTypedText() async throws {
        let tv = try await mount()
        await type("@co", into: tv)  // codex + Commander
        XCTAssertEqual(tv.string, "@co")
    }

    func testTabAcceptsCompletion() async throws {
        let tv = try await mount()
        await type("@g", into: tv)
        let ctv = tv
        ctv.insertCompletion("@gemini ", forPartialWordRange: ctv.rangeForUserCompletion,
                             movement: NSTabTextMovement, isFinal: true)
        XCTAssertEqual(tv.string, "@gemini ")
    }

    func testReturnAcceptsCompletion() async throws {
        let tv = try await mount()
        await type("@g", into: tv)
        tv.insertCompletion("@gemini ", forPartialWordRange: tv.rangeForUserCompletion,
                            movement: NSReturnTextMovement, isFinal: true)
        XCTAssertEqual(tv.string, "@gemini ")
    }

    func testEscapeDismissesWithoutChangingText() async throws {
        let tv = try await mount()
        await type("@g", into: tv)
        tv.insertCompletion("@gemini ", forPartialWordRange: tv.rangeForUserCompletion,
                            movement: NSCancelTextMovement, isFinal: true)
        XCTAssertEqual(tv.string, "@g")
    }

    func testPreviewDuringNavigationDoesNotRewriteText() async throws {
        let tv = try await mount()
        await type("@g", into: tv)
        tv.insertCompletion("@gemini ", forPartialWordRange: tv.rangeForUserCompletion,
                            movement: NSOtherTextMovement, isFinal: false)
        XCTAssertEqual(tv.string, "@g")
    }

    func testTypingPastMatchFinalizesWithoutCommit() async throws {
        let tv = try await mount()
        await type("@g", into: tv)
        tv.insertCompletion("@gemini ", forPartialWordRange: tv.rangeForUserCompletion,
                            movement: NSOtherTextMovement, isFinal: true)
        XCTAssertEqual(tv.string, "@g")
    }
}
