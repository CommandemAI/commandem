import XCTest
@testable import CommandemMenuBar

/// Every LIVE @AppStorage key must be CLASSIFIED: cleared by Settings' reset
/// (resettableKeys) or deliberately kept (resetKeepKeys/Prefixes). The
/// hand-list drifted -- 13 listed vs ~43 live keys before the audit passes --
/// and a hand-list stays honest only with a guard that fails on the next
/// unclassified key (the index-matched-instrument doctrine).
///
/// HONEST SCOPE: the scan covers STRING-LITERAL keys ("commandem.x") in
/// Sources; keys referenced only via constants (SomePrefs.key) are seen where
/// the constant's definition is itself a literal. That covers the drift class
/// that actually occurred (new literal keys added ad hoc).
final class ResetCompletenessTests: XCTestCase {

    private func sourcesDir() -> URL {
        // Tests run from the package; walk up from this file to Sources/.
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()  // CommandemMenuBarTests
            .deletingLastPathComponent()  // Tests
            .deletingLastPathComponent()  // menubar
            .appendingPathComponent("Sources/CommandemMenuBar")
    }

    func testEveryLiveKeyIsClassified() throws {
        let dir = sourcesDir()
        let files = try FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 50, "source scan found too few files; the path walk broke")

        var live = Set<String>()
        let re = try NSRegularExpression(pattern: #""(commandem\.[A-Za-z0-9_.]+)""#)
        for f in files {
            guard let text = try? String(contentsOf: f, encoding: .utf8) else { continue }
            // Only lines that DECLARE storage or defaults access -- a bare
            // string mention (log text, help copy) is not a live key.
            for line in text.split(separator: "\n") {
                guard line.contains("@AppStorage") || line.contains("UserDefaults") else { continue }
                let s = String(line)
                let range = NSRange(s.startIndex..., in: s)
                for m in re.matches(in: s, range: range) {
                    if let r = Range(m.range(at: 1), in: s) { live.insert(String(s[r])) }
                }
            }
        }
        XCTAssertGreaterThan(live.count, 20, "scan found too few live keys; the regex broke")

        let resettable = Set(SettingsWindowView.resettableKeys)
        let keepKeys = Set(SettingsWindowView.resetKeepKeys)
        let keepPrefixes = SettingsWindowView.resetKeepPrefixes
        let unclassified = live.filter { key in
            !resettable.contains(key) && !keepKeys.contains(key)
                && !keepPrefixes.contains(where: { key.hasPrefix($0) })
        }
        XCTAssertTrue(unclassified.isEmpty, """
            Unclassified @AppStorage keys (add each to resettableKeys OR the
            deliberate keep list in SettingsWindowView -- reset must have one truth):
            \(unclassified.sorted().joined(separator: "\n"))
            """)
    }
}
