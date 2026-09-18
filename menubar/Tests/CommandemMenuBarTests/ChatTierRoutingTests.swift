import XCTest
@testable import CommandemMenuBar

final class ChatTierRoutingTests: XCTestCase {
    func testEveryTierFloorAndSummon() {
        for model in ["super", "worker", "current"] {
            for floor in ["hard", "moderate", "off"] {
                for tier in ["trivial", "simple", "moderate", "hard", "unknown"] {
                    for summon in [false, true] {
                        let expected: String
                        if summon { expected = "super" }
                        else if model != "super" || floor == "off" { expected = model }
                        else if tier == "trivial" || tier == "simple" || (tier == "moderate" && floor == "hard") { expected = "worker" }
                        else { expected = "super" }
                        XCTAssertEqual(ChatTierRouting.decide(model: model, tier: tier, floor: floor,
                            draft: summon ? "please @super handle this" : "handle this"), expected,
                            "\(model)/\(tier)/\(floor)/\(summon)")
                    }
                }
            }
        }
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "simple", floor: "hard", draft: "@superfluous"), "worker")
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "simple", floor: "hard", draft: "@SUPER do this"), "super")
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "trivial", floor: "hard",
                                             draft: "@\(AgentIdentityPrefs.name) do this"), "super")
    }

    func testEscalationControlLine() {
        XCTAssertEqual(ChatTierRouting.escalationQuestion("ESCALATE: choose a design"), "choose a design")
        XCTAssertNil(ChatTierRouting.escalationQuestion("I mentioned ESCALATE: choose a design"))
        XCTAssertNil(ChatTierRouting.escalationQuestion("ESCALATE: "))
    }

    func testSoakHomeWidgetsWrittenBeforeSections() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("settings.toml")
        try "home_widgets = \"old\"\n[roles]\nsuper_floor = \"off\"\n".write(to: file, atomically: true, encoding: .utf8)
        try LiveSoak.writeHomeWidgets("inbox,spend,stalled", support: dir)
        let text = try String(contentsOf: file, encoding: .utf8)
        XCTAssertTrue(text.hasPrefix("home_widgets = \"inbox,spend,stalled\"\n"))
        XCTAssertTrue(text.contains("[roles]\nsuper_floor = \"off\""))
        XCTAssertFalse(text.contains("\"old\""))
    }
}
