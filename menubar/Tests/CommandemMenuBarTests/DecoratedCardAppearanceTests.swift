import XCTest
import AppKit
@testable import CommandemMenuBar

/// The Plan mission list drew GREY cards on a dark theme when the system was Light (found in the
/// VM captures, Mission m-10ee9e67). The card fill was built as
/// `NSColor.textBackgroundColor.withAlphaComponent(0.45)` while the document was assembled, under
/// the process's (system) appearance, and froze to white; drawing later under DarkAqua could not
/// fix it. These tests build the document under Aqua and draw it under DarkAqua, the exact split
/// the capture logged, and sample a card pixel.
final class DecoratedCardAppearanceTests: XCTestCase {
    private func missions() -> [RoadmapMission] {
        (0..<2).map { i in
            RoadmapMission(title: "Open mission \(i) with a title", status: "now",
                           note: "a short note \(i)", campaign: nil)
        }
    }

    /// Builds under `build`, draws the card backgrounds under `draw`, returns the card fill's red
    /// component (0 dark, 1 white), read from a text-free strip.
    private func cardRed(build: NSAppearance.Name, draw: NSAppearance.Name,
                         doc make: () -> NSAttributedString) -> CGFloat {
        var doc = NSAttributedString()
        NSAppearance(named: build)!.performAsCurrentDrawingAppearance { doc = make() }
        let storage = NSTextStorage(attributedString: doc)
        let lm = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 400, height: 10_000))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(lm); lm.addTextContainer(container)
        lm.ensureLayout(for: container)
        let size = NSSize(width: 400, height: 220)
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 400, pixelsHigh: 220, bitsPerSample: 8,
                                   samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                   colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        let ctx = NSGraphicsContext(bitmapImageRep: rep)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = ctx
        // Window ground first, as a text view paints it (a dark theme's base).
        NSColor(calibratedWhite: 0.07, alpha: 1).setFill()
        NSRect(origin: .zero, size: size).fill()
        NSAppearance(named: draw)!.performAsCurrentDrawingAppearance {
            lm.drawBackground(forGlyphRange: lm.glyphRange(for: container), at: .zero)
        }
        NSGraphicsContext.restoreGraphicsState()
        // Cards span the full container width, so the right-hand strip holds ground (about 70
        // percent of its pixels), card fill (about 28) and the card outlines (about 3). The 90th
        // percentile of the red values is therefore the card fill, not the outline.
        var reds: [CGFloat] = []
        for y in 0..<220 {
            for x in 360..<392 {
                reds.append(rep.colorAt(x: x, y: y)!.usingColorSpace(.deviceRGB)!.redComponent)
            }
        }
        reds.sort()
        return reds[Int(Double(reds.count) * 0.9)]
    }

    func testRoadmapCardsStayDarkWhenBuiltUnderAquaAndDrawnUnderDarkAqua() {
        let red = cardRed(build: .aqua, draw: .darkAqua) {
            RoadmapView.editorDoc(missions: self.missions(), order: [0, 1], selected: nil)
        }
        XCTAssertLessThan(red, 0.35, "card drew light (red \(red)) on a dark drawing appearance: the fill froze at build time")
    }

    /// Control: the same build and draw appearances both Aqua must draw light, so the test above
    /// can only pass by honouring the drawing appearance, not by the cards always being dark.
    func testRoadmapCardsDrawLightUnderAqua() {
        let red = cardRed(build: .aqua, draw: .aqua) {
            RoadmapView.editorDoc(missions: self.missions(), order: [0, 1], selected: nil)
        }
        XCTAssertGreaterThan(red, 0.45, "card should be light under Aqua (red \(red))")
    }

    // MARK: lint

    /// A card fill or stroke written as `NSColor.<appearance-dependent>.withAlphaComponent(_:)` freezes
    /// at build time. The matcher is pure so a test can show it flags the bad shape.
    static let frozenCardColor = try! NSRegularExpression(
        pattern: #"CardDecoration\([^)]{0,400}?NSColor\.(textBackground|separator|label|secondaryLabel|tertiaryLabel)Color\s*\.withAlphaComponent"#,
        options: [.dotMatchesLineSeparators])

    static func frozenCardColorHits(in source: String) -> Int {
        frozenCardColor.numberOfMatches(in: source, range: NSRange(source.startIndex..., in: source))
    }

    func testMatcherFlagsTheFrozenShape() {
        XCTAssertEqual(Self.frozenCardColorHits(in: "CardDecoration(fill: NSColor.textBackgroundColor.withAlphaComponent(0.4))"), 1)
        XCTAssertEqual(Self.frozenCardColorHits(in: "CardDecoration(fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.4))"), 0)
    }

    func testNoCardDecorationFreezesADynamicColorAtBuildTime() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100)
        for file in files {
            let source = try String(contentsOf: file, encoding: .utf8)
            XCTAssertEqual(Self.frozenCardColorHits(in: source), 0,
                           "\(file.lastPathComponent): a CardDecoration color is built with withAlphaComponent on a dynamic system color; use NSColor.adaptive")
        }
    }
}
