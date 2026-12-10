import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The in-chat approval card must stay inside a narrow split pane and keep
/// Deny and Allow reachable (presentation widths 360 to 480).
@MainActor
final class ApprovalCardNarrowTests: XCTestCase {
    private func fitted(width: CGFloat) -> NSSize {
        let card = ConfirmCard(
            pc: CommandemChat.PendingConfirm(
                id: "n1", tool: "Bash",
                preview: "cd /Users/owner/Code/commandem/menubar && ./swiftpm.sh test --filter Some/very_long_unbroken_token_name_here",
                pattern: "./swiftpm.sh",
                approvalSource: "gate",
                approvalReason: "This command runs a build outside the sandbox, so it needs your approval."),
            onAllow: {}, onDeny: {}, onAlways: { _ in })
            .frame(width: width)
        let host = NSHostingView(rootView: card)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 600)
        host.layoutSubtreeIfNeeded()
        return host.fittingSize
    }

    func testCardNeverWiderThanPaneAtPresentationWidths() {
        for w in [360, 420, 480] as [CGFloat] {
            let size = fitted(width: w)
            XCTAssertLessThanOrEqual(size.width, w + 0.5, "card overflows a \(w)pt pane: \(size)")
            XCTAssertGreaterThan(size.height, 0)
        }
    }
}
