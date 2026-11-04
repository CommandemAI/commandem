import XCTest
@testable import CommandemMenuBar

final class UsageWidgetTests: XCTestCase {
    func testDocumentFromWireFixture() throws {
        let data = Data(#"{"schema_version":1,"rows":[{"provider":"claude","account":"default","kind":"subscription","window":"5h","evidence":"reported","used_pct":37,"amount_usd":null,"freshness":60,"resets_at":"2026-09-18T13:00:00Z","source":"live per-turn capture"},{"provider":"codex","account":"team","kind":"subscription","window":"plan","evidence":"unavailable","used_pct":null,"amount_usd":null,"freshness":null,"source":"quota unavailable"},{"provider":"gemini","account":"default","kind":"subscription","window":"plan","evidence":"observed","used_pct":100,"amount_usd":null,"source":"observed 429 exhaustion"},{"provider":"local","account":"default","kind":"capacity","window":"self-hosted","evidence":"not_applicable","used_pct":null,"amount_usd":null,"source":"no subscription quota"},{"provider":"antigravity","account":"default","kind":"subscription","window":"plan","evidence":"unreported","used_pct":null,"amount_usd":null,"source":"quota feed not exposed"},{"provider":"openai","kind":"api","window":"7d","evidence":"reported","used_pct":null,"amount_usd":1.25,"source":"spent (ours); no balance endpoint"}]}"#.utf8)
        let envelope = try JSONDecoder().decode(FleetUsageEnvelope.self, from: data)
        let now = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-09-18T12:00:00Z"))
        let document = UsageWidgetDocument.render(envelope.rows, now: now)
        let text = String(document.characters)
        for provider in ["Claude", "Codex", "Gemini", "Local", "Antigravity", "Openai"] { XCTAssertTrue(text.contains(provider), provider) }
        for fragment in ["Claude · default", "Codex · team", "Gemini · default", "37%", "100%", "$1.25", "unavailable", "unreported", "not applicable", "quota unavailable", "spent (ours); no balance endpoint", "source 60s old", "resets in 1h 0m", "source age unknown"] { XCTAssertTrue(text.contains(fragment), fragment) }
        XCTAssertTrue(document.runs.contains { $0.foregroundColor == .secondary })
    }

    func testUnknownEvidenceDoesNotMasqueradeAsZero() throws {
        let data = Data(#"{"schema_version":1,"rows":[{"provider":"codex","account":"zero","kind":"subscription","window":"5h","evidence":"reported","used_pct":0,"amount_usd":null,"source":"quota RPC"},{"provider":"codex","account":"offline","kind":"subscription","window":"plan","evidence":"unavailable","used_pct":null,"amount_usd":null,"source":"not logged in"},{"provider":"gemini","account":"default","kind":"subscription","window":"plan","evidence":"unreported","used_pct":null,"amount_usd":null,"source":"CLI omits quota"}]}"#.utf8)
        let envelope = try JSONDecoder().decode(FleetUsageEnvelope.self, from: data)
        let text = String(UsageWidgetDocument.render(envelope.rows).characters)
        XCTAssertTrue(text.contains("Codex · zero · 5h · subscription  ▱▱▱▱▱▱▱▱▱▱ 0%"))
        XCTAssertTrue(text.contains("Codex · offline · plan · subscription  unavailable"))
        XCTAssertTrue(text.contains("Gemini · default · plan · subscription  unreported"))
    }
    func testRegistrationAndRenderContract() throws {
        // Opt-in since the all-projects Home redesign: the Quota vital replaces
        // it on the default page, and the widget stays registered.
        let usage = try XCTUnwrap(HomeLayout().normalized().items.first { $0.id == "usage" })
        XCTAssertFalse(usage.visible)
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
