import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class ApprovalWhyDisclosureTests: XCTestCase {
    @MainActor
    func testDisclosureOccupiesSpaceOnlyWithProvenanceOrReason() {
        func height(source: String?, reason: String?) -> CGFloat {
            let view = ApprovalWhyDisclosure(source: source, reason: reason)
                .frame(width: 240)
            return NSHostingView(rootView: view).fittingSize.height
        }

        let legacy = height(source: nil, reason: nil)
        XCTAssertEqual(height(source: "unknown", reason: " "), legacy)
        XCTAssertGreaterThan(height(source: "gate", reason: nil), legacy)
        XCTAssertGreaterThan(height(source: nil, reason: "An explicit policy rule asks for approval."), legacy)
    }
}
