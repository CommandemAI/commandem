import XCTest

/// No production path may accept a catalogue response with a ticket minted at
/// acceptance time. The ticketless forms exist for fixtures only, so they must
/// sit inside #if DEBUG.
final class AntigravityCatalogTicketSourceGuardTests: XCTestCase {
    /// Source with every `#if DEBUG ... #endif` region removed (nesting aware).
    private func releaseSource(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let text = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/\(name)"), encoding: .utf8)
        var out: [Substring] = []
        var depth = 0
        var skipping = 0
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let t = line.trimmingCharacters(in: .whitespaces)
            if t.hasPrefix("#if") {
                depth += 1
                if skipping == 0, t == "#if DEBUG" { skipping = depth }
                continue
            }
            if t.hasPrefix("#endif") {
                if skipping == depth { skipping = 0 }
                depth -= 1
                continue
            }
            if skipping == 0 { out.append(line) }
        }
        return out.joined(separator: "\n")
    }

    func testNoTicketlessAcceptExistsOutsideDebug() throws {
        let source = try releaseSource("ChatProviderModels.swift")
        XCTAssertFalse(source.contains("func accept(_ data: Data, account:"),
                       "ticketless AntigravityCatalogState.accept must be DEBUG-only")
        XCTAssertFalse(source.contains("func acceptAntigravityCatalog(_ data: Data, account:"),
                       "ticketless acceptAntigravityCatalog must be DEBUG-only")
        XCTAssertFalse(source.contains("acceptAntigravityCatalog(_ data: Data, ticket: UInt64? "),
                       "the optional-ticket bridge must not exist in release code")
        XCTAssertTrue(source.contains("func accept(_ data: Data, ticket: UInt64, account:"),
                      "the ticketed accept must remain in release code")
    }

    func testGuardCanFail() {
        // The scanner itself must see a ticketless accept when it is not wrapped.
        let sample = "#if DEBUG\nfunc accept(_ data: Data, account: String) {}\n#endif\nfunc accept(_ data: Data, account: String) {}\n"
        var kept = 0
        var depth = 0, skipping = 0
        for line in sample.split(separator: "\n") {
            if line.hasPrefix("#if") { depth += 1; if skipping == 0, line == "#if DEBUG" { skipping = depth }; continue }
            if line.hasPrefix("#endif") { if skipping == depth { skipping = 0 }; depth -= 1; continue }
            if skipping == 0, line.contains("func accept(_ data: Data, account:") { kept += 1 }
        }
        XCTAssertEqual(kept, 1)
    }
}
