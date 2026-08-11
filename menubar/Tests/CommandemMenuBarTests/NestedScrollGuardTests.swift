import XCTest
@testable import CommandemMenuBar

// Bans the recurring field-wedge CLASS at the source level: a ScrollView
// bounded by `.frame(maxHeight: <n>)`. Such a scroller is sized by its
// CONTENT under the ancestor proposal fan-out (a max-only flex frame must
// ideal-probe the child to know whether it is under the cap), which defeats
// any lazy stack inside and re-measures the full content per proposal pass.
// Two field freezes shipped in this exact shape in ONE day:
// - hang_2026-08-10T15-53-26Z (5.6s): branch-review card's
//   `ScrollView { DiffText }.frame(maxHeight: 220)`;
// - hang_2026-08-10T23-40-51Z (5.5s HANG -> macOS .hang report -> relaunch):
//   the in-chat permission card's DiffPreview under `.frame(maxHeight: 150)`
//   inside the transcript's LazyVStack.
//
// The rule: a bounded nested scroller must EITHER
// - own a FIXED height (`.frame(height:)`, the DiffPreview idiom -- a fixed
//   answer never needs the child measured), or be flattened into the outer
//   scroller with a display budget (the BranchRowCard idiom), OR
// - carry an explicit `// bounded-scroller: <reason>` marker on the frame
//   line, asserting its content is cheap + display-bounded (a sliced Text,
//   a capped row count). The marker is the picker-exempt-style escape: the
//   exemption is greppable and carries its justification.
final class NestedScrollGuardTests: XCTestCase {

    // How many lines above a `.frame(maxHeight: <n>)` we look for the
    // ScrollView it modifies. Modifier chains between a scroller and its
    // frame are short; 12 covers every current site with margin.
    private static let lookback = 12

    private func sourcesDir() throws -> URL {
        // Tests/CommandemMenuBarTests/NestedScrollGuardTests.swift
        //   -> ../../Sources/CommandemMenuBar
        let here = URL(fileURLWithPath: #filePath)
        let dir = here
            .deletingLastPathComponent()   // CommandemMenuBarTests
            .deletingLastPathComponent()   // Tests
            .deletingLastPathComponent()   // menubar
            .appendingPathComponent("Sources/CommandemMenuBar", isDirectory: true)
        guard FileManager.default.fileExists(atPath: dir.path) else {
            throw XCTSkip("sources dir not found at \(dir.path) (moved checkout?)")
        }
        return dir
    }

    func testBoundedNestedScrollersCarryTheMarkerOrAFixedHeight() throws {
        let dir = try sourcesDir()
        let files = try FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 50, "source scan should see the real app sources")

        // `.frame(` with a numeric maxHeight in its argument list.
        let pattern = try NSRegularExpression(pattern: #"\.frame\([^)]*maxHeight:\s*[0-9]"#)
        var offenders: [String] = []

        for file in files {
            guard let text = try? String(contentsOf: file, encoding: .utf8) else { continue }
            let lines = text.components(separatedBy: "\n")
            for (i, line) in lines.enumerated() {
                let range = NSRange(line.startIndex..., in: line)
                guard pattern.firstMatch(in: line, range: range) != nil else { continue }
                guard !line.contains("bounded-scroller:") else { continue }
                // Comment lines (doc references to the banned idiom) are not code.
                guard !line.trimmingCharacters(in: .whitespaces).hasPrefix("//") else { continue }
                let from = max(0, i - Self.lookback)
                let nearScroller = lines[from...i].contains { $0.contains("ScrollView") }
                if nearScroller {
                    offenders.append("\(file.lastPathComponent):\(i + 1): \(line.trimmingCharacters(in: .whitespaces))")
                }
            }
        }

        XCTAssertTrue(offenders.isEmpty, """
            ScrollView bounded by .frame(maxHeight:) -- the content-probe wedge \
            class (two field freezes on 2026-08-10). Fix each site by giving the \
            scroller a FIXED height sized from parsed content (DiffPreview.boxHeight \
            idiom), or flattening it into the outer scroller with a display budget \
            (BranchRowCard idiom). If the content is genuinely cheap + display-bounded, \
            append `// bounded-scroller: <reason>` to the frame line:
            \(offenders.joined(separator: "\n"))
            """)
    }
}

// Pins DiffPreview's render contract -- the 2026-08-10 23:40 wedge's leaf.
@MainActor
final class DiffPreviewContractTests: XCTestCase {

    func testPreviewBudgetIsTheEmbeddedCap() {
        XCTAssertEqual(DiffPreview.maxLines, DiffText.embeddedLineCap,
                       "the approval preview shares the embedded budget, not the pane budget")
    }

    func testBoxHeightIsFixedAndBounded() {
        // Short diffs shrink the box; the ceiling always wins for long ones.
        XCTAssertEqual(DiffPreview.boxHeight(rows: 1, ceiling: 130),
                       DiffPreview.estRowHeight + DiffPreview.boxChrome)
        XCTAssertEqual(DiffPreview.boxHeight(rows: 1_000, ceiling: 130), 130)
        XCTAssertEqual(DiffPreview.boxHeight(rows: 1_000, ceiling: 150), 150)
        // Empty parse state still yields a visible (one-row) box, never zero.
        XCTAssertGreaterThan(DiffPreview.boxHeight(rows: 0, ceiling: 130), 0)
        // Monotonic in rows up to the ceiling.
        XCTAssertLessThanOrEqual(DiffPreview.boxHeight(rows: 2, ceiling: 130),
                                 DiffPreview.boxHeight(rows: 3, ceiling: 130))
    }
}
