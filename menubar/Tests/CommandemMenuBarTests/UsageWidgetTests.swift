import XCTest
@testable import CommandemMenuBar

final class UsageWidgetTests: XCTestCase {
    func testDocumentFromWireFixture() throws {
        let data = Data(#"{"schema_version":1,"rows":[{"provider":"claude","kind":"subscription","window":"5h","used_pct":37,"amount_usd":null,"freshness":60,"resets_at":"2026-09-18T13:00:00Z","source":"live per-turn capture"},{"provider":"codex","kind":"subscription","window":"plan","used_pct":null,"amount_usd":null,"freshness":null,"source":"not reported by codex"},{"provider":"gemini","kind":"subscription","window":"daily","used_pct":100,"amount_usd":null,"source":"observed 429 exhaustion"},{"provider":"openai","kind":"api","window":"7d","used_pct":null,"amount_usd":1.25,"source":"spent (ours); no balance endpoint"}]}"#.utf8)
        let envelope = try JSONDecoder().decode(FleetUsageEnvelope.self, from: data)
        let now = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-09-18T12:00:00Z"))
        let document = UsageWidgetDocument.render(envelope.rows, now: now)
        let text = String(document.characters)
        for provider in ["Claude", "Codex", "Gemini", "Openai"] { XCTAssertTrue(text.contains(provider), provider) }
        for fragment in ["37%", "100%", "$1.25", "not reported by codex", "spent (ours); no balance endpoint", "source 60s old", "resets in 1h 0m", "source age unknown"] { XCTAssertTrue(text.contains(fragment), fragment) }
        XCTAssertTrue(document.runs.contains { $0.foregroundColor == .secondary })
    }
    func testRegistrationAndRenderContract() throws {
        let usage = try XCTUnwrap(HomeLayout().normalized().mounted().first { $0.id == "usage" })
        XCTAssertTrue(usage.visible)
        XCTAssertEqual(usage.size, .regular)
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/UsageWidget.swift"), encoding: .utf8)
        XCTAssertFalse(source.contains("ForEach("))
        XCTAssertFalse(source.contains("LazyVStack"))
        XCTAssertFalse(source.contains(".task"))
        let home = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/HomeCommandCenter.swift"), encoding: .utf8)
        XCTAssertTrue(home.contains("if tick % 4 == 0 { await refreshUsage()"))
        XCTAssertTrue(home.contains("if next != usageRows"))
        XCTAssertTrue(home.contains("model.pendingWindowCommand = \"usage\""))
    }
}
