import AppKit
import XCTest
@testable import CommandemMenuBar

/// Reads the actual shipped attributed document and its immutable draw inputs.
/// It deliberately does not use noteBase/noteSwatches or production WCAG maths.
@MainActor
final class GeminiNoteAttributedContrastReceivingTests: XCTestCase {
    private enum Invalid: Error { case fixture, unknownPaint, noInk }
    private struct RGB {
        let r: CGFloat
        let g: CGFloat
        let b: CGFloat
        init(_ color: NSColor) {
            let c = color.usingColorSpace(.sRGB) ?? color
            r = c.redComponent; g = c.greenComponent; b = c.blueComponent
        }
        init(r: CGFloat, g: CGFloat, b: CGFloat) { self.r = r; self.g = g; self.b = b }
        func over(_ ground: RGB, alpha: CGFloat) -> RGB {
            RGB(r: r * alpha + ground.r * (1 - alpha),
                g: g * alpha + ground.g * (1 - alpha),
                b: b * alpha + ground.b * (1 - alpha))
        }
        var luminance: CGFloat {
            func linear(_ c: CGFloat) -> CGFloat {
                c <= 0.04045 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4)
            }
            return 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b)
        }
    }
    private struct Receipt {
        var examined = 0
        var providerPills = 0
        var footerRuns = 0
        var fileLinks = 0
        var minimum: CGFloat = .greatestFiniteMagnitude
        var footerMinimum: CGFloat = .greatestFiniteMagnitude
        var failures: [String] = []
    }
    private func ratio(_ ink: RGB, _ ground: RGB) -> CGFloat {
        let a = ink.luminance, b = ground.luminance
        return (max(a, b) + 0.05) / (min(a, b) + 0.05)
    }
    private func ramp(_ colors: [NSColor]) -> [RGB] {
        let values = colors.map(RGB.init)
        guard values.count > 1 else { return values }
        // Actual ramp nodes plus three interior interpolation points per span.
        var result: [RGB] = []
        for i in 0..<(values.count - 1) {
            for step in 0..<4 { result.append(values[i + 1].over(values[i], alpha: CGFloat(step) / 4)) }
        }
        result.append(values[values.count - 1])
        return result
    }
    private func cardGrounds(_ decoration: BubbleDecoration, pane: RGB) -> [RGB] {
        guard decoration.fill.alphaComponent > 0 else { return [pane] }
        let alpha: CGFloat
        switch decoration.treatment {
        case .soft: alpha = TranscriptRowLook.softAgentAlpha
        case .tint: alpha = TranscriptRowLook.tintAlpha
        case .accentCard, .stripe: alpha = TranscriptRowLook.stripeAlpha
        case .accentLine: alpha = 0.05
        case .legacy, .rule, .hairline: return [pane]
        }
        let paintsGradient: Bool
        switch decoration.treatment {
        case .soft, .tint: paintsGradient = decoration.providerGradient?.paintsWash == true
        default: paintsGradient = decoration.providerGradient != nil
        }
        let colors = paintsGradient ? ramp(decoration.providerGradient!.wash.colors) : [RGB(decoration.fill)]
        return colors.map { $0.over(pane, alpha: alpha) }
    }
    private func inspect(_ text: NSAttributedString, pane: NSColor, overrideInk: NSColor? = nil) throws -> Receipt {
        var result = Receipt()
        var observationError: Error?
        text.enumerateAttributes(in: NSRange(location: 0, length: text.length)) { attributes, range, _ in
            guard observationError == nil,
                  let decoration = attributes[TranscriptDoc.bubbleAttr] as? BubbleDecoration,
                  decoration.providerGradient != nil,
                  attributes[.attachment] == nil,
                  !text.attributedSubstring(from: range).string.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  let actualInk = attributes[.foregroundColor] as? NSColor else { return }
            // The fixture is plain prose plus a real file link. Refuse an
            // unexpected block, whose separate code surface is outside this assay.
            guard attributes[TranscriptDoc.blockAttr] == nil else {
                observationError = Invalid.unknownPaint; return
            }
            var grounds = self.cardGrounds(decoration, pane: RGB(pane))
            let band = attributes[TranscriptDoc.bandAttr] as? BandDecoration
            if let band {
                guard band.kind == .pill else { observationError = Invalid.unknownPaint; return }
                let colors = band.providerGradient.map { self.ramp($0.colors) } ?? [RGB(band.color)]
                grounds = grounds.flatMap { ground in colors.map { $0.over(ground, alpha: band.alpha) } }
                if band.providerGradient != nil { result.providerPills += 1 }
            }
            // TextKit's .backgroundColor pass runs after the custom bubble /
            // band passes. File links carry this real 0.12-alpha inline fill.
            if let inline = attributes[.backgroundColor] {
                guard let fill = inline as? NSColor else { observationError = Invalid.unknownPaint; return }
                let color = RGB(fill)
                grounds = grounds.map { color.over($0, alpha: fill.alphaComponent) }
            }
            guard !grounds.isEmpty else { observationError = Invalid.unknownPaint; return }
            let chosen = overrideInk ?? actualInk
            let ink = RGB(chosen), alpha = chosen.alphaComponent
            let minimum = grounds.map { self.ratio(ink.over($0, alpha: alpha), $0) }.min()!
            result.examined += 1
            result.minimum = min(result.minimum, minimum)
            let linked = attributes[.link] != nil
            let tag: String
            if linked && band != nil {
                result.footerRuns += 1; result.footerMinimum = min(result.footerMinimum, minimum); tag = "footer"
            } else if (attributes[.link] as? URL)?.host == "fileref" {
                result.fileLinks += 1; tag = "file-link"
            } else { tag = band == nil ? "prose-or-header" : "kind-pill" }
            if minimum < 4.6 {
                result.failures.append("\(tag) range=\(range.location):\(range.length) contrast=\(String(format: "%.5f", Double(minimum)))")
            }
        }
        if let observationError { throw observationError }
        guard result.examined > 0 else { throw Invalid.noInk }
        return result
    }
    private func fixture(queued: Bool) throws -> CommandemChat.ChatMessage {
        let source = try XCTUnwrap(Snapshot.noteLookFixture().first {
            $0.automaticReason == .operatorNote && $0.text.contains("lane address is gemini@")
        })
        let trailerStart = try XCTUnwrap(source.text.range(of: "\n\n(To reply"))
        let trailer = String(source.text[trailerStart.lowerBound...])
        var message = source
        message.text = ChatAutomaticReason.operatorNote.wirePrefix
            + "[operator from @docs-lane] A plain note with a linked file docs/testing.md.\n\n"
            + "The body stays readable while the provider wash changes."
            + trailer
        message.queued = queued
        return message
    }
    private func theme(dark: Bool) -> LoadedTheme {
        let syntax = SyntaxColors(comment: "#777777", string: "#777777", keyword: "#777777",
            number: "#777777", function: "#777777", type: "#777777", variable: "#777777", constant: "#777777")
        let ground = dark ? "#141414" : "#F8F8F8", ink = dark ? "#ECECEC" : "#181818"
        return LoadedTheme(name: "gemini-note-contrast-fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: ink, accent: "#7733CC", editorBackground: ground,
            editorForeground: ink, terminalBackground: ground, terminalForeground: ink,
            ansi: Array(repeating: "#777777", count: 16), status: nil, syntax: syntax, surfaces: nil, chrome: nil)
    }

    func testActualGeminiNoteAndQueuedInkMeetsContrastOnItsDrawnCardAndPills() throws {
        let isolation = try ChatTabMenuTestIsolation()
        let priorNote = HarnessLookSwitch.note
        let fileRoot = "/tmp/commandem-gemini-note-contrast-fixture"
        NoteFileRefs.store(.init(["docs/testing.md"]), root: fileRoot)
        defer { NoteFileRefs.resetForTesting(); HarnessLookSwitch.note = priorNote; isolation.restore() }
        HarnessLookSwitch.note = .shipped
        XCTAssertEqual(ratio(RGB(.black), RGB(.white)), 21, accuracy: 0.00001)
        XCTAssertEqual(ratio(RGB(.black), RGB(.black)), 1, accuracy: 0.00001)
        XCTAssertEqual(ratio(RGB(.white), RGB(.white)), 1, accuracy: 0.00001)
        for dark in [false, true] {
            ThemeStore.verificationOverride = theme(dark: dark)
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var outcome: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                outcome = Result {
                    for preset in [ChatStylePreset.conversation, .page, .console] {
                        for queued in [false, true] {
                            var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Gemini CLI")
                            style.apply(look: Snapshot.chatLook(for: preset, colour: .vivid))
                            style.dark = dark; style.colour = .vivid; style.noteLook = .shipped
                            style = style.inProject(fileRoot)
                            let document = TranscriptDoc.build([try self.fixture(queued: queued)], style: style, newMarker: nil)
                            let pane = style.palette.background
                            let actual = try self.inspect(document, pane: pane)
                            // Controls traverse the SAME actual card/pill grounds.
                            let good = try self.inspect(document, pane: pane, overrideInk: dark ? .white : .black)
                            let bad = try self.inspect(document, pane: pane, overrideInk: dark ? .black : .white)
                            guard good.failures.isEmpty, !bad.failures.isEmpty, actual.fileLinks > 0,
                                  queued ? actual.footerRuns == 0 : actual.footerRuns >= 2,
                                  queued || actual.providerPills > 0 else {
                                XCTFail("INSTRUMENT_INVALID: actual Gemini/card/link/footer delivery or known black/white controls failed")
                                throw Invalid.fixture
                            }
                            let tag = "dark=\(dark) preset=\(preset.rawValue) queued=\(queued)"
                            print("GEMINI_NOTE_ACTUAL_CONTRAST \(tag) runs=\(actual.examined) fileLinks=\(actual.fileLinks) footerRuns=\(actual.footerRuns) minimum=\(actual.minimum) footerMinimum=\(actual.footerMinimum) knownGood=pass knownBad=refused")
                            XCTAssertTrue(actual.failures.isEmpty,
                                "Actual attributed Gemini ink must meet4.6 on every actual wash/pill composite: \(tag) \(actual.failures.prefix(16))")
                        }
                    }
                }
            }
            try outcome.get()
        }
    }
}
