import Foundation
import XCTest

/// Every explicit request that can bring Commandem or a window forward needs
/// a caller in the diagnostic record, including requests from test drivers.
final class WindowFocusSourceGuardTests: XCTestCase {
    func testAppKitFocusRequestsUseTheDiagnosticEntryPoints() throws {
        let sources = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar", isDirectory: true)
        let files = try FileManager.default.contentsOfDirectory(at: sources, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        let rawCall = try NSRegularExpression(pattern:
            #"\.\s*(?:makeKeyAndOrderFront|orderFrontRegardless|orderFront|deminiaturize)\s*\(|\.\s*makeKey\s*\(\s*\)|(?:NSApp|NSApplication\s*\.\s*shared|NSRunningApplication\s*\.\s*current)\s*\??\.\s*activate\s*\(|\.\s*activate\s*\(\s*(?:ignoringOtherApps|options)\s*:"#)
        var violations: [String] = []
        for file in files where file.lastPathComponent != "WindowFocusEvidence.swift" {
            let source = try String(contentsOf: file, encoding: .utf8)
            // Preserve line boundaries for diagnostics and multiline calls.
            let code = source.components(separatedBy: "\n").map { line in
                line.trimmingCharacters(in: .whitespaces).hasPrefix("//") ? "" : line
            }.joined(separator: "\n")
            let range = NSRange(code.startIndex..., in: code)
            for match in rawCall.matches(in: code, range: range) {
                guard let swiftRange = Range(match.range, in: code) else { continue }
                let line = code[..<swiftRange.lowerBound].reduce(1) { $1 == "\n" ? $0 + 1 : $0 }
                violations.append("\(file.lastPathComponent):\(line)")
            }
        }
        XCTAssertFalse(files.isEmpty)
        XCTAssertEqual(violations.sorted(), [], "Route focus requests through WindowFocusEvidence to record the caller.")
    }
}
