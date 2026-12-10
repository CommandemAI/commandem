import XCTest
import AppKit
@testable import CommandemMenuBar

/// Follow-ups to DecoratedCardAppearanceTests (Mission m-10ee9e67). A dynamic system color run
/// through `withAlphaComponent` and then `.cgColor`, or stored as a text attribute, is resolved
/// when it is BUILT. If that happens under the system (Aqua) appearance, a dark-themed view later
/// draws the Light shade. Each site is proven with the same split: build under Aqua, display
/// under DarkAqua, and read the resolved color.
final class FrozenDynamicColorTests: XCTestCase {
    private func underAqua<T>(_ body: () -> T) -> T {
        var out: T!
        NSAppearance(named: .aqua)!.performAsCurrentDrawingAppearance { out = body() }
        return out
    }

    private func red(_ color: NSColor, under name: NSAppearance.Name) -> CGFloat {
        var r: CGFloat = -1
        NSAppearance(named: name)!.performAsCurrentDrawingAppearance {
            r = color.usingColorSpace(.deviceRGB)?.redComponent ?? -1
        }
        return r
    }

    private func red(_ cg: CGColor?) -> CGFloat {
        guard let cg, let c = NSColor(cgColor: cg)?.usingColorSpace(.deviceRGB) else { return -1 }
        return c.redComponent
    }

    // MARK: text attribute backgrounds

    func testInlineCodeBackgroundFollowsTheDrawingAppearance() throws {
        let parsed = try AttributedString(markdown: "`code`", options: .init(interpretedSyntax: .inlineOnly))
        let doc = underAqua { TranscriptDoc.resolveInline(parsed, base: .systemFont(ofSize: 13)) }
        let bg = try XCTUnwrap(doc.attribute(.backgroundColor, at: 0, effectiveRange: nil) as? NSColor)
        // secondaryLabel is dark ink on Light and light ink on Dark: red ~0 vs ~0.9.
        XCTAssertGreaterThan(red(bg, under: .darkAqua), 0.5,
                             "inline code background froze to the Light shade (red \(red(bg, under: .darkAqua)))")
        XCTAssertLessThan(red(bg, under: .aqua), 0.5, "control: it must still read dark ink on Light")
    }

    func testNoteFileRefBackgroundFollowsTheDrawingAppearance() throws {
        let prose = NSMutableAttributedString(string: "see README.md for details")
        underAqua { TranscriptDoc.linkFileRefs(prose, link: .linkColor, base: .systemFont(ofSize: 13), root: nil) }
        var found: NSColor?
        prose.enumerateAttribute(.backgroundColor, in: NSRange(location: 0, length: prose.length)) { v, _, _ in
            if let c = v as? NSColor { found = c }
        }
        let bg = try XCTUnwrap(found, "the file reference carries no background")
        XCTAssertGreaterThan(red(bg, under: .darkAqua), 0.5,
                             "file reference background froze to the Light shade (red \(red(bg, under: .darkAqua)))")
    }

    // MARK: layer colors

