import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The Probes badge moved into the composer chip row and the notice row shows only while there is a notice.
/// Trigger: owner screenshot, "a lot of wasted space" (a full-width row under the tab strip held one icon).
@MainActor
final class ProbesComposerChipTests: XCTestCase {
    private func chat() -> CommandemChat {
        let c = CommandemChat()
        c.registryProject = "proj"; c.registryPreferenceKey = "proj"
        return c
    }

    private func height(_ chat: CommandemChat) -> CGFloat {
        let host = NSHostingView(rootView: ChatProbeStrip(chat: chat).frame(width: 600))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 400)
        return host.fittingSize.height
    }

    func testNoNoticeTakesNoHeight() {
        let c = chat()
        XCTAssertFalse(ChatProbeStrip.showsRow(notice: c.probeNotice))
        XCTAssertEqual(height(c), 0, accuracy: 0.5, "an empty notice row must take zero height")
    }

    func testNoticeShowsTheRow() {
        let c = chat()
        c.probeNotice = ProbeNotice(kind: .idleNudge, state: .sent)
        XCTAssertTrue(ChatProbeStrip.showsRow(notice: c.probeNotice))
        XCTAssertGreaterThan(height(c), 10, "a notice needs its line")
    }

    func testBadgeStates() {
        let on = ProbeBadgeState.resolve(override: .on, masterOn: false)
        XCTAssertTrue(on.on); XCTAssertEqual(on.tint, .active)
        XCTAssertEqual(on.accessibilityLabel, "Probes, on for this chat")
        XCTAssertEqual(on.tooltip, "Probes")

        let off = ProbeBadgeState.resolve(override: .off, masterOn: true)
        XCTAssertFalse(off.on); XCTAssertEqual(off.tint, .dimmed)
        XCTAssertEqual(off.accessibilityLabel, "Probes, off for this chat")

        let followOn = ProbeBadgeState.resolve(override: nil, masterOn: true)
        XCTAssertTrue(followOn.on); XCTAssertEqual(followOn.tint, .active)
        XCTAssertEqual(followOn.accessibilityLabel, "Probes, on, following Settings")

        let followOff = ProbeBadgeState.resolve(override: nil, masterOn: false)
        XCTAssertFalse(followOff.on); XCTAssertEqual(followOff.tint, .dimmed)
        XCTAssertEqual(followOff.accessibilityLabel, "Probes, off, following Settings")
    }
}
