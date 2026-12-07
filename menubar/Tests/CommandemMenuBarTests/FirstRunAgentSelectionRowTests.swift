import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class FirstRunAgentSelectionRowTests: XCTestCase {
    func testNextActionMatchesTheInstallBranch() {
        func action(_ method: String, installed: Bool = false, skipped: Bool = false) -> String {
            FirstRunAgentSelectionRow.nextAction(installMethod: method, installed: installed, skipped: skipped)
        }
        XCTAssertEqual(action("npm"), "Install in ~/.local/bin")
        XCTAssertEqual(action("manual"), "Install manually")
        XCTAssertEqual(action("script"), "Install manually")
        XCTAssertEqual(action("npm", installed: true), "Already installed")
        XCTAssertEqual(action("npm", installed: true, skipped: true), "Skipped")
    }

    func testSelectedActionsSnapshot() throws {
        for appearance: ColorScheme in [.light, .dark] {
            let renderer = ImageRenderer(content: VStack(alignment: .leading, spacing: Space.sm) {
                FirstRunAgentSelectionRow(label: "Claude", installMethod: "npm",
                                          installed: true, skipped: false, selected: .constant(true))
                FirstRunAgentSelectionRow(label: "Codex", installMethod: "npm",
                                          installed: false, skipped: false, selected: .constant(true))
                FirstRunAgentSelectionRow(label: "Antigravity", installMethod: "manual",
                                          installed: false, skipped: false, selected: .constant(true))
                FirstRunAgentSelectionRow(label: "Gemini", installMethod: "npm",
                                          installed: false, skipped: false, selected: .constant(false))
            }.padding(Space.md).frame(width: 360, alignment: .leading).environment(\.colorScheme, appearance))
            renderer.scale = 1
            let image = try XCTUnwrap(renderer.cgImage)
            XCTAssertEqual(image.width, 360)
            XCTAssertGreaterThan(image.height, 100)
        }
    }
}
