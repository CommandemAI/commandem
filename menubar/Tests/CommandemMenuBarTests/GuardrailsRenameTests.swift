import XCTest
@testable import CommandemMenuBar

@MainActor
final class GuardrailsRenameTests: XCTestCase {
    func testDisplayNamesTheSecurityPersonaAsGuardrails() {
        XCTAssertEqual(GuardrailsLabel.display("Balanced"), "Guardrails: Balanced")
        XCTAssertEqual(GuardrailsLabel.display(""), "Guardrails")
    }

    func testNoUserFacingSecurityPersonaOrBaselineWordingRemains() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let banned = ["\"Security baseline\"", "Section(\"Guardrail profile\")", "Security personas:"]
        for f in try FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil)
        where f.pathExtension == "swift" {
            let text = try String(contentsOf: f, encoding: .utf8)
            for b in banned where text.contains(b) && !f.lastPathComponent.hasPrefix("Snapshot") {
                XCTFail("\(f.lastPathComponent) still says \(b)")
            }
        }
    }
}
