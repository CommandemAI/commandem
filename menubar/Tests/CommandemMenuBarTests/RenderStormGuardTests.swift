import XCTest

// Render-storm regression guards.
//
// Three real main-thread storms (~100% CPU freezes) shipped in this app, all
// from two source patterns that LOOK reasonable and were each written more
// than once. Comments at the fixed sites don't stop a future author (human or
// AI, in a session with no memory of the pain) from writing the pattern in a
// NEW file -- so the ban is enforced here, the same way the CLI's verb index
// is enforced by TestEveryVerbDocumented. If one of these fails, read the
// incident notes in ChatComposerViews.swift (slash menu) / ProjectTabBar.swift
// (tab overflow menu) / ComposerField.sizeThatFits before "fixing" the test.
//
//   Storm class 1 (two incidents): `.menuStyle(.button)` -- with any
//   ButtonStyle applied, SwiftUI rebuilds the Menu's ENTIRE item list every
//   layout pass, re-resolving every SF-Symbol's localized accessibility
//   description. Use `.menuStyle(.borderlessButton)`.
//
//   Storm class 2 (one incident + one near-miss): a floor-only or banded flex
//   frame (`.frame(minHeight:)` without a greedy max) on a view whose fitting
//   size depends on its current bounds (CodeEditSourceEditor's NSScrollView).
//   The flex band consults the child's ideal, the answer moves the width, the
//   width moves the answer: layout never converges. Use a fixed height or
//   `maxHeight: .infinity` (greedy takes the definite proposal and never
//   consults the child).
final class RenderStormGuardTests: XCTestCase {

    private func sourceFiles() throws -> [(name: String, lines: [String])] {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()  // CommandemMenuBarTests
            .deletingLastPathComponent()  // Tests
            .deletingLastPathComponent()  // menubar
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(
            at: dir, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 50, "source scan found too few files -- path broken?")
        return try files.map {
            ($0.lastPathComponent,
             try String(contentsOf: $0, encoding: .utf8)
                .components(separatedBy: "\n"))
        }
    }

    /// A code line: comment-only lines don't count (the incident notes at the
    /// fixed sites deliberately name the banned pattern).
    private func isCode(_ line: String) -> Bool {
        !line.trimmingCharacters(in: .whitespaces).hasPrefix("//")
    }

    func testNoButtonStyledMenus() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains(".menuStyle(.button)") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            .menuStyle(.button) is banned: with a ButtonStyle it rebuilds the \
            Menu's item list every layout pass (two ~100%-CPU freezes shipped \
            from exactly this). Use .menuStyle(.borderlessButton). Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    func testSourceEditorNeverUnderFloorOnlyFlexFrame() throws {
        // A `.frame(minHeight:` within a few lines after a CommandemSourceEditor
        // call must carry `maxHeight: .infinity` (greedy) or be a fixed
        // `.frame(height:)`. A finite band or bare floor consults the editor's
        // bounds-dependent ideal -- the ComposerField storm recipe.
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains("CommandemSourceEditor(") {
                for j in i..<min(i + 8, lines.count) {
                    let l = lines[j]
                    guard isCode(l), l.contains(".frame(minHeight:") else { continue }
                    if !l.contains("maxHeight: .infinity") {
                        offenders.append("\(name):\(j + 1)")
                    }
                    break
                }
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            CommandemSourceEditor under a floor-only/banded flex frame can \
            storm (bounds-dependent fitting size; see ComposerField's \
            sizeThatFits incident note). Use .frame(minHeight: N, maxHeight: \
            .infinity) or a fixed height. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }
}
