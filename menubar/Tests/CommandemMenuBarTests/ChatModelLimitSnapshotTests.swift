import AppKit
import XCTest
@testable import CommandemMenuBar

/// Committed snapshot cases (light and dark) for the unavailable-model fix-it
/// banners, the held "Not sent" bubble, and the composer Access badge and
/// Loadout chip (wide and narrow). Also pins that "Not sent" uses the theme's
/// warning color rather than a fixed system color.
@MainActor
final class ChatModelLimitSnapshotTests: XCTestCase {
    func testNotSentLabelUsesThemeWarnColor() throws {
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System", colour: .balanced)
        let msg = CommandemChat.ChatMessage(role: "user", text: "Held unsent turn", notSent: true)
        let built = TranscriptDoc.build([msg], style: style, newMarker: nil)
        let range = (built.string as NSString).range(of: "Not sent")
        XCTAssertNotEqual(range.location, NSNotFound)
        let color = built.attribute(.foregroundColor, at: range.location, effectiveRange: nil) as? NSColor
        XCTAssertEqual(color, style.palette.color(.warn))
        XCTAssertNotEqual(color, NSColor.systemOrange)
    }

    func testFixItBannerNotSentAndComposerAccessSnapshots() throws {
        let suite = "ChatModelLimitSnapshotTests.\(UUID().uuidString)"
        let scratch = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = scratch
        defer {
            TestPrefsOverride.active = nil
            scratch.removePersistentDomain(forName: suite)
        }
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("model-limit-shots-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        Snapshot.renderModelLimitSamples(into: dir.path)
        Snapshot.renderComposerAccessSamples(into: dir.path)
        Snapshot.renderGeminiAccessMenuSample(into: dir.path)
        for suffix in ["light", "dark"] {
            for name in ["chat-model-invalid-banner", "chat-model-switch-account-banner",
                         "chat-model-not-sent-bubble", "composer-access-wide", "composer-access-narrow",
                         "gemini-access-menu"] {
                let url = dir.appendingPathComponent("\(name)-\(suffix).png")
                let image = try XCTUnwrap(NSImage(contentsOf: url), "missing \(url.lastPathComponent)")
                XCTAssertGreaterThan(image.size.width, 100)
                XCTAssertGreaterThan(image.size.height, 50)
            }
        }
    }
}