    private func hostInDark(_ view: NSView) -> NSWindow {
        let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 60), styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.appearance = NSAppearance(named: .aqua)
        win.contentView = view
        view.frame = win.contentView!.bounds
        return win
    }

    /// Builds the view under Aqua, then switches its window to DarkAqua (what a dark theme does)
    /// and lets AppKit deliver the appearance change.
    private func switchToDark(_ win: NSWindow, _ view: NSView) {
        win.appearance = NSAppearance(named: .darkAqua)
        view.viewDidChangeEffectiveAppearance()
    }

    func testToolbarHairlineFollowsTheViewAppearance() {
        let hair = underAqua { ToolbarHairlineView(frame: NSRect(x: 0, y: 0, width: 200, height: 1)) }
        let win = hostInDark(hair)
        // separatorColor is dark on Light and light on Dark.
        XCTAssertLessThan(red(hair.layer?.backgroundColor), 0.5, "control: Light hairline starts dark")
        switchToDark(win, hair)
        XCTAssertGreaterThan(red(hair.layer?.backgroundColor), 0.5,
                             "hairline layer kept its Light color after the view went dark")
    }

    func testTabBarOverflowButtonLayerFollowsTheViewAppearance() throws {
        let bar = underAqua { ChatTabBarContainerView(frame: NSRect(x: 0, y: 0, width: 300, height: 30)) }
        let win = hostInDark(bar)
        // 08b8f14b6 made the chip flat: it has a fill only while hovered, and
        // that fill is rebuilt on appearance changes. Hover it, then read it.
        let button = try XCTUnwrap(bar.overflowButtonForTesting as? ChatTabBarIconButton)
        button.setHovering(true)
        func overflowLayerRed() -> CGFloat? { button.layer?.backgroundColor.map(red) }
        let before = try XCTUnwrap(overflowLayerRed(), "found no overflow button layer")
        XCTAssertLessThan(before, 0.5, "control: labelColor on Light starts dark")
        switchToDark(win, bar)
        XCTAssertGreaterThan(try XCTUnwrap(overflowLayerRed()), 0.5,
                             "overflow button layer kept its Light color after the bar went dark")
    }

    func testTabBarEdgeFadeGradientFollowsTheViewAppearance() throws {
        let bar = underAqua { ChatTabBarContainerView(frame: NSRect(x: 0, y: 0, width: 300, height: 30)) }
        let win = hostInDark(bar)
        func fadeRed() -> CGFloat? {
            var out: CGFloat?
            func walk(_ v: NSView) {
                for sub in v.layer?.sublayers ?? [] {
                    if let g = sub as? CAGradientLayer, let first = (g.colors as? [CGColor])?.first { out = red(first) }
                }
                v.subviews.forEach(walk)
            }
            walk(bar)
            return out
        }
        guard let before = fadeRed() else { throw XCTSkip("the edge fades are created lazily; none to inspect on a fresh bar") }
        XCTAssertGreaterThan(before, -1)
        switchToDark(win, bar)
        // windowBackgroundColor is light on Light and near-black on Dark.
        XCTAssertLessThan(try XCTUnwrap(fadeRed()), 0.5, "edge fade gradient kept its Light color after the bar went dark")
    }

    func testHoverBarBorderFollowsTheViewAppearance() throws {
        let spec = HoverBarSpec(id: UUID(), items: [.init(symbol: "doc.on.doc", title: "Copy", action: "copy")])
        let bar = underAqua { HoverActionBar(spec: spec, onAction: { _, _ in }) }
        let win = hostInDark(bar)
        func borderRed() -> CGFloat? {
            var out: CGFloat?
            func walk(_ v: NSView) {
                if let fx = v as? NSVisualEffectView, fx.layer?.borderWidth == 1 { out = red(fx.layer?.borderColor) }
                v.subviews.forEach(walk)
            }
            walk(bar)
            return out
        }
        XCTAssertLessThan(try XCTUnwrap(borderRed()), 0.5, "control: Light border starts dark")
        switchToDark(win, bar)
        XCTAssertGreaterThan(try XCTUnwrap(borderRed()), 0.5, "hover bar border kept its Light color after the view went dark")
    }

    // MARK: accent fills

    func testAccentColorDoesNotDifferBetweenLightAndDark() {
        // The Plan dependency, mission and table cards fill with controlAccentColor at 0.14 and
        // outline it at 0.35. They need the draw-time treatment only if the accent itself differs.
        let accent = NSColor.controlAccentColor
        func rgb(_ n: NSAppearance.Name) -> [CGFloat] {
            var out: [CGFloat] = []
            NSAppearance(named: n)!.performAsCurrentDrawingAppearance {
                let c = accent.usingColorSpace(.deviceRGB)!
                out = [c.redComponent, c.greenComponent, c.blueComponent]
            }
            return out
        }
        let light = rgb(.aqua), dark = rgb(.darkAqua)
        print("ACCENT light=\(light) dark=\(dark)")
        for (l, d) in zip(light, dark) { XCTAssertEqual(l, d, accuracy: 0.001, "accent differs: light \(light) dark \(dark)") }
    }
}
